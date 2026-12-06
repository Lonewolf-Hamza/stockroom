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
	ID             int64             `json:"id"`
	SKU            string            `json:"sku"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	CategoryID     *int64            `json:"category_id"`
	Category       string            `json:"category"`
	IsAsset        bool              `json:"is_asset"`
	Kind           string            `json:"kind"` // asset, stock or consumable (from its category)
	Unit           string            `json:"unit"`
	Barcode        string            `json:"barcode"`
	Cost           float64           `json:"-"`
	Price          float64           `json:"price"`
	ReorderLevel   float64           `json:"reorder_level"`
	Custom         map[string]string `json:"custom"`
	Serial         string            `json:"serial"`
	Brand          string            `json:"brand"`
	Model          string            `json:"model"`
	Status         string            `json:"status"`
	Condition      string            `json:"condition"`
	Fault          string            `json:"fault"`
	FaultDate      string            `json:"fault_date"`
	AssignedTo     string            `json:"assigned_to"`
	AssignedUserID *int64            `json:"assigned_user_id"`
	EmployeeID     *int64            `json:"employee_id"`
	PurchaseDate   string            `json:"purchase_date"`
	WarrantyExpiry string            `json:"warranty_expiry"`
	Archived       bool              `json:"archived"`
	CreatedAt      string            `json:"created_at"`
	UpdatedAt      string            `json:"updated_at"`
}

const itemCols = `i.id, COALESCE(i.sku,''), i.name, i.description, i.category_id, COALESCE(c.name,''), COALESCE(c.kind,'')='asset', COALESCE(c.kind,'stock'), i.unit, i.barcode,
  i.cost, i.price, i.reorder_level, i.custom, i.serial, i.brand, i.model, i.status, i.condition, i.fault, i.fault_date,
  i.assigned_to, i.assigned_user_id, i.employee_id, i.purchase_date, i.warranty_expiry, i.archived, i.created_at, i.updated_at`

func scanItem(sc interface{ Scan(...any) error }, extra ...any) (*itemRow, error) {
	it := &itemRow{}
	var custom string
	dest := []any{&it.ID, &it.SKU, &it.Name, &it.Description, &it.CategoryID, &it.Category, &it.IsAsset, &it.Kind, &it.Unit, &it.Barcode,
		&it.Cost, &it.Price, &it.ReorderLevel, &custom, &it.Serial, &it.Brand, &it.Model, &it.Status, &it.Condition, &it.Fault, &it.FaultDate,
		&it.AssignedTo, &it.AssignedUserID, &it.EmployeeID, &it.PurchaseDate, &it.WarrantyExpiry, &it.Archived, &it.CreatedAt, &it.UpdatedAt}
	if err := sc.Scan(append(dest, extra...)...); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(custom), &it.Custom)
	if it.Custom == nil {
		it.Custom = map[string]string{}
	}
	return it, nil
}

func getItem(q queryer, pid, id int64) (*itemRow, error) {
	return scanItem(q.QueryRow(`SELECT `+itemCols+` FROM items i LEFT JOIN categories c ON c.id=i.category_id WHERE i.id=? AND i.project_id=?`, id, pid))
}

// itemOut is what a person sees: fields hidden from them are blanked out.
type itemOut struct {
	*itemRow
	Cost     *float64 `json:"cost"`
	Qty      float64  `json:"qty"`
	Value    *float64 `json:"value,omitempty"`
	Low      bool     `json:"low"`
	Location string   `json:"location,omitempty"` // for assets: where it is
	Hidden   []string `json:"hidden,omitempty"`
}

func present(a *Access, it *itemRow, qty float64) itemOut {
	o := itemOut{itemRow: it, Qty: qty, Low: !it.IsAsset && it.ReorderLevel > 0 && qty <= it.ReorderLevel}
	if !a.Hides("cost") {
		c := it.Cost
		v := it.Cost * qty
		o.Cost, o.Value = &c, &v
	}
	cp := *it
	cp.Custom = map[string]string{}
	for k, v := range it.Custom {
		if !a.Hides(k) {
			cp.Custom[k] = v
		} else {
			o.Hidden = append(o.Hidden, k)
		}
	}
	if a.Hides("price") {
		cp.Price = 0
		o.Hidden = append(o.Hidden, "price")
	}
	if a.Hides("serial") {
		cp.Serial = ""
		o.Hidden = append(o.Hidden, "serial")
	}
	if a.Hides("barcode") {
		cp.Barcode = ""
		o.Hidden = append(o.Hidden, "barcode")
	}
	if a.Hides("assigned_to") {
		cp.AssignedTo, cp.AssignedUserID, cp.EmployeeID = "", nil, nil
		o.Hidden = append(o.Hidden, "assigned_to")
	}
	if a.Hides("purchase") {
		cp.PurchaseDate, cp.WarrantyExpiry = "", ""
		o.Hidden = append(o.Hidden, "purchase")
	}
	if a.Hides("cost") {
		o.Hidden = append(o.Hidden, "cost")
	}
	o.itemRow = &cp
	return o
}

// inList builds "col IN (?,?,?)".
func inList(col string, ids []int64) (string, []any) {
	ph := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, l := range ids {
		args[i] = l
	}
	return fmt.Sprintf(" AND %s IN (%s)", col, ph), args
}

// locFilter limits stock rows to the locations a person may see.
func locFilter(a *Access, col string) (string, []any) {
	if a.Full() || len(a.Locations) == 0 {
		return "", nil
	}
	return inList(col, a.allLocs)
}

// itemFilter limits items to the categories (and own assets) a person may see.
func itemFilter(a *Access, alias string) (string, []any) {
	cond, args := "", []any{}
	if !a.Full() && len(a.Categories) > 0 {
		c, ar := inList(alias+".category_id", a.Categories)
		cond, args = c, ar
	}
	if a.ownOnly() {
		cond += " AND " + alias + ".assigned_user_id=?"
		args = append(args, a.ID)
	}
	return cond, args
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "items.view"); err != nil {
		return err
	}
	qv := r.URL.Query()
	stockCond, stockArgs := locFilter(a, "s.location_id")
	if loc, _ := strconv.ParseInt(qv.Get("location"), 10, 64); loc > 0 {
		if !a.CanLocation(loc) {
			return forbidden("You don't have access to that location.")
		}
		stockCond, stockArgs = inList("s.location_id", expandLocations(s.DB, a.ProjectID, []int64{loc}))
	}
	where := []string{"i.project_id=?", "i.archived=?"}
	args := append([]any{}, stockArgs...)
	args = append(args, stockArgs...)
	args = append(args, a.ProjectID, qv.Get("archived") == "1")
	if q := strings.TrimSpace(qv.Get("q")); q != "" {
		like := "%" + q + "%"
		// Also the category ("printer" finds every printer) and, for those who may see who has what,
		// the holder's employee ID, phone and email ("John", "0300…", "john@…" finds all he has).
		cond := "i.name LIKE ? OR i.sku LIKE ? OR i.barcode LIKE ? OR i.serial LIKE ? OR i.brand LIKE ? OR i.model LIKE ? OR i.description LIKE ? OR i.custom LIKE ? OR c.name LIKE ?"
		args = append(args, like, like, like, like, like, like, like, like, like)
		if !a.Hides("assigned_to") {
			cond += " OR i.assigned_to LIKE ? OR i.employee_id IN (SELECT e.id FROM employees e WHERE e.project_id=? AND (e.name LIKE ? OR e.code LIKE ? OR e.phone LIKE ? OR e.email LIKE ?))"
			args = append(args, like, a.ProjectID, like, like, like, like)
			if d := digits(q); len(d) >= 4 && len(d) == len(strings.NewReplacer(" ", "", "-", "", "+", "", "(", "", ")", "").Replace(q)) {
				// A phone number typed differently: 0300-1234567 finds 0300 1234567.
				cond += " OR i.employee_id IN (SELECT e.id FROM employees e WHERE e.project_id=? AND REPLACE(REPLACE(REPLACE(e.phone,' ',''),'-',''),'+','') LIKE ?)"
				args = append(args, a.ProjectID, "%"+d+"%")
			}
		}
		where = append(where, "("+cond+")")
	}
	if !a.Hides("assigned_to") && !a.ownOnly() {
		if v, _ := strconv.ParseInt(qv.Get("employee"), 10, 64); v > 0 {
			where = append(where, "i.employee_id=?")
			args = append(args, v)
		}
		if v, _ := strconv.ParseInt(qv.Get("user"), 10, 64); v > 0 {
			where = append(where, "i.assigned_user_id=?")
			args = append(args, v)
		}
		switch qv.Get("assigned") {
		case "1": // given to someone
			where = append(where, "COALESCE(c.kind,'')='asset' AND i.assigned_to<>''")
		case "0": // nobody has it
			where = append(where, "COALESCE(c.kind,'')='asset' AND i.assigned_to=''")
		}
	}
	if cat, _ := strconv.ParseInt(qv.Get("category"), 10, 64); cat > 0 {
		where = append(where, "i.category_id=?")
		args = append(args, cat)
	}
	for _, f := range []string{"status", "condition"} {
		if v := qv.Get(f); v != "" {
			where = append(where, "i."+f+"=?")
			args = append(args, v)
		}
	}
	if qv.Get("faulty") == "1" {
		where = append(where, "i.condition IN ('not_working','partial')")
	}
	switch qv.Get("kind") {
	case "asset":
		where = append(where, "COALESCE(c.kind,'')='asset'")
	case "stock":
		where = append(where, "COALESCE(c.kind,'stock') NOT IN ('asset','consumable')")
	case "consumable":
		where = append(where, "c.kind='consumable'")
	case "counted": // stock and accessories: everything counted in quantities
		where = append(where, "COALESCE(c.kind,'')<>'asset'")
	}
	if qv.Get("mine") == "1" {
		where = append(where, "i.assigned_user_id=?")
		args = append(args, a.ID)
	}
	fc, fa := itemFilter(a, "i")
	inner := `SELECT ` + itemCols + `,
		COALESCE((SELECT SUM(s.qty) FROM stock s WHERE s.item_id=i.id` + stockCond + `),0) AS qty,
		COALESCE((SELECT l.id FROM stock s JOIN locations l ON l.id=s.location_id WHERE s.item_id=i.id AND s.qty>0` + stockCond + ` ORDER BY s.qty DESC LIMIT 1),0) AS loc
		FROM items i LEFT JOIN categories c ON c.id=i.category_id WHERE ` + strings.Join(where, " AND ") + fc
	args = append(args, fa...)
	outer := `SELECT * FROM (` + inner + `) x WHERE 1=1`
	if qv.Get("location") != "" {
		outer += ` AND EXISTS(SELECT 1 FROM stock s WHERE s.item_id=x.id AND s.qty<>0` + stockCond + `)`
		args = append(args, stockArgs...)
	}
	if qv.Get("low") == "1" {
		outer += ` AND x.reorder_level>0 AND x.qty<=x.reorder_level`
	}
	order := map[string]string{"name": "x.name COLLATE NOCASE", "qty": "x.qty", "sku": "x.sku COLLATE NOCASE", "updated": "x.updated_at DESC"}[qv.Get("sort")]
	if order == "" {
		order = "x.name COLLATE NOCASE, x.id"
	}
	var total int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM (`+outer+`) n`, args...).Scan(&total); err != nil {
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
	type pending struct {
		it  *itemRow
		qty float64
		loc int64
	}
	var list []pending
	for rows.Next() {
		var p pending
		it, err := scanItem(rows, &p.qty, &p.loc)
		if err != nil {
			rows.Close()
			return err
		}
		p.it = it
		list = append(list, p)
	}
	rows.Close()
	items := []itemOut{}
	for _, p := range list {
		o := present(a, p.it, p.qty)
		if p.it.IsAsset && p.loc != 0 {
			o.Location = locationPath(s.DB, p.loc)
		}
		items = append(items, o)
	}
	writeJSON(w, 200, map[string]any{"items": items, "total": total})
	return nil
}

