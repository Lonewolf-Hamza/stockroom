package app

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "stockroom_session"
const sessionTTL = 30 * 24 * time.Hour

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func hashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
	return string(b), err
}

func checkPassword(pw string) error {
	if len([]rune(pw)) < 8 {
		return bad("Passwords need at least 8 characters.")
	}
	return nil
}

func cleanUsername(s string) (string, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	if len(s) < 2 || len(s) > 64 {
		return "", bad("Usernames need 2 to 64 characters.")
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("._-@", r)) {
			return "", bad("Usernames can use letters, numbers and . _ - @ only.")
		}
	}
	return s, nil
}

const userCols = `id, username, name, is_owner, active, must_change_pw, created_at, last_login`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	u := &User{}
	if err := sc.Scan(&u.ID, &u.Username, &u.Name, &u.IsAdmin, &u.Active, &u.MustChangePW, &u.CreatedAt, &u.LastLogin); err != nil {
		return nil, err
	}
	return u, nil
}

func loadUser(q queryer, id int64) (*User, error) {
	return scanUser(q.QueryRow(`SELECT `+userCols+` FROM users WHERE id=?`, id))
}

func (s *Server) sessionUser(r *http.Request) (*User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, err
	}
	var uid int64
	err = s.DB.QueryRow(`SELECT user_id FROM sessions WHERE token_hash=? AND expires_at>?`, hashToken(c.Value), time.Now().Unix()).Scan(&uid)
	if err != nil {
		return nil, err
	}
	u, err := loadUser(s.DB, uid)
	if err != nil {
		return nil, err
	}
	if !u.Active {
		return nil, sql.ErrNoRows
	}
	return u, nil
}

// loadAccess works out what a person may do in a project. Returns not-found if they aren't in it.
func loadAccess(q queryer, u *User, pid int64) (*Access, error) {
	var archived bool
	var featuresOff string
	if err := q.QueryRow(`SELECT archived, features_off FROM projects WHERE id=?`, pid).Scan(&archived, &featuresOff); err != nil {
		return nil, notFound("That project doesn't exist.")
	}
	a := &Access{User: u, ProjectID: pid, off: parseFeaturesOff(featuresOff)}
	if u.IsAdmin {
		a.Role = "admin"
		a.Perms = Perms{}
		return a, nil
	}
	var perms, locs, cats, hidden string
	err := q.QueryRow(`SELECT role, perms, locations, categories, hidden, own_only FROM project_members WHERE project_id=? AND user_id=?`, pid, u.ID).
		Scan(&a.Role, &perms, &locs, &cats, &hidden, &a.OwnOnly)
	if err != nil || archived {
		return nil, notFound("That project doesn't exist, or you don't have access to it.")
	}
	json.Unmarshal([]byte(perms), &a.Perms)
	json.Unmarshal([]byte(locs), &a.Locations)
	json.Unmarshal([]byte(cats), &a.Categories)
	json.Unmarshal([]byte(hidden), &a.Hidden)
	if a.Perms == nil {
		a.Perms = Perms{}
	}
	if a.Off("locations") {
		a.Locations = nil // with one place for everything, a limit to certain sites means nothing
	}
	if len(a.Locations) > 0 {
		a.allLocs = expandLocations(q, pid, a.Locations)
	}
	return a, nil
}

// expandLocations adds every department under the given sites.
func expandLocations(q queryer, pid int64, ids []int64) []int64 {
	seen := map[int64]bool{}
	out := []int64{}
	queue := append([]int64{}, ids...)
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
		rows, err := q.Query(`SELECT id FROM locations WHERE project_id=? AND parent_id=?`, pid, id)
		if err != nil {
			continue
		}
		for rows.Next() {
			var c int64
			rows.Scan(&c)
			queue = append(queue, c)
		}
		rows.Close()
	}
	return out
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, uid int64) error {
	tok := randomToken(32)
	exp := time.Now().Add(sessionTTL)
	if _, err := s.DB.Exec(`INSERT INTO sessions(token_hash,user_id,expires_at) VALUES(?,?,?)`, hashToken(tok), uid, exp.Unix()); err != nil {
		return err
	}
	s.DB.Exec(`DELETE FROM sessions WHERE expires_at<?`, time.Now().Unix())
	s.DB.Exec(`UPDATE users SET last_login=? WHERE id=?`, now(), uid)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", Expires: exp,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.isHTTPS(r),
	})
	return nil
}

