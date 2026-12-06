package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type itemRow struct {
	ID           int64             `json:"id"`
	SKU          string            `json:"sku"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	CategoryID   *int64            `json:"category_id"`
	Category     string            `json:"category"`
	Unit         string            `json:"unit"`
	Barcode      string            `json:"barcode"`
	Cost         float64           `json:"cost"`
	Price        float64           `json:"price"`
	ReorderLevel float64           `json:"reorder_level"`
	Custom       map[string]string `json:"custom"`
	Archived     bool              `json:"archived"`
	CreatedAt    string            `json:"created_at"`
	UpdatedAt    string            `json:"updated_at"`
}

const itemCols = `i.id, COALESCE(i.sku,''), i.name, i.description, i.category_id, COALESCE(c.name,''), i.unit, i.barcode,
  i.cost, i.price, i.reorder_level, i.custom, i.archived, i.created_at, i.updated_at`

func scanItem(sc interface{ Scan(...any) error }, extra ...any) (*itemRow, error) {
	it := &itemRow{}
	var custom string
	dest := []any{&it.ID, &it.SKU, &it.Name, &it.Description, &it.CategoryID, &it.Category, &it.Unit, &it.Barcode,
		&it.Cost, &it.Price, &it.ReorderLevel, &custom, &it.Archived, &it.CreatedAt, &it.UpdatedAt}
	if err := sc.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(custom), &it.Custom)
	if it.Custom == nil {
		it.Custom = map[string]string{}
	}
	return it, nil
}

func getItem(q queryer, id int64) (*itemRow, error) {
	return scanItem(q.QueryRow(`SELECT `+itemCols+` FROM items i LEFT JOIN categories c ON c.id=i.category_id WHERE i.id=?`, id))
}

// itemOut is what users see; cost is hidden unless they may see costs.
type itemOut struct {
	*itemRow
	Cost  *float64 `json:"cost"`
	Qty   float64  `json:"qty"`
	Value *float64 `json:"value,omitempty"`
	Low   bool     `json:"low"`
}

func present(u *User, it *itemRow, qty float64) itemOut {
	o := itemOut{itemRow: it, Qty: qty, Low: it.ReorderLevel > 0 && qty <= it.ReorderLevel}
	if u.Can("costs.view") {
		c := it.Cost
		v := it.Cost * qty
		o.Cost, o.Value = &c, &v
	}
	return o
}

// locFilter returns an SQL condition limiting stock rows to locations the user may see.
func locFilter(u *User, col string) (string, []any) {
	if u.IsOwner || len(u.Locations) == 0 {
		return "", nil
	}
	ph := strings.TrimSuffix(strings.Repeat("?,", len(u.Locations)), ",")
	args := make([]any, len(u.Locations))
	for i, l := range u.Locations {
		args[i] = l
	}
	return fmt.Sprintf(" AND %s IN (%s)", col, ph), args
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "items.view"); err != nil {
		return err
	}
	qv := r.URL.Query()
	stockCond, stockArgs := locFilter(u, "s.location_id")
	if loc, _ := strconv.ParseInt(qv.Get("location"), 10, 64); loc > 0 {
		if !u.CanLocation(loc) {
			return forbidden("You don't have access to that location.")
		}
		stockCond, stockArgs = " AND s.location_id=?", []any{loc}
	}
	where := []string{"i.archived=?"}
	args := append([]any{}, stockArgs...)
	args = append(args, qv.Get("archived") == "1")
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		like := "%" + q + "%"
		where = append(where, "(i.name LIKE ? OR i.sku LIKE ? OR i.barcode LIKE ? OR i.description LIKE ? OR i.custom LIKE ?)")
		args = append(args, like, like, like, like, like)
	}
	if cat, _ := strconv.ParseInt(qv.Get("category"), 10, 64); cat > 0 {
		where = append(where, "i.category_id=?")
		args = append(args, cat)
	}
	inner := `SELECT ` + itemCols + `, COALESCE((SELECT SUM(s.qty) FROM stock s WHERE s.item_id=i.id` + stockCond + `),0) AS qty
		FROM items i LEFT JOIN categories c ON c.id=i.category_id WHERE ` + strings.Join(where, " AND ")
	outer := `SELECT * FROM (` + inner + `) x WHERE 1=1`
	if qv.Get("location") != "" {
		outer += ` AND EXISTS(SELECT 1 FROM stock s WHERE s.item_id=x.id AND s.qty<>0` + stockCond + `)`
		args = append(args, stockArgs...)
	}
	if qv.Get("low") == "1" {
		outer += ` AND x.reorder_level>0 AND x.qty<=x.reorder_level`
	}
	order := map[string]string{"name": "x.name COLLATE NOCASE", "qty": "x.qty", "sku": "x.sku COLLATE NOCASE", "updated": "x.updated_at DESC", "category": "x.category_id"}[qv.Get("sort")]
	if order == "" {
		order = "x.name COLLATE NOCASE"
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM (`+outer+`)`, args...).Scan(&total); err != nil {
		return err
	}
	limit, _ := strconv.Atoi(qv.Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset, _ := strconv.Atoi(qv.Get("offset"))
	rows, err := s.DB.Query(outer+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return err
	}
	defer rows.Close()
	items := []itemOut{}
	for rows.Next() {
		var qty float64
		it, err := scanItem(rows, &qty)
		if err != nil {
			return err
		}
		items = append(items, present(u, it, qty))
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
	return nil
}

type stockAt struct {
	LocationID int64   `json:"location_id"`
	Location   string  `json:"location"`
	Qty        float64 `json:"qty"`
}

func (s *Server) itemStock(u *User, id int64) ([]stockAt, float64, error) {
	cond, args := locFilter(u, "s.location_id")
	rows, err := s.DB.Query(`SELECT s.location_id, l.name, s.qty FROM stock s JOIN locations l ON l.id=s.location_id
		WHERE s.item_id=?`+cond+` AND (s.qty<>0 OR l.archived=0) ORDER BY l.name`, append([]any{id}, args...)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []stockAt{}
	var total float64
	for rows.Next() {
		var x stockAt
		if err := rows.Scan(&x.LocationID, &x.Location, &x.Qty); err != nil {
			return nil, 0, err
		}
		if x.Qty != 0 {
			out = append(out, x)
		}
		total += x.Qty
	}
	return out, total, nil
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "items.view"); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	it, err := getItem(s.DB, id)
	if err != nil {
		return err
	}
	stock, total, err := s.itemStock(u, id)
	if err != nil {
		return err
	}
	moves, err := s.movements(u, "m.item_id=?", []any{id}, 100)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"item": present(u, it, total), "stock": stock, "movements": moves})
	return nil
}