type stockAt struct {
	LocationID int64   `json:"location_id"`
	Location   string  `json:"location"`
	Qty        float64 `json:"qty"`
}

func (s *Server) itemStock(a *Access, id int64) ([]stockAt, float64, error) {
	cond, args := locFilter(a, "s.location_id")
	rows, err := s.DB.Query(`SELECT s.location_id, s.qty FROM stock s JOIN locations l ON l.id=s.location_id
		WHERE s.item_id=? AND s.qty<>0`+cond, append([]any{id}, args...)...)
	if err != nil {
		return nil, 0, err
	}
	var out []stockAt
	var total float64
	for rows.Next() {
		var x stockAt
		if err := rows.Scan(&x.LocationID, &x.Qty); err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, x)
		total += x.Qty
	}
	rows.Close()
	for i := range out {
		out[i].Location = locationPath(s.DB, out[i].LocationID)
	}
	if out == nil {
		out = []stockAt{}
	}
	return out, total, nil
}

func (s *Server) loadVisibleItem(a *Access, id int64) (*itemRow, error) {
	it, err := getItem(s.DB, a.ProjectID, id)
	if err != nil {
		return nil, notFound("That item doesn't exist.")
	}
	if !canSeeItem(a, it) {
		return nil, forbidden("You don't have access to this item.")
	}
	return it, nil
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "items.view"); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	it, err := s.loadVisibleItem(a, id)
	if err != nil {
		return err
	}
	stock, total, err := s.itemStock(a, id)
	if err != nil {
		return err
	}
	moves, err := s.movements(a, "m.item_id=?", []any{id}, 100)
	if err != nil {
		return err
	}
	out := present(a, it, total)
	if it.IsAsset && len(stock) > 0 {
		out.Location = stock[0].Location
	}
	tickets, err := s.tickets(a, "t.item_id=?", []any{id}, 50)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"item": out, "stock": stock, "movements": moves, "tickets": tickets})
	return nil
}

