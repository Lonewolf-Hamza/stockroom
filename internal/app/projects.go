package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type Project struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Currency      string  `json:"currency"`
	AllowNegative bool    `json:"allow_negative"`
	Address       string  `json:"address"`
	Phone         string  `json:"phone"`
	Email         string  `json:"email"`
	TaxID         string  `json:"tax_id"`
	TaxRate       float64 `json:"tax_rate"`
	InvoiceFooter string  `json:"invoice_footer"`
	HasLogo       bool    `json:"has_logo"`
	Archived      bool    `json:"archived"`
	CreatedAt     string  `json:"created_at"`
	// Features switched off, and the project's names for the kinds of item. When saving, leaving
	// either out keeps what's there.
	FeaturesOff []string          `json:"features_off"`
	KindLabels  map[string]string `json:"kind_labels"`
}

const projectCols = `id, name, currency, allow_negative, address, phone, email, tax_id, tax_rate, invoice_footer, logo IS NOT NULL, archived, created_at, features_off, kind_labels`

func (p *Project) scanDest(featuresOff, labels *string) []any {
	return []any{&p.ID, &p.Name, &p.Currency, &p.AllowNegative, &p.Address, &p.Phone, &p.Email, &p.TaxID, &p.TaxRate, &p.InvoiceFooter, &p.HasLogo, &p.Archived, &p.CreatedAt, featuresOff, labels}
}

func (p *Project) fillExtras(featuresOff, labels string) {
	p.FeaturesOff = []string{}
	for _, f := range FeatureDefs {
		if parseFeaturesOff(featuresOff)[f.Key] {
			p.FeaturesOff = append(p.FeaturesOff, f.Key)
		}
	}
	p.KindLabels = kindLabels(labels)
}

func scanProject(sc interface{ Scan(...any) error }) (*Project, error) {
	p := &Project{}
	var off, labels string
	err := sc.Scan(p.scanDest(&off, &labels)...)
	p.fillExtras(off, labels)
	return p, err
}

func loadProject(q queryer, id int64) (*Project, error) {
	return scanProject(q.QueryRow(`SELECT `+projectCols+` FROM projects WHERE id=?`, id))
}

func createProject(q queryer, byUser int64, name, currency string) (int64, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "My Business"
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if currency == "" {
		currency = "USD"
	}
	res, err := q.Exec(`INSERT INTO projects(name,currency,created_at) VALUES(?,?,?)`, name, currency, now())
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if _, err := q.Exec(`INSERT INTO locations(project_id,name,description) VALUES(?, 'Main', 'Default location')`, id); err != nil {
		return 0, err
	}
	audit(q, id, byUser, "project.create", "project", id, "Created project "+name)
	return id, nil
}

// ---- Admin: all projects ----

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	rows, err := s.DB.Query(`SELECT ` + projectCols + `,
		(SELECT COUNT(*) FROM items i WHERE i.project_id=projects.id AND i.archived=0),
		(SELECT COUNT(*) FROM project_members m WHERE m.project_id=projects.id),
		(SELECT GROUP_CONCAT(u.name, ', ') FROM project_members m JOIN users u ON u.id=m.user_id WHERE m.project_id=projects.id AND m.role='manager')
		FROM projects ORDER BY archived, name COLLATE NOCASE`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type row struct {
		*Project
		Items    int     `json:"items"`
		Members  int     `json:"members"`
		Managers *string `json:"managers"`
	}
	out := []row{}
	for rows.Next() {
		p := &Project{}
		var x row
		var off, labels string
		if err := rows.Scan(append(p.scanDest(&off, &labels), &x.Items, &x.Members, &x.Managers)...); err != nil {
			return err
		}
		p.fillExtras(off, labels)
		x.Project = p
		out = append(out, x)
	}
	writeJSON(w, 200, map[string]any{"projects": out})
	return nil
}

func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	var in struct{ Name, Currency string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if strings.TrimSpace(in.Name) == "" {
		return bad("Give the project a name.")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id, err := createProject(tx, u.ID, in.Name, in.Currency)
	if err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int64{"id": id})
	return nil
}

// ---- One project ----

func (s *Server) handleGetProject(w http.ResponseWriter, r *http.Request, a *Access) error {
	p, err := loadProject(s.DB, a.ProjectID)
	if err != nil {
		return err
	}
	levels := map[string]Level{}
	for _, d := range PermDefs {
		levels[d.Key] = a.Level(d.Key)
	}
	writeJSON(w, 200, map[string]any{"project": p, "role": a.Role, "levels": levels, "hidden": a.Hidden, "own_only": a.ownOnly(),
		"full": a.Full(), "hides_cost": a.Hides("cost"), "features": FeatureDefs})
	return nil
}