// handleLookup finds an item by exact barcode or SKU, for barcode scanners.
func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "items.view"); err != nil {
		return err
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		return notFound("No code given.")
	}
	var id int64
	err := s.DB.QueryRow(`SELECT id FROM items WHERE archived=0 AND (barcode=? OR sku=?) ORDER BY barcode=? DESC LIMIT 1`, code, code, code).Scan(&id)
	if err != nil {
		return notFound("No item with that barcode or SKU.")
	}
	it, err := getItem(s.DB, id)
	if err != nil {
		return err
	}
	stock, total, _ := s.itemStock(u, id)
	writeJSON(w, 200, map[string]any{"item": present(u, it, total), "stock": stock})
	return nil
}

type moveOut struct {
	ID         int64   `json:"id"`
	ItemID     int64   `json:"item_id"`
	ItemName   string  `json:"item_name"`
	ItemSKU    string  `json:"item_sku"`
	Unit       string  `json:"unit"`
	Type       string  `json:"type"`
	From       *string `json:"from"`
	To         *string `json:"to"`
	Qty        float64 `json:"qty"`
	Note       string  `json:"note"`
	Reference  string  `json:"reference"`
	User       *string `json:"user"`
	ApprovedBy *string `json:"approved_by"`
	CreatedAt  string  `json:"created_at"`
}

