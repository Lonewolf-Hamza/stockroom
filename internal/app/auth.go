package app

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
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

const userCols = `id, username, name, is_owner, active, perms, locations, must_change_pw, created_at, last_login`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	u := &User{}
	var perms, locs string
	if err := sc.Scan(&u.ID, &u.Username, &u.Name, &u.IsOwner, &u.Active, &perms, &locs, &u.MustChangePW, &u.CreatedAt, &u.LastLogin); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(perms), &u.Perms)
	json.Unmarshal([]byte(locs), &u.Locations)
	if u.Perms == nil {
		u.Perms = Perms{}
	}
	if u.Locations == nil {
		u.Locations = []int64{}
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
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: r.TLS != nil,
	})
	return nil
}

func (s *Server) ownerExists() bool {
	var n int
	s.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE is_owner=1`).Scan(&n)
	return n > 0
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, 200, map[string]any{
		"needs_setup": !s.ownerExists(),
		"company":     getSetting(s.DB, "company", ""),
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
	company := strings.TrimSpace(in.Company)
	if company == "" {
		company = "My Business"
	}
	setSetting(tx, "company", company)
	cur := strings.TrimSpace(in.Currency)
	if cur == "" {
		cur = "USD"
	}
	setSetting(tx, "currency", cur)
	var locs int
	tx.QueryRow(`SELECT COUNT(*) FROM locations`).Scan(&locs)
	if locs == 0 {
		tx.Exec(`INSERT INTO locations(name,description) VALUES('Main','Default location')`)
	}
	audit(tx, uid, "setup", "user", uid, "Created the Owner account for "+company)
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

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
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
	ip := clientIP(r)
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
		return forbidden("This account has been switched off. Ask the Owner.")
	}
	if err := s.startSession(w, r, uid); err != nil {
		return err
	}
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

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, u *User) error {
	levels := map[string]Level{}
	for _, d := range PermDefs {
		levels[d.Key] = u.Level(d.Key)
	}
	writeJSON(w, 200, map[string]any{
		"user":     u,
		"levels":   levels,
		"company":  getSetting(s.DB, "company", ""),
		"currency": getSetting(s.DB, "currency", "USD"),
		"version":  s.Version,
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
	audit(s.DB, u.ID, "password.change", "user", u.ID, "Changed their password")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// ---- Team (Owner only) ----

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	rows, err := s.DB.Query(`SELECT ` + userCols + ` FROM users ORDER BY is_owner DESC, active DESC, name`)
	if err != nil {
		return err
	}
	defer rows.Close()
	users := []*User{}
	for rows.Next() {
		x, err := scanUser(rows)
		if err != nil {
			return err
		}
		users = append(users, x)
	}
	writeJSON(w, 200, map[string]any{"users": users, "perm_defs": PermDefs, "presets": Presets})
	return nil
}

type userInput struct {
	Username  string  `json:"username"`
	Name      string  `json:"name"`
	Password  string  `json:"password"`
	Active    *bool   `json:"active"`
	Perms     Perms   `json:"perms"`
	Locations []int64 `json:"locations"`
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	var in userInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	username, err := cleanUsername(in.Username)
	if err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Please enter a name.")
	}
	if err := checkPassword(in.Password); err != nil {
		return err
	}
	hash, err := hashPassword(in.Password)
	if err != nil {
		return err
	}
	perms, _ := json.Marshal(in.Perms.Clean())
	locs, _ := json.Marshal(nonNilIDs(in.Locations))
	res, err := s.DB.Exec(`INSERT INTO users(username,name,password_hash,perms,locations,must_change_pw,created_at) VALUES(?,?,?,?,?,1,?)`,
		username, in.Name, hash, string(perms), string(locs), now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return bad("That username is already taken.")
		}
		return err
	}
	id, _ := res.LastInsertId()
	audit(s.DB, u.ID, "user.create", "user", id, "Added "+in.Name+" ("+username+")")
	nu, _ := loadUser(s.DB, id)
	writeJSON(w, 200, nu)
	return nil
}

func nonNilIDs(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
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
	var in userInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if target.IsOwner {
		// The Owner always has every permission; only the name can change.
		if n := strings.TrimSpace(in.Name); n != "" {
			s.DB.Exec(`UPDATE users SET name=? WHERE id=?`, n, id)
		}
	} else {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = target.Name
		}
		active := target.Active
		if in.Active != nil {
			active = *in.Active
		}
		perms, _ := json.Marshal(in.Perms.Clean())
		locs, _ := json.Marshal(nonNilIDs(in.Locations))
		if _, err := s.DB.Exec(`UPDATE users SET name=?, active=?, perms=?, locations=? WHERE id=?`, name, active, string(perms), string(locs), id); err != nil {
			return err
		}
		if !active {
			s.DB.Exec(`DELETE FROM sessions WHERE user_id=?`, id)
		}
	}
	audit(s.DB, u.ID, "user.update", "user", id, "Changed access for "+target.Name)
	nu, _ := loadUser(s.DB, id)
	writeJSON(w, 200, nu)
	return nil
}

func (s *Server) handleResetPassword(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Password string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := checkPassword(in.Password); err != nil {
		return err
	}
	target, err := loadUser(s.DB, id)
	if err != nil {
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
	audit(s.DB, u.ID, "user.password", "user", id, "Set a new password for "+target.Name)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}