func (s *Server) handleSaveProject(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can change project settings.")
	}
	old, err := loadProject(s.DB, a.ProjectID)
	if err != nil {
		return err
	}
	var in Project
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("The project needs a name.")
	}
	in.Currency = strings.ToUpper(strings.TrimSpace(in.Currency))
	if in.Currency == "" {
		in.Currency = old.Currency
	}
	if in.TaxRate < 0 || in.TaxRate > 100 {
		return bad("Tax rate must be between 0 and 100%.")
	}
	archived := old.Archived
	if a.IsAdmin {
		archived = in.Archived
	}
	var offJSON, labelsJSON string
	s.DB.QueryRow(`SELECT features_off, kind_labels FROM projects WHERE id=?`, a.ProjectID).Scan(&offJSON, &labelsJSON)
	wasOff := parseFeaturesOff(offJSON)
	nowOff := wasOff
	if in.FeaturesOff != nil {
		if offJSON, nowOff, err = cleanFeaturesOff(s.DB, a.ProjectID, in.FeaturesOff, wasOff); err != nil {
			return err
		}
	}
	if in.KindLabels != nil {
		if labelsJSON, err = cleanKindLabels(in.KindLabels); err != nil {
			return err
		}
	}
	_, err = s.DB.Exec(`UPDATE projects SET name=?, currency=?, allow_negative=?, address=?, phone=?, email=?, tax_id=?, tax_rate=?, invoice_footer=?, archived=?,
		features_off=?, kind_labels=? WHERE id=?`,
		in.Name, in.Currency, in.AllowNegative, strings.TrimSpace(in.Address), strings.TrimSpace(in.Phone), strings.TrimSpace(in.Email),
		strings.TrimSpace(in.TaxID), in.TaxRate, strings.TrimSpace(in.InvoiceFooter), archived, offJSON, labelsJSON, a.ProjectID)
	if err != nil {
		return err
	}
	msg := "Changed project settings"
	if archived != old.Archived {
		msg = map[bool]string{true: "Archived the project", false: "Restored the project"}[archived]
	}
	if ch := featureChanges(wasOff, nowOff); len(ch) > 0 {
		msg += ": " + strings.Join(ch, ", ")
	}
	audit(s.DB, a.ProjectID, a.ID, "project.update", "project", a.ProjectID, msg)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleUploadLogo(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can change the logo.")
	}
	if err := r.ParseMultipartForm(2 << 20); err != nil {
		return bad("Use an image under 1 MB.")
	}
	f, _, err := r.FormFile("logo")
	if err != nil {
		return bad("Choose an image.")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20+1))
	if err != nil {
		return err
	}
	if len(data) > 1<<20 {
		return bad("Use an image under 1 MB.")
	}
	// Only plain image formats: SVG can carry scripts.
	typ := http.DetectContentType(data)
	switch typ {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return bad("Use a PNG, JPG, GIF or WebP image.")
	}
	s.DB.Exec(`UPDATE projects SET logo=?, logo_type=? WHERE id=?`, data, typ, a.ProjectID)
	audit(s.DB, a.ProjectID, a.ID, "project.logo", "project", a.ProjectID, "Changed the logo")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleDeleteLogo(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can change the logo.")
	}
	s.DB.Exec(`UPDATE projects SET logo=NULL, logo_type='' WHERE id=?`, a.ProjectID)
	audit(s.DB, a.ProjectID, a.ID, "project.logo", "project", a.ProjectID, "Removed the logo")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleGetLogo(w http.ResponseWriter, r *http.Request, a *Access) error {
	var data []byte
	var typ string
	if err := s.DB.QueryRow(`SELECT logo, logo_type FROM projects WHERE id=? AND logo IS NOT NULL`, a.ProjectID).Scan(&data, &typ); err != nil {
		return notFound("No logo.")
	}
	w.Header().Set("Content-Type", typ)
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Write(data)
	return nil
}

// ---- Project team ----

type memberOut struct {
	*User
	Member
}