func (s *Server) adminExists() bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE is_owner=1`).Scan(&n)
	return n > 0
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, map[string]any{
		"needs_setup": !s.adminExists(),
		"site_name":   getSetting(s.DB, "site_name", "Stockroom"),
		"version":     s.Version,
	})
	return nil
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Token, Company, Name, Username, Password, Currency string
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if s.SetupToken == "" || subtle.ConstantTimeCompare([]byte(in.Token), []byte(s.SetupToken)) != 1 {
		return forbidden("This setup link isn't valid. Open the link shown when Stockroom started.")
	}
	username, err := cleanUsername(in.Username)
	if err != nil {
		return err
	}
	if err := checkPassword(in.Password); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Please enter your name.")
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM users WHERE is_owner=1`).Scan(&n)
	if n > 0 {
		return forbidden("Stockroom is already set up. Please sign in.")
	}
	res, err := tx.Exec(`INSERT INTO users(username,name,password_hash,is_owner,created_at) VALUES(?,?,?,1,?)`, username, in.Name, hash, now())
	if err != nil {
		return err
	}
	uid, _ := res.LastInsertId()
	var projects int
	tx.QueryRow(`SELECT COUNT(*) FROM projects`).Scan(&projects)
	if projects == 0 {
		if _, err := createProject(tx, uid, in.Company, in.Currency); err != nil {
			return err
		}
	}
	audit(tx, 0, uid, "setup", "user", uid, "Created the Admin account")
	if err := tx.Commit(); err != nil {
		return err
	}
	s.SetupToken = ""
	if err := s.startSession(w, r, uid); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// clientIP is the address of the person's computer. Behind a reverse proxy (TrustProxy), it's the