// handleLookup finds an item by exact barcode, code or serial number, for barcode scanners.
func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "items.view"); err != nil {
		return err
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	if code == "" {
		return notFound("No code given.")
	}
	fc, fa := itemFilter(a, "i")
	var id int64
	err := s.DB.QueryRow(`SELECT id FROM items i WHERE i.project_id=? AND i.archived=0 AND (i.barcode=? OR i.sku=? OR (i.serial<>'' AND i.serial=?))`+fc+` ORDER BY i.barcode=? DESC LIMIT 1`,
		append(append([]any{a.ProjectID, code, code, code}, fa...), code)...).Scan(&id)
	if err != nil {
		return notFound("No item with that barcode, code or serial number.")
	}
	it, err := getItem(s.DB, a.ProjectID, id)
	if err != nil {
		return err
	}
	stock, total, _ := s.itemStock(a, id)
	writeJSON(w, 200, map[string]any{"item": present(a, it, total), "stock": stock})
	return nil
}

type moveOut struct {
	ID         int64   `json:"id"`
	ItemID     int64   `json:"item_id"`
	ItemName   string  `json:"item_name"`
	ItemSKU    string  `json:"item_sku"`
	Unit       string  `json:"unit"`
	Type       string  `json:"type"`
	FromID     *int64  `json:"-"`
	ToID       *int64  `json:"-"`
	From       *string `json:"from"`
	To         *string `json:"to"`
	Qty        float64 `json:"qty"`
	Note       string  `json:"note"`
	Reference  string  `json:"reference"`
	User       *string `json:"user"`
	ApprovedBy *string `json:"approved_by"`
	CreatedAt  string  `json:"created_at"`
}