func (s *Server) handleListMembers(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can manage the team.")
	}
	rows, err := s.DB.Query(`SELECT u.id, u.username, u.name, u.is_owner, u.active, u.must_change_pw, u.created_at, u.last_login,
		m.role, m.perms, m.locations, m.categories, m.hidden, m.own_only
		FROM project_members m JOIN users u ON u.id=m.user_id WHERE m.project_id=? ORDER BY m.role='manager' DESC, u.name COLLATE NOCASE`, a.ProjectID)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []memberOut{}
	for rows.Next() {
		u := &User{}
		var m Member
		var perms, locs, cats, hidden string
		if err := rows.Scan(&u.ID, &u.Username, &u.Name, &u.IsAdmin, &u.Active, &u.MustChangePW, &u.CreatedAt, &u.LastLogin,
			&m.Role, &perms, &locs, &cats, &hidden, &m.OwnOnly); err != nil {
			return err
		}
		json.Unmarshal([]byte(perms), &m.Perms)
		json.Unmarshal([]byte(locs), &m.Locations)
		json.Unmarshal([]byte(cats), &m.Categories)
		json.Unmarshal([]byte(hidden), &m.Hidden)
		m.fill()
		out = append(out, memberOut{u, m})
	}
	// Custom fields people can be hidden from.
	custom := []map[string]string{}
	seen := map[string]bool{}
	cats, _ := s.listCategories(a.ProjectID)
	for _, c := range cats {
		for _, f := range c.Fields {
			if !seen[f.Key] {
				seen[f.Key] = true
				custom = append(custom, map[string]string{"key": f.Key, "label": f.Label})
			}
		}
	}
	writeJSON(w, 200, map[string]any{"members": out, "perm_defs": PermDefs, "presets": Presets,
		"hideable": HideableFields, "custom_fields": custom, "can_set_managers": a.IsAdmin})
	return nil
}

func (m *Member) fill() {
	if m.Perms == nil {
		m.Perms = Perms{}
	}
	if m.Locations == nil {
		m.Locations = []int64{}
	}
	if m.Categories == nil {
		m.Categories = []int64{}
	}
	if m.Hidden == nil {
		m.Hidden = []string{}
	}
}

type memberInput struct {
	Member
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Password string `json:"password"`
	New      bool   `json:"new"` // create a new account
}

func (s *Server) saveMember(tx *Tx, a *Access, uid int64, in memberInput, isNew bool) error {
	if in.Role != "manager" {
		in.Role = "member"
	}
	var oldRole string
	tx.QueryRow(`SELECT role FROM project_members WHERE project_id=? AND user_id=?`, a.ProjectID, uid).Scan(&oldRole)
	if (in.Role == "manager" || oldRole == "manager") && in.Role != oldRole && !a.IsAdmin {
		return forbidden("Only the Admin can make someone a project manager.")
	}
	in.Member.fill()
	in.Perms = in.Perms.Clean()
	// Locations and categories must belong to this project.
	keep := func(table string, ids []int64) []int64 {
		out := []int64{}
		for _, id := range ids {
			var n int
			tx.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&n)
			if n > 0 {
				out = append(out, id)
			}
		}
		return out
	}
	perms, _ := json.Marshal(in.Perms)
	locs, _ := json.Marshal(keep("locations", in.Locations))
	cats, _ := json.Marshal(keep("categories", in.Categories))
	hidden, _ := json.Marshal(in.Hidden)
	_, err := tx.Exec(`INSERT INTO project_members(project_id,user_id,role,perms,locations,categories,hidden,own_only,created_at) VALUES(?,?,?,?,?,?,?,?,?)
		ON CONFLICT(project_id,user_id) DO UPDATE SET role=excluded.role, perms=excluded.perms, locations=excluded.locations,
		categories=excluded.categories, hidden=excluded.hidden, own_only=excluded.own_only`,
		a.ProjectID, uid, in.Role, string(perms), string(locs), string(cats), string(hidden), in.OwnOnly, now())
	return err
}