// last address the proxy added to X-Forwarded-For.
func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// isHTTPS reports whether the person reached Stockroom over HTTPS, directly or through a trusted proxy.
func (s *Server) isHTTPS(r *http.Request) bool {
	return r.TLS != nil || (s.TrustProxy && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"))
}

// tooManyFails limits password guessing: 10 failures per IP in 15 minutes.
func (s *Server) tooManyFails(ip string, add bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cut := time.Now().Add(-15 * time.Minute)
	var keep []time.Time
	for _, t := range s.loginFails[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if add {
		keep = append(keep, time.Now())
	}
	s.loginFails[ip] = keep
	return len(keep) >= 10
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct{ Username, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	ip := s.clientIP(r)
	if s.tooManyFails(ip, false) {
		return &apiError{http.StatusTooManyRequests, "Too many wrong attempts. Please wait 15 minutes and try again."}
	}
	var uid int64
	var hash string
	var active bool
	err := s.DB.QueryRow(`SELECT id,password_hash,active FROM users WHERE username=?`, strings.TrimSpace(in.Username)).Scan(&uid, &hash, &active)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		s.tooManyFails(ip, true)
		return &apiError{http.StatusUnauthorized, "Wrong username or password."}
	}
	if !active {
		return forbidden("This account has been switched off. Ask your administrator.")
	}
	if err := s.startSession(w, r, uid); err != nil {
		return err
	}
	audit(s.DB, 0, uid, "login", "user", uid, "Signed in from "+ip)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.DB.Exec(`DELETE FROM sessions WHERE token_hash=?`, hashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

type projectBrief struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Role    string `json:"role"`
	HasLogo bool   `json:"has_logo"`
}

func (s *Server) userProjects(u *User) ([]projectBrief, error) {
	var rows *sql.Rows
	var err error
	if u.IsAdmin {
		rows, err = s.DB.Query(`SELECT id, name, 'admin', logo IS NOT NULL FROM projects WHERE archived=0 ORDER BY name COLLATE NOCASE`)
	} else {
		rows, err = s.DB.Query(`SELECT p.id, p.name, m.role, p.logo IS NOT NULL FROM projects p JOIN project_members m ON m.project_id=p.id
			WHERE m.user_id=? AND p.archived=0 ORDER BY p.name COLLATE NOCASE`, u.ID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []projectBrief{}
	for rows.Next() {
		var p projectBrief
		if err := rows.Scan(&p.ID, &p.Name, &p.Role, &p.HasLogo); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *User) error {
	projects, err := s.userProjects(u)
	if err != nil {
		return err
	}
	var questions int
	s.DB.QueryRow(`SELECT COUNT(*) FROM security_questions WHERE user_id=?`, u.ID).Scan(&questions)
	writeJSON(w, 200, map[string]any{
		"user":         u,
		"security_set": questions >= securityQuestionCount,
		"projects":     projects,
		"site_name":    getSetting(s.DB, "site_name", "Stockroom"),
		"version":      s.Version,
	})
	return nil
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct{ Current, New string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	var hash string
	s.DB.QueryRow(`SELECT password_hash FROM users WHERE id=?`, u.ID).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		return bad("Your current password is wrong.")
	}
	if err := checkPassword(in.New); err != nil {
		return err
	}
	nh, err := hashPassword(in.New)
	if err != nil {
		return err
	}
	if _, err := s.DB.Exec(`UPDATE users SET password_hash=?, must_change_pw=0 WHERE id=?`, nh, u.ID); err != nil {
		return err
	}
	// Sign out other devices.
	c, _ := r.Cookie(sessionCookie)
	s.DB.Exec(`DELETE FROM sessions WHERE user_id=? AND token_hash<>?`, u.ID, hashToken(c.Value))
	audit(s.DB, 0, u.ID, "password.change", "user", u.ID, "Changed their password")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// createAccount makes a new sign-in. They choose their own password the first time they sign in.
func createAccount(q queryer, username, name, password string) (int64, error) {
	username, err := cleanUsername(username)
	if err != nil {
		return 0, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return 0, bad("Please enter a name.")
	}
	if err := checkPassword(password); err != nil {
		return 0, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return 0, err
	}
	res, err := q.Exec(`INSERT INTO users(username,name,password_hash,must_change_pw,created_at) VALUES(?,?,?,1,?)`, username, name, hash, now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return 0, bad("That username is already taken.")
		}
		return 0, err
	}
	return res.LastInsertId()
}

// ---- Everyone (Admin only) ----

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	rows, err := s.DB.Query(`SELECT ` + userCols + ` FROM users ORDER BY is_owner DESC, active DESC, name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	type row struct {
		*User
		Projects []projectBrief `json:"projects"`
	}
	users := []*row{}
	for rows.Next() {
		x, err := scanUser(rows)
		if err != nil {
			rows.Close()
			return err
		}
		users = append(users, &row{User: x, Projects: []projectBrief{}})
	}
	rows.Close()
	for _, x := range users {
		if x.IsAdmin {
			continue
		}
		ps, _ := s.userProjects(x.User)
		x.Projects = ps
	}
	writeJSON(w, 200, map[string]any{"users": users})
	return nil
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	var in struct{ Username, Name, Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	id, err := createAccount(s.DB, in.Username, in.Name, in.Password)
	if err != nil {
		return err
	}
	audit(s.DB, 0, u.ID, "user.create", "user", id, "Added account "+in.Name)
	nu, _ := loadUser(s.DB, id)
	writeJSON(w, 200, nu)
	return nil
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	target, err := loadUser(s.DB, id)
	if err != nil {
		return err
	}
	var in struct {
		Name   string
		Active *bool
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = target.Name
	}
	active := target.Active
	if in.Active != nil && !target.IsAdmin {
		active = *in.Active
	}
	s.DB.Exec(`UPDATE users SET name=?, active=? WHERE id=?`, name, active, id)
	if !active {
		s.DB.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
	}
	what := "Updated account " + name
	if active != target.Active {
		what = map[bool]string{true: "Switched on ", false: "Switched off "}[active] + name
	}
	audit(s.DB, 0, u.ID, "user.update", "user", id, what)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// setPassword lets the Admin reset anyone's password, and a project manager reset the password
// of someone who is only in projects they manage.
func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	target, err := loadUser(s.DB, id)
	if err != nil {
		return err
	}
	if !u.IsAdmin {
		var outside int
		s.DB.QueryRow(`SELECT COUNT(*) FROM project_members m WHERE m.user_id=? AND NOT EXISTS(
			SELECT 1 FROM project_members me WHERE me.user_id=? AND me.project_id=m.project_id AND me.role='manager')`, id, u.ID).Scan(&outside)
		var inside int
		s.DB.QueryRow(`SELECT COUNT(*) FROM project_members WHERE user_id=?`, id).Scan(&inside)
		if target.IsAdmin || outside > 0 || inside == 0 || id == u.ID {
			return forbidden("Only the Admin can set a new password for this person.")
		}
	}
	var in struct{ Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := checkPassword(in.Password); err != nil {
		return err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return err
	}
	mustChange := id != u.ID
	s.DB.Exec(`UPDATE users SET password_hash=?, must_change_pw=? WHERE id=?`, hash, mustChange, id)
	if id != u.ID {
		s.DB.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
	}
	audit(s.DB, 0, u.ID, "user.password", "user", id, "Set a new password for "+target.Name)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// ResetPassword gives username a new temporary password, which they must change at next sign-in,
// re-enables the account and signs it out everywhere. Run from the server's command line, for when the
// Admin has forgotten their password.
func ResetPassword(db *DB, username string) (string, error) {
	var id int64
	if err := db.QueryRow(`SELECT id FROM users WHERE username=?`, strings.ToLower(strings.TrimSpace(username))).Scan(&id); err != nil {
		return "", fmt.Errorf("there's no account with the username %q", username)
	}
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	pw := base64.RawURLEncoding.EncodeToString(b)
	hash, err := hashPassword(pw)
	if err != nil {
		return "", err
	}
	if _, err := db.Exec(`UPDATE users SET password_hash=?, must_change_pw=1, active=1 WHERE id=?`, hash, id); err != nil {
		return "", err
	}
	db.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
	audit(db, 0, id, "password_reset", "user", id, "Password reset from the server's command line")
	return pw, nil
}