func (s *Server) movements(a *Access, cond string, args []any, limit int) ([]moveOut, error) {
	q := `SELECT m.id, m.item_id, i.name, COALESCE(i.sku,''), i.unit, m.type, m.from_location, m.to_location, m.qty, m.note, m.reference, us.name, ap.name, m.created_at
		FROM movements m JOIN items i ON i.id=m.item_id
		LEFT JOIN users us ON us.id=m.user_id LEFT JOIN users ap ON ap.id=m.approved_by
		WHERE m.project_id=? AND ` + cond
	args = append([]any{a.ProjectID}, args...)
	fc, fa := itemFilter(a, "i")
	q += fc
	args = append(args, fa...)
	if !a.Full() && len(a.Locations) > 0 {
		c1, a1 := inList("m.from_location", a.allLocs)
		c2, a2 := inList("m.to_location", a.allLocs)
		q += ` AND ((1=1` + c1 + `) OR (1=1` + c2 + `) OR (m.from_location IS NULL AND m.to_location IS NULL))`
		args = append(append(args, a1...), a2...)
	}
	q += ` ORDER BY m.id DESC LIMIT ?`
	rows, err := s.DB.Query(q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	out := []moveOut{}
	for rows.Next() {
		var m moveOut
		if err := rows.Scan(&m.ID, &m.ItemID, &m.ItemName, &m.ItemSKU, &m.Unit, &m.Type, &m.FromID, &m.ToID, &m.Qty, &m.Note, &m.Reference, &m.User, &m.ApprovedBy, &m.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, m)
	}
	rows.Close()
	names := map[int64]string{}
	name := func(id *int64) *string {
		if id == nil {
			return nil
		}
		if _, ok := names[*id]; !ok {
			names[*id] = locationPath(s.DB, *id)
		}
		n := names[*id]
		return &n
	}
	for i := range out {
		out[i].From, out[i].To = name(out[i].FromID), name(out[i].ToID)
	}
	return out, nil
}

func (s *Server) handleMovements(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "items.view"); err != nil {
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
		ids := expandLocations(s.DB, a.ProjectID, []int64{loc})
		c1, a1 := inList("m.from_location", ids)
		c2, a2 := inList("m.to_location", ids)
		cond += " AND ((1=1" + c1 + ") OR (1=1" + c2 + "))"
		args = append(append(args, a1...), a2...)
	}
	if uid, _ := strconv.ParseInt(qv.Get("user"), 10, 64); uid > 0 {
		cond += " AND m.user_id=?"
		args = append(args, uid)
	}
	limit, _ := strconv.Atoi(qv.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	m, err := s.movements(a, cond, args, limit)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"movements": m})
	return nil
}