func (s *Server) handleAddMember(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can manage the team.")
	}
	var in memberInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var uid int64
	var name string
	if in.New {
		if uid, err = createAccount(tx, in.Username, in.Name, in.Password); err != nil {
			return err
		}
		name = strings.TrimSpace(in.Name)
		audit(tx, 0, a.ID, "user.create", "user", uid, "Added account "+name)
	} else {
		username := strings.TrimSpace(in.Username)
		var admin bool
		if err := tx.QueryRow(`SELECT id, name, is_owner FROM users WHERE username=?`, username).Scan(&uid, &name, &admin); err != nil {
			return bad("There's no account with the username " + username + ". Create a new one instead.")
		}
		if admin {
			return bad("The Admin already has access to every project.")
		}
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM project_members WHERE project_id=? AND user_id=?`, a.ProjectID, uid).Scan(&n)
		if n > 0 {
			return bad(name + " is already in this project.")
		}
	}
	if err := s.saveMember(tx, a, uid, in, true); err != nil {
		return err
	}
	audit(tx, a.ProjectID, a.ID, "member.add", "user", uid, fmt.Sprintf("Added %s to the project as %s", name, roleLabel(in.Role)))
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int64{"user_id": uid})
	return nil
}

func roleLabel(r string) string {
	if r == "manager" {
		return "project manager"
	}
	return "member"
}

func (s *Server) handleUpdateMember(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can manage the team.")
	}
	uid, err := pathID(r, "uid")
	if err != nil {
		return err
	}
	var in memberInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var name string
	if err := tx.QueryRow(`SELECT u.name FROM project_members m JOIN users u ON u.id=m.user_id WHERE m.project_id=? AND m.user_id=?`, a.ProjectID, uid).Scan(&name); err != nil {
		return notFound("That person isn't in this project.")
	}
	if uid == a.ID && !a.IsAdmin {
		return forbidden("Ask the Admin to change your own access.")
	}
	if err := s.saveMember(tx, a, uid, in, false); err != nil {
		return err
	}
	audit(tx, a.ProjectID, a.ID, "member.update", "user", uid, "Changed access for "+name)
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleRemoveMember(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Full() {
		return forbidden("Only the project manager or the Admin can manage the team.")
	}
	uid, err := pathID(r, "uid")
	if err != nil {
		return err
	}
	var name, role string
	if err := s.DB.QueryRow(`SELECT u.name, m.role FROM project_members m JOIN users u ON u.id=m.user_id WHERE m.project_id=? AND m.user_id=?`, a.ProjectID, uid).Scan(&name, &role); err != nil {
		return notFound("That person isn't in this project.")
	}
	if role == "manager" && !a.IsAdmin {
		return forbidden("Only the Admin can remove a project manager.")
	}
	if uid == a.ID && !a.IsAdmin {
		return forbidden("You can't remove yourself.")
	}
	s.DB.Exec(`DELETE FROM project_members WHERE project_id=? AND user_id=?`, a.ProjectID, uid)
	audit(s.DB, a.ProjectID, a.ID, "member.remove", "user", uid, "Removed "+name+" from the project")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// ---- Activity log ----

type auditEntry struct {
	ID        int64   `json:"id"`
	Action    string  `json:"action"`
	Details   string  `json:"details"`
	CreatedAt string  `json:"created_at"`
	User      *string `json:"user"`
	Project   *string `json:"project"`
}

func (s *Server) auditEntries(cond string, args []any, before int64) ([]auditEntry, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := s.DB.Query(`SELECT a.id, a.action, a.details, a.created_at, u.name, p.name FROM audit a
		LEFT JOIN users u ON u.id=a.user_id LEFT JOIN projects p ON p.id=a.project_id
		WHERE a.id<? AND `+cond+` ORDER BY a.id DESC LIMIT 100`, append([]any{before}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []auditEntry{}
	for rows.Next() {
		var e auditEntry
		if err := rows.Scan(&e.ID, &e.Action, &e.Details, &e.CreatedAt, &e.User, &e.Project); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Can("reports.view") {
		return forbidden("You don't have access to the activity log.")
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	cond, args := "a.project_id=?", []any{a.ProjectID}
	if uid, _ := strconv.ParseInt(r.URL.Query().Get("user"), 10, 64); uid > 0 {
		cond += " AND a.user_id=?"
		args = append(args, uid)
	}
	e, err := s.auditEntries(cond, args, before)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"entries": e})
	return nil
}

// handleAuditAll is the Admin's view of everything, across every project.
func (s *Server) handleAuditAll(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	q := r.URL.Query()
	before, _ := strconv.ParseInt(q.Get("before"), 10, 64)
	cond, args := "1=1", []any{}
	if pid, _ := strconv.ParseInt(q.Get("project"), 10, 64); pid > 0 {
		cond += " AND a.project_id=?"
		args = append(args, pid)
	}
	if uid, _ := strconv.ParseInt(q.Get("user"), 10, 64); uid > 0 {
		cond += " AND a.user_id=?"
		args = append(args, uid)
	}
	e, err := s.auditEntries(cond, args, before)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"entries": e})
	return nil
}