func (s *Server) movements(u *User, cond string, args []any, limit int) ([]moveOut, error) {
	q := `SELECT m.id, m.item_id, i.name, COALESCE(i.sku,''), i.unit, m.type, lf.name, lt.name, m.qty, m.note, m.reference, us.name, ap.name, m.created_at
		FROM movements m JOIN items i ON i.id=m.item_id
		LEFT JOIN locations lf ON lf.id=m.from_location LEFT JOIN locations lt ON lt.id=m.to_location
		LEFT JOIN users us ON us.id=m.user_id LEFT JOIN users ap ON ap.id=m.approved_by
		WHERE ` + cond
	if !u.IsOwner && len(u.Locations) > 0 {
		c1, a1 := locFilter(u, "m.from_location")
		c2, a2 := locFilter(u, "m.to_location")
		q += ` AND ((1=1` + c1 + `) OR (1=1` + c2 + `))`
		args = append(append(args, a1...), a2...)
	}
	q += ` ORDER BY m.id DESC LIMIT ?`
	rows, err := s.DB.Query(q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []moveOut{}
	for rows.Next() {
		var m moveOut
		if err := rows.Scan(&m.ID, &m.ItemID, &m.ItemName, &m.ItemSKU, &m.Unit, &m.Type, &m.From, &m.To, &m.Qty, &m.Note, &m.Reference, &m.User, &m.ApprovedBy, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Server) handleMovements(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "items.view"); err != nil {
		return err
	}
	qv := r.URL.Query()
	cond, args := "1=1", []any{}
	if t := qv.Get("type"); t != "" {
		cond += " AND m.type=?"
		args = append(args, t)
	}
	if id, _ := strconv.ParseInt(qv.Get("item"), 10, 64); id > 0 {
		cond += " AND m.item_id=?"
		args = append(args, id)
	}
	if loc, _ := strconv.ParseInt(qv.Get("location"), 10, 64); loc > 0 {
		cond += " AND (m.from_location=? OR m.to_location=?)"
		args = append(args, loc, loc)
	}
	if from := qv.Get("from"); from != "" {
		cond += " AND m.created_at>=?"
		args = append(args, from)
	}
	if to := qv.Get("to"); to != "" {
		cond += " AND m.created_at<?"
		args = append(args, to)
	}
	limit, _ := strconv.Atoi(qv.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	m, err := s.movements(u, cond, args, limit)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"movements": m})
	return nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request, u *User) error {
	out := map[string]any{}
	if u.Can("items.view") {
		cond, args := locFilter(u, "s.location_id")
		var items, low int
		var units, value float64
		s.DB.QueryRow(`SELECT COUNT(*) FROM items WHERE archived=0`).Scan(&items)
		s.DB.QueryRow(`SELECT COALESCE(SUM(s.qty),0), COALESCE(SUM(s.qty*i.cost),0) FROM stock s JOIN items i ON i.id=s.item_id WHERE i.archived=0`+cond, args...).Scan(&units, &value)
		lowRows, err := s.DB.Query(`SELECT * FROM (SELECT i.id, i.name, COALESCE(i.sku,''), i.unit, i.reorder_level,
			COALESCE((SELECT SUM(s.qty) FROM stock s WHERE s.item_id=i.id`+cond+`),0) AS qty
			FROM items i WHERE i.archived=0 AND i.reorder_level>0) WHERE qty<=reorder_level ORDER BY qty/reorder_level, name`, args...)
		if err != nil {
			return err
		}
		lowList := []map[string]any{}
		for lowRows.Next() {
			var id int64
			var name, sku, unit string
			var reorder, qty float64
			lowRows.Scan(&id, &name, &sku, &unit, &reorder, &qty)
			low++
			if len(lowList) < 10 {
				lowList = append(lowList, map[string]any{"id": id, "name": name, "sku": sku, "unit": unit, "reorder_level": reorder, "qty": qty})
			}
		}
		lowRows.Close()
		var locs int
		s.DB.QueryRow(`SELECT COUNT(*) FROM locations WHERE archived=0`).Scan(&locs)
		out["items"] = items
		out["units"] = units
		out["low_count"] = low
		out["low"] = lowList
		out["locations"] = locs
		if u.Can("costs.view") {
			out["value"] = value
		}
		since := time.Now().UTC().AddDate(0, 0, -7).Format(time.RFC3339)
		var moves7 int
		s.DB.QueryRow(`SELECT COUNT(*) FROM movements WHERE created_at>=?`, since).Scan(&moves7)
		out["moves_7d"] = moves7
		recent, err := s.movements(u, "1=1", nil, 12)
		if err != nil {
			return err
		}
		out["recent"] = recent
	}
	var pending int
	if u.IsOwner {
		s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE status='pending'`).Scan(&pending)
	} else {
		s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE status='pending' AND user_id=?`, u.ID).Scan(&pending)
	}
	out["pending"] = pending
	writeJSON(w, 200, out)
	return nil
}