func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request, a *Access) error {
	out := map[string]any{}
	if a.Can("items.view") {
		cond, args := locFilter(a, "s.location_id")
		fc, fa := itemFilter(a, "i")
		var items, assets, consumables, low int
		var units, value float64
		s.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(COALESCE(c.kind,'')='asset'),0), COALESCE(SUM(COALESCE(c.kind,'')='consumable'),0) FROM items i LEFT JOIN categories c ON c.id=i.category_id
			WHERE i.project_id=? AND i.archived=0`+fc, append([]any{a.ProjectID}, fa...)...).Scan(&items, &assets, &consumables)
		out["consumables"] = consumables
		s.DB.QueryRow(`SELECT COALESCE(SUM(s.qty),0), COALESCE(SUM(s.qty*i.cost),0) FROM stock s JOIN items i ON i.id=s.item_id
			WHERE i.project_id=? AND i.archived=0`+cond+fc, append(append([]any{a.ProjectID}, args...), fa...)...).Scan(&units, &value)
		lowRows, err := s.DB.Query(`SELECT * FROM (SELECT i.id, i.name, COALESCE(i.sku,''), i.unit, i.reorder_level,
			COALESCE((SELECT SUM(s.qty) FROM stock s WHERE s.item_id=i.id`+cond+`),0) AS qty
			FROM items i WHERE i.project_id=? AND i.archived=0 AND i.reorder_level>0`+fc+`) lowq WHERE qty<=reorder_level ORDER BY qty/reorder_level, name`,
			append(append(append([]any{}, args...), a.ProjectID), fa...)...)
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
			if len(lowList) < 8 {
				lowList = append(lowList, map[string]any{"id": id, "name": name, "sku": sku, "unit": unit, "reorder_level": reorder, "qty": qty})
			}
		}
		lowRows.Close()
		out["items"], out["assets"], out["units"], out["low_count"], out["low"] = items, assets, units, low, lowList
		if !a.Hides("cost") {
			out["value"] = value
		}
		if assets > 0 {
			counts := func(col string) map[string]int {
				m := map[string]int{}
				rows, err := s.DB.Query(`SELECT i.`+col+`, COUNT(*) FROM items i JOIN categories c ON c.id=i.category_id
					WHERE i.project_id=? AND i.archived=0 AND c.kind='asset'`+fc+` GROUP BY 1`, append([]any{a.ProjectID}, fa...)...)
				if err != nil {
					return m
				}
				defer rows.Close()
				for rows.Next() {
					var k string
					var n int
					rows.Scan(&k, &n)
					m[k] = n
				}
				return m
			}
			out["by_status"] = counts("status")
			out["by_condition"] = counts("condition")
			type catCount struct {
				ID      int64  `json:"id"`
				Name    string `json:"name"`
				Total   int    `json:"total"`
				Faulty  int    `json:"faulty"`
				InStock int    `json:"in_stock"`
			}
			cats := []catCount{}
			rows, err := s.DB.Query(`SELECT c.id, c.name, COUNT(i.id), COALESCE(SUM(i.condition IN ('not_working','partial')),0), COALESCE(SUM(i.status='in_stock'),0)
				FROM categories c JOIN items i ON i.category_id=c.id AND i.archived=0 WHERE c.project_id=? AND c.kind='asset'`+fc+` GROUP BY c.id ORDER BY COUNT(i.id) DESC`,
				append([]any{a.ProjectID}, fa...)...)
			if err == nil {
				for rows.Next() {
					var c catCount
					rows.Scan(&c.ID, &c.Name, &c.Total, &c.Faulty, &c.InStock)
					cats = append(cats, c)
				}
				rows.Close()
			}
			out["asset_categories"] = cats
		}
		var openTickets int
		s.DB.QueryRow(`SELECT COUNT(*) FROM tickets t LEFT JOIN items i ON i.id=t.item_id WHERE t.project_id=? AND t.status NOT IN ('resolved','unrepairable')`, a.ProjectID).Scan(&openTickets)
		out["open_tickets"] = openTickets
		var locs int
		s.DB.QueryRow(`SELECT COUNT(*) FROM locations WHERE project_id=? AND archived=0 AND parent_id IS NULL`, a.ProjectID).Scan(&locs)
		out["locations"] = locs
		since := time.Now().UTC().AddDate(0, 0, -7).Format(time.RFC3339)
		var moves7 int
		s.DB.QueryRow(`SELECT COUNT(*) FROM movements WHERE project_id=? AND created_at>=?`, a.ProjectID, since).Scan(&moves7)
		out["moves_7d"] = moves7
		recent, err := s.movements(a, "1=1", nil, 10)
		if err != nil {
			return err
		}
		out["recent"] = recent
		if a.ownOnly() || !a.Full() {
			var mine int
			s.DB.QueryRow(`SELECT COUNT(*) FROM items WHERE project_id=? AND archived=0 AND assigned_user_id=?`, a.ProjectID, a.ID).Scan(&mine)
			out["mine"] = mine
		}
	}
	var pending int
	if a.Full() {
		s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE project_id=? AND status='pending'`, a.ProjectID).Scan(&pending)
	} else {
		s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE project_id=? AND status='pending' AND user_id=?`, a.ProjectID, a.ID).Scan(&pending)
	}
	out["pending"] = pending
	writeJSON(w, 200, out)
	return nil
}

// handleMeta returns the lists the screens need: locations, categories, units, people.
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request, a *Access) error {
	locs, err := s.listLocations(a.ProjectID, false)
	if err != nil {
		return err
	}
	mine := []locationRow{}
	for _, l := range locs {
		if a.CanLocation(l.ID) {
			mine = append(mine, l)
		}
	}
	cats, err := s.listCategories(a.ProjectID)
	if err != nil {
		return err
	}
	myCats := []categoryRow{}
	for _, c := range cats {
		id := c.ID
		if a.CanCategory(&id) {
			for i := range c.Fields {
				c.Fields[i].Hidden = a.Hides(c.Fields[i].Key)
			}
			myCats = append(myCats, c)
		}
	}
	units := []string{}
	rows, _ := s.DB.Query(`SELECT DISTINCT unit FROM items WHERE project_id=? ORDER BY unit`, a.ProjectID)
	for rows != nil && rows.Next() {
		var x string
		rows.Scan(&x)
		units = append(units, x)
	}
	if rows != nil {
		rows.Close()
	}
	people := []map[string]any{}
	if !a.Hides("assigned_to") {
		prow, _ := s.DB.Query(`SELECT u.id, u.name FROM users u JOIN project_members m ON m.user_id=u.id WHERE m.project_id=? AND u.active=1 ORDER BY u.name COLLATE NOCASE`, a.ProjectID)
		for prow != nil && prow.Next() {
			var id int64
			var name string
			prow.Scan(&id, &name)
			people = append(people, map[string]any{"id": id, "name": name})
		}
		if prow != nil {
			prow.Close()
		}
	}
	var pending int
	if a.Full() {
		s.DB.QueryRow(`SELECT COUNT(*) FROM requests WHERE project_id=? AND status='pending'`, a.ProjectID).Scan(&pending)
	}
	writeJSON(w, 200, map[string]any{"locations": mine, "all_locations": locs, "categories": myCats, "units": units, "people": people, "pending": pending,
		"statuses": assetStatuses, "conditions": assetConditions})
	return nil
}

// ---- Locations: sites, and departments inside them ----

type locationRow struct {
	ID          int64   `json:"id"`
	ParentID    *int64  `json:"parent_id"`
	Name        string  `json:"name"`
	Path        string  `json:"path"`
	Description string  `json:"description"`
	Archived    bool    `json:"archived"`
	Items       int     `json:"items"`
	Units       float64 `json:"units"`
}

// locationPath gives "Site › Department".
func locationPath(q queryer, id int64) string {
	var parts []string
	for i := 0; i < 5 && id != 0; i++ {
		var name string
		var parent sql.NullInt64
		if err := q.QueryRow(`SELECT name, parent_id FROM locations WHERE id=?`, id).Scan(&name, &parent); err != nil {
			break
		}
		parts = append([]string{name}, parts...)
		id = parent.Int64
	}
	return strings.Join(parts, " › ")
}

func (s *Server) listLocations(pid int64, withArchived bool) ([]locationRow, error) {
	q := `SELECT l.id, l.parent_id, l.name, l.description, l.archived,
		(SELECT COUNT(*) FROM stock s JOIN items i ON i.id=s.item_id WHERE s.location_id=l.id AND s.qty<>0 AND i.archived=0),
		(SELECT COALESCE(SUM(s.qty),0) FROM stock s JOIN items i ON i.id=s.item_id WHERE s.location_id=l.id AND i.archived=0)
		FROM locations l WHERE l.project_id=?`
	if !withArchived {
		q += ` AND l.archived=0`
	}
	rows, err := s.DB.Query(q+` ORDER BY l.name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	all := []locationRow{}
	for rows.Next() {
		var l locationRow
		if err := rows.Scan(&l.ID, &l.ParentID, &l.Name, &l.Description, &l.Archived, &l.Items, &l.Units); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, l)
	}
	rows.Close()
	// Order as a tree: each site followed by its departments.
	byParent := map[int64][]locationRow{}
	ids := map[int64]bool{}
	for _, l := range all {
		ids[l.ID] = true
	}
	for _, l := range all {
		p := int64(0)
		if l.ParentID != nil && ids[*l.ParentID] {
			p = *l.ParentID
		}
		byParent[p] = append(byParent[p], l)
	}
	out := []locationRow{}
	var walk func(p int64, prefix string, depth int)
	walk = func(p int64, prefix string, depth int) {
		if depth > 5 {
			return
		}
		for _, l := range byParent[p] {
			l.Path = prefix + l.Name
			out = append(out, l)
			walk(l.ID, l.Path+" › ", depth+1)
		}
	}
	walk(0, "", 0)
	return out, nil
}

func (s *Server) handleListLocations(w http.ResponseWriter, r *http.Request, a *Access) error {
	locs, err := s.listLocations(a.ProjectID, true)
	if err != nil {
		return err
	}
	out := []locationRow{}
	for _, l := range locs {
		if a.CanLocation(l.ID) {
			out = append(out, l)
		}
	}
	writeJSON(w, 200, map[string]any{"locations": out})
	return nil
}

// findOrCreateLocation finds "Site" or "Site › Department", creating what's missing.
func findOrCreateLocation(q queryer, pid int64, site, dept string) (int64, bool, error) {
	created := false
	get := func(parent *int64, name string) (int64, error) {
		var id int64
		var err error
		if parent == nil {
			err = q.QueryRow(`SELECT id FROM locations WHERE project_id=? AND parent_id IS NULL AND name=?`, pid, name).Scan(&id)
		} else {
			err = q.QueryRow(`SELECT id FROM locations WHERE project_id=? AND parent_id=? AND name=?`, pid, *parent, name).Scan(&id)
		}
		if err == sql.ErrNoRows {
			res, err := q.Exec(`INSERT INTO locations(project_id,parent_id,name) VALUES(?,?,?)`, pid, parent, name)
			if err != nil {
				return 0, err
			}
			created = true
			return res.LastInsertId()
		}
		return id, err
	}
	site, dept = strings.TrimSpace(site), strings.TrimSpace(dept)
	if site == "" {
		site, dept = dept, ""
	}
	if site == "" {
		return 0, false, nil
	}
	sid, err := get(nil, site)
	if err != nil || dept == "" {
		return sid, created, err
	}
	did, err := get(&sid, dept)
	return did, created, err
}