// handleMeta returns the lists the screens need: locations, categories, units.
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request, u *User) error {
	locs, err := s.listLocations(false)
	if err != nil {
		return err
	}
	mine := []locationRow{}
	for _, l := range locs {
		if u.CanLocation(l.ID) {
			mine = append(mine, l)
		}
	}
	cats, err := s.listCategories()
	if err != nil {
		return err
	}
	units := []string{}
	rows, _ := s.DB.Query(`SELECT DISTINCT unit FROM items ORDER BY unit`)
	for rows != nil && rows.Next() {
		var x string
		rows.Scan(&x)
		units = append(units, x)
	}
	if rows != nil {
		rows.Close()
	}
	var pending int
	if u.IsOwner {
		s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE status='pending'`).Scan(&pending)
	}
	writeJSON(w, 200, map[string]any{"locations": mine, "all_locations": locs, "categories": cats, "units": units, "pending": pending})
	return nil
}

// ---- Locations & categories ----

type locationRow struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	Archived    bool    `json:"archived"`
	Items       int     `json:"items"`
	Units       float64 `json:"units"`
}

func (s *Server) listLocations(withArchived bool) ([]locationRow, error) {
	q := `SELECT l.id, l.name, l.description, l.archived,
		(SELECT COUNT(*) FROM stock s JOIN items i ON i.id=s.item_id WHERE s.location_id=l.id AND s.qty<>0 AND i.archived=0),
		(SELECT COALESCE(SUM(s.qty),0) FROM stock s JOIN items i ON i.id=s.item_id WHERE s.location_id=l.id AND i.archived=0)
		FROM locations l`
	if !withArchived {
		q += ` WHERE l.archived=0`
	}
	rows, err := s.DB.Query(q + ` ORDER BY l.archived, l.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []locationRow{}
	for rows.Next() {
		var l locationRow
		if err := rows.Scan(&l.ID, &l.Name, &l.Description, &l.Archived, &l.Items, &l.Units); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func (s *Server) handleListLocations(w http.ResponseWriter, r *http.Request, u *User) error {
	locs, err := s.listLocations(true)
	if err != nil {
		return err
	}
	out := []locationRow{}
	for _, l := range locs {
		if u.CanLocation(l.ID) {
			out = append(out, l)
		}
	}
	writeJSON(w, 200, map[string]any{"locations": out})
	return nil
}

func (s *Server) handleSaveLocation(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "setup.manage"); err != nil {
		return err
	}
	var in struct {
		Name, Description string
		Archived          bool
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Every location needs a name.")
	}
	var id int64
	var err error
	if r.Method == http.MethodPost {
		var res sql.Result
		res, err = s.DB.Exec(`INSERT INTO locations(name,description) VALUES(?,?)`, in.Name, strings.TrimSpace(in.Description))
		if err == nil {
			id, _ = res.LastInsertId()
			audit(s.DB, u.ID, "location.create", "location", id, "Added location "+in.Name)
		}
	} else {
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
		_, err = s.DB.Exec(`UPDATE locations SET name=?, description=?, archived=? WHERE id=?`, in.Name, strings.TrimSpace(in.Description), in.Archived, id)
		if err == nil {
			audit(s.DB, u.ID, "location.update", "location", id, "Updated location "+in.Name)
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return bad("There's already a location called " + in.Name + ".")
		}
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
	return nil
}

type FieldDef struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Type    string   `json:"type"` // text, number, date, choice
	Choices []string `json:"choices,omitempty"`
}

type categoryRow struct {
	ID     int64      `json:"id"`
	Name   string     `json:"name"`
	Fields []FieldDef `json:"fields"`
	Items  int        `json:"items"`
}

func (s *Server) listCategories() ([]categoryRow, error) {
	rows, err := s.DB.Query(`SELECT c.id, c.name, c.fields, (SELECT COUNT(*) FROM items i WHERE i.category_id=c.id AND i.archived=0) FROM categories c ORDER BY c.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []categoryRow{}
	for rows.Next() {
		var c categoryRow
		var f string
		if err := rows.Scan(&c.ID, &c.Name, &f, &c.Items); err != nil {
			return nil, err
		}
		json.Unmarshal([]byte(f), &c.Fields)
		if c.Fields == nil {
			c.Fields = []FieldDef{}
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request, u *User) error {
	cats, err := s.listCategories()
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"categories": cats})
	return nil
}

func fieldKey(label string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(label)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			b.WriteRune('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

func (s *Server) handleSaveCategory(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "setup.manage"); err != nil {
		return err
	}
	var in struct {
		Name   string
		Fields []FieldDef
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Every category needs a name.")
	}
	seen := map[string]bool{}
	fields := []FieldDef{}
	for _, f := range in.Fields {
		f.Label = strings.TrimSpace(f.Label)
		if f.Label == "" {
			continue
		}
		if f.Key == "" {
			f.Key = fieldKey(f.Label)
		}
		if f.Key == "" || seen[f.Key] {
			return bad("Each custom field needs a different name.")
		}
		seen[f.Key] = true
		switch f.Type {
		case "number", "date", "choice":
		default:
			f.Type = "text"
		}
		if f.Type != "choice" {
			f.Choices = nil
		}
		fields = append(fields, f)
	}
	fj, _ := json.Marshal(fields)
	var id int64
	var err error
	if r.Method == http.MethodPost {
		var res sql.Result
		res, err = s.DB.Exec(`INSERT INTO categories(name,fields) VALUES(?,?)`, in.Name, string(fj))
		if err == nil {
			id, _ = res.LastInsertId()
			audit(s.DB, u.ID, "category.create", "category", id, "Added category "+in.Name)
		}
	} else {
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
		_, err = s.DB.Exec(`UPDATE categories SET name=?, fields=? WHERE id=?`, in.Name, string(fj), id)
		if err == nil {
			audit(s.DB, u.ID, "category.update", "category", id, "Updated category "+in.Name)
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return bad("There's already a category called " + in.Name + ".")
		}
		return err
	}
	writeJSON(w, 200, map[string]any{"ok": true, "id": id})
	return nil
}

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "setup.manage"); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var name string
	if err := s.DB.QueryRow(`SELECT name FROM categories WHERE id=?`, id).Scan(&name); err != nil {
		return err
	}
	s.DB.Exec(`DELETE FROM categories WHERE id=?`, id)
	audit(s.DB, u.ID, "category.delete", "category", id, "Deleted category "+name+" (its items are kept, uncategorised)")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// ---- Activity log, settings, backup ----

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "reports.view"); err != nil {
		return err
	}
	before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := s.DB.Query(`SELECT a.id, a.action, a.details, a.created_at, u.name FROM audit a LEFT JOIN users u ON u.id=a.user_id WHERE a.id<? ORDER BY a.id DESC LIMIT 100`, before)
	if err != nil {
		return err
	}
	defer rows.Close()
	type entry struct {
		ID        int64   `json:"id"`
		Action    string  `json:"action"`
		Details   string  `json:"details"`
		CreatedAt string  `json:"created_at"`
		User      *string `json:"user"`
	}
	out := []entry{}
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.ID, &e.Action, &e.Details, &e.CreatedAt, &e.User); err != nil {
			return err
		}
		out = append(out, e)
	}
	writeJSON(w, 200, map[string]any{"entries": out})
	return nil
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	writeJSON(w, 200, map[string]any{
		"company":        getSetting(s.DB, "company", ""),
		"currency":       getSetting(s.DB, "currency", "USD"),
		"allow_negative": getSetting(s.DB, "allow_negative", "0") == "1",
	})
	return nil
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	var in struct {
		Company       string `json:"company"`
		Currency      string `json:"currency"`
		AllowNegative bool   `json:"allow_negative"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if c := strings.TrimSpace(in.Company); c != "" {
		setSetting(s.DB, "company", c)
	}
	if c := strings.TrimSpace(in.Currency); c != "" {
		setSetting(s.DB, "currency", strings.ToUpper(c))
	}
	neg := "0"
	if in.AllowNegative {
		neg = "1"
	}
	setSetting(s.DB, "allow_negative", neg)
	audit(s.DB, u.ID, "settings.update", "", 0, "Changed settings")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// handleBackup sends the Owner a complete copy of the database.
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "stockroom-backup")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "backup.db")
	if _, err := s.DB.Exec(`VACUUM INTO ?`, path); err != nil {
		return err
	}
	audit(s.DB, u.ID, "backup", "", 0, "Downloaded a backup")
	name := "stockroom-backup-" + time.Now().Format("2006-01-02") + ".db"
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
	return nil
}