func (s *Server) handleSaveLocation(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "setup.manage"); err != nil {
		return err
	}
	var in struct {
		Name, Description string
		Archived          bool
		ParentID          *int64 `json:"parent_id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Every location needs a name.")
	}
	if in.ParentID != nil && *in.ParentID == 0 {
		in.ParentID = nil
	}
	if in.ParentID != nil {
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM locations WHERE id=? AND project_id=?`, *in.ParentID, a.ProjectID).Scan(&n)
		if n == 0 {
			return bad("That site doesn't exist.")
		}
	}
	var id int64
	var err error
	if r.Method == http.MethodPost {
		var res sql.Result
		res, err = s.DB.Exec(`INSERT INTO locations(project_id,parent_id,name,description) VALUES(?,?,?,?)`, a.ProjectID, in.ParentID, in.Name, strings.TrimSpace(in.Description))
		if err == nil {
			id, _ = res.LastInsertId()
			audit(s.DB, a.ProjectID, a.ID, "location.create", "location", id, "Added location "+locationPath(s.DB, id))
		}
	} else {
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM locations WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&n)
		if n == 0 {
			return notFound("That location doesn't exist.")
		}
		if in.ParentID != nil && *in.ParentID == id {
			return bad("A location can't be inside itself.")
		}
		_, err = s.DB.Exec(`UPDATE locations SET name=?, description=?, archived=?, parent_id=? WHERE id=?`, in.Name, strings.TrimSpace(in.Description), in.Archived, in.ParentID, id)
		if err == nil {
			audit(s.DB, a.ProjectID, a.ID, "location.update", "location", id, "Updated location "+locationPath(s.DB, id))
		}
	}
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return bad("There's already a location called " + in.Name + " there.")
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
	Hidden  bool     `json:"hidden,omitempty"` // hidden from the person asking
}

type categoryRow struct {
	ID     int64      `json:"id"`
	Name   string     `json:"name"`
	Kind   string     `json:"kind"` // stock or asset
	Fields []FieldDef `json:"fields"`
	Items  int        `json:"items"`
}

func (s *Server) listCategories(pid int64) ([]categoryRow, error) {
	rows, err := s.DB.Query(`SELECT c.id, c.name, c.kind, c.fields, (SELECT COUNT(*) FROM items i WHERE i.category_id=c.id AND i.archived=0)
		FROM categories c WHERE c.project_id=? ORDER BY c.name COLLATE NOCASE`, pid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []categoryRow{}
	for rows.Next() {
		var c categoryRow
		var f string
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &f, &c.Items); err != nil {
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

func (s *Server) handleListCategories(w http.ResponseWriter, r *http.Request, a *Access) error {
	cats, err := s.listCategories(a.ProjectID)
	if err != nil {
		return err
	}
	out := []categoryRow{}
	for _, c := range cats {
		id := c.ID
		if a.CanCategory(&id) {
			out = append(out, c)
		}
	}
	writeJSON(w, 200, map[string]any{"categories": out})
	return nil
}

func fieldKey(label string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(label)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_' || r == '/':
			b.WriteRune('_')
		}
	}
	k := b.String()
	for strings.Contains(k, "__") {
		k = strings.ReplaceAll(k, "__", "_")
	}
	return strings.Trim(k, "_")
}

func cleanFields(in []FieldDef) ([]FieldDef, error) {
	seen := map[string]bool{}
	fields := []FieldDef{}
	for _, f := range in {
		f.Label = strings.TrimSpace(f.Label)
		f.Hidden = false
		if f.Label == "" {
			continue
		}
		if f.Key == "" {
			f.Key = fieldKey(f.Label)
		}
		if f.Key == "" || seen[f.Key] {
			return nil, bad("Each custom field needs a different name.")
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
	return fields, nil
}

func (s *Server) handleSaveCategory(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "setup.manage"); err != nil {
		return err
	}
	var in struct {
		Name   string
		Kind   string
		Fields []FieldDef
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Every category needs a name.")
	}
	if !validKind(in.Kind) {
		in.Kind = "stock"
	}
	fields, err := cleanFields(in.Fields)
	if err != nil {
		return err
	}
	fj, _ := json.Marshal(fields)
	var id int64
	if r.Method == http.MethodPost {
		var res sql.Result
		res, err = s.DB.Exec(`INSERT INTO categories(project_id,name,kind,fields) VALUES(?,?,?,?)`, a.ProjectID, in.Name, in.Kind, string(fj))
		if err == nil {
			id, _ = res.LastInsertId()
			audit(s.DB, a.ProjectID, a.ID, "category.create", "category", id, "Added category "+in.Name)
		}
	} else {
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
		var oldKind string
		var items int
		if err := s.DB.QueryRow(`SELECT kind, (SELECT COUNT(*) FROM items WHERE category_id=categories.id) FROM categories WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&oldKind, &items); err != nil {
			return notFound("That category doesn't exist.")
		}
		// Stock and accessories are both counted, so a category can switch between them any time.
		// Assets are tracked one by one, so a category with items can't switch to or from them.
		if (oldKind == "asset") != (in.Kind == "asset") && items > 0 {
			return bad("This category already has items, so it can't switch between assets and counted items.")
		}
		_, err = s.DB.Exec(`UPDATE categories SET name=?, kind=?, fields=? WHERE id=?`, in.Name, in.Kind, string(fj), id)
		if err == nil {
			audit(s.DB, a.ProjectID, a.ID, "category.update", "category", id, "Updated category "+in.Name)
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

func (s *Server) handleDeleteCategory(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "setup.manage"); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var name string
	var items int
	if err := s.DB.QueryRow(`SELECT name, (SELECT COUNT(*) FROM items WHERE category_id=categories.id) FROM categories WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&name, &items); err != nil {
		return notFound("That category doesn't exist.")
	}
	if items > 0 {
		return bad(fmt.Sprintf("%s still has %d items. Move or delete them first.", name, items))
	}
	s.DB.Exec(`DELETE FROM categories WHERE id=?`, id)
	audit(s.DB, a.ProjectID, a.ID, "category.delete", "category", id, "Deleted category "+name)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// handleBackup sends the Admin a complete copy of the database.
func (s *Server) handleBackup(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireAdmin(u); err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "stockroom-backup")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "backup.db")
	if err := Backup(s.DB, path); err != nil {
		return err
	}
	audit(s.DB, 0, u.ID, "backup", "", 0, "Downloaded a backup")
	name := "stockroom-backup-" + time.Now().Format("2006-01-02") + ".db"
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
	return nil
}
