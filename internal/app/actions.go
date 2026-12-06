package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
)

// An action is a change to the inventory. Depending on the user's permission level it either runs
// straight away or becomes a request that waits for the Owner's approval.
type actionCtx struct {
	tx         *sql.Tx
	actor      *User // who asked for the change
	approverID int64 // the Owner who approved it, if it went through approval
}

type actionDef struct {
	perm string
	run  func(c *actionCtx, payload json.RawMessage) (result any, summary string, err error)
}

var actions map[string]actionDef

func init() {
	actions = map[string]actionDef{
		"item.create":    {"items.create", runItemCreate},
		"item.update":    {"items.edit", runItemUpdate},
		"item.delete":    {"items.delete", runItemDelete},
		"stock.receive":  {"stock.receive", runReceive},
		"stock.issue":    {"stock.issue", runIssue},
		"stock.transfer": {"stock.transfer", runTransfer},
		"stock.adjust":   {"stock.adjust", runAdjust},
		"data.import":    {"data.import", runImport},
	}
}

// withID merges the {id} path value into the JSON body as "id".
func withID(r *http.Request, body map[string]any) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	body["id"] = id
	return nil
}

func (s *Server) actionRoute(name string, prep func(*http.Request, map[string]any) error) handler {
	return func(w http.ResponseWriter, r *http.Request, u *User) error {
		body := map[string]any{}
		if r.ContentLength != 0 {
			if err := readJSON(r, &body); err != nil {
				return err
			}
		}
		if prep != nil {
			if err := prep(r, body); err != nil {
				return err
			}
		}
		raw, _ := json.Marshal(body)
		status, res, err := s.perform(u, name, raw)
		if err != nil {
			return err
		}
		writeJSON(w, status, res)
		return nil
	}
}

// perform runs an action now, or files it for approval, depending on the user's level.
func (s *Server) perform(u *User, name string, payload json.RawMessage) (int, any, error) {
	def := actions[name]
	level := u.Level(def.perm)
	if level == None {
		return 0, nil, forbidden("You don't have permission to do this. Ask the Owner for access.")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	result, summary, err := def.run(&actionCtx{tx: tx, actor: u}, payload)
	if err != nil {
		return 0, nil, err
	}
	if level == Allow {
		if err := audit(tx, u.ID, name, "", 0, summary); err != nil {
			return 0, nil, err
		}
		if err := tx.Commit(); err != nil {
			return 0, nil, err
		}
		return 200, map[string]any{"ok": true, "result": result, "summary": summary}, nil
	}
	// Needs approval: we ran it only to check it would work. Undo, and file a request instead.
	tx.Rollback()
	res, err := s.DB.Exec(`INSERT INTO requests(user_id,action,summary,payload,created_at) VALUES(?,?,?,?,?)`,
		u.ID, name, summary, string(payload), now())
	if err != nil {
		return 0, nil, err
	}
	rid, _ := res.LastInsertId()
	audit(s.DB, u.ID, "request.create", "request", rid, summary)
	return 202, map[string]any{"ok": true, "pending": true, "request_id": rid, "summary": summary}, nil
}

// ---- Requests / approvals ----

type requestRow struct {
	ID         int64   `json:"id"`
	UserID     int64   `json:"user_id"`
	UserName   string  `json:"user_name"`
	Action     string  `json:"action"`
	Summary    string  `json:"summary"`
	Status     string  `json:"status"`
	ReviewNote string  `json:"review_note"`
	Reviewer   *string `json:"reviewer"`
	CreatedAt  string  `json:"created_at"`
	ReviewedAt *string `json:"reviewed_at"`
}

func (s *Server) handleListRequests(w http.ResponseWriter, r *http.Request, u *User) error {
	status := r.URL.Query().Get("status")
	q := `SELECT q.id,q.user_id,u.name,q.action,q.summary,q.status,q.review_note,v.name,q.created_at,q.reviewed_at
	      FROM requests q JOIN users u ON u.id=q.user_id LEFT JOIN users v ON v.id=q.reviewer_id WHERE 1=1`
	args := []any{}
	if status != "" {
		q += ` AND q.status=?`
		args = append(args, status)
	}
	if !u.IsOwner {
		q += ` AND q.user_id=?`
		args = append(args, u.ID)
	}
	q += ` ORDER BY q.id DESC LIMIT 200`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []requestRow{}
	for rows.Next() {
		var x requestRow
		if err := rows.Scan(&x.ID, &x.UserID, &x.UserName, &x.Action, &x.Summary, &x.Status, &x.ReviewNote, &x.Reviewer, &x.CreatedAt, &x.ReviewedAt); err != nil {
			return err
		}
		out = append(out, x)
	}
	writeJSON(w, 200, map[string]any{"requests": out})
	return nil
}

func (s *Server) loadPending(id int64) (userID int64, action string, payload string, err error) {
	var status string
	err = s.DB.QueryRow(`SELECT user_id,action,payload,status FROM requests WHERE id=?`, id).Scan(&userID, &action, &payload, &status)
	if err != nil {
		return
	}
	if status != "pending" {
		err = bad("This request has already been handled.")
	}
	return
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Note string }
	if r.ContentLength != 0 {
		readJSON(r, &in)
	}
	uid, action, payload, err := s.loadPending(id)
	if err != nil {
		return err
	}
	requester, err := loadUser(s.DB, uid)
	if err != nil {
		return err
	}
	def, ok := actions[action]
	if !ok {
		return bad("Unknown request type.")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, summary, err := def.run(&actionCtx{tx: tx, actor: requester, approverID: u.ID}, json.RawMessage(payload))
	if err != nil {
		var ae *apiError
		if ok := asAPIError(err, &ae); ok {
			return bad("This can't be approved any more: " + ae.Msg)
		}
		return err
	}
	if _, err := tx.Exec(`UPDATE requests SET status='approved', reviewer_id=?, review_note=?, reviewed_at=? WHERE id=?`, u.ID, strings.TrimSpace(in.Note), now(), id); err != nil {
		return err
	}
	audit(tx, u.ID, "request.approve", "request", id, "Approved: "+summary)
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Note string }
	if r.ContentLength != 0 {
		readJSON(r, &in)
	}
	if _, _, _, err := s.loadPending(id); err != nil {
		return err
	}
	var summary string
	s.DB.QueryRow(`SELECT summary FROM requests WHERE id=?`, id).Scan(&summary)
	s.DB.Exec(`UPDATE requests SET status='rejected', reviewer_id=?, review_note=?, reviewed_at=? WHERE id=?`, u.ID, strings.TrimSpace(in.Note), now(), id)
	audit(s.DB, u.ID, "request.reject", "request", id, "Rejected: "+summary)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleCancelRequest(w http.ResponseWriter, r *http.Request, u *User) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	uid, _, _, err := s.loadPending(id)
	if err != nil {
		return err
	}
	if uid != u.ID {
		return forbidden("You can only cancel your own requests.")
	}
	s.DB.Exec(`UPDATE requests SET status='cancelled', reviewed_at=? WHERE id=?`, now(), id)
	audit(s.DB, u.ID, "request.cancel", "request", id, "")
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func asAPIError(err error, target **apiError) bool {
	ae, ok := err.(*apiError)
	if ok {
		*target = ae
	}
	return ok
}

// ---- Item actions ----

type ItemInput struct {
	ID           int64             `json:"id"`
	SKU          string            `json:"sku"`
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	CategoryID   *int64            `json:"category_id"`
	Unit         string            `json:"unit"`
	Barcode      string            `json:"barcode"`
	Cost         float64           `json:"cost"`
	Price        float64           `json:"price"`
	ReorderLevel float64           `json:"reorder_level"`
	Custom       map[string]string `json:"custom"`
	// Optional opening stock when creating an item.
	OpeningQty      float64 `json:"opening_qty"`
	OpeningLocation int64   `json:"opening_location_id"`
}

func (in *ItemInput) clean(c *actionCtx) error {
	in.Name = strings.TrimSpace(in.Name)
	in.SKU = strings.TrimSpace(in.SKU)
	in.Barcode = strings.TrimSpace(in.Barcode)
	in.Unit = strings.TrimSpace(in.Unit)
	in.Description = strings.TrimSpace(in.Description)
	if in.Name == "" {
		return bad("Every item needs a name.")
	}
	if in.Unit == "" {
		in.Unit = "pcs"
	}
	for _, v := range []float64{in.Cost, in.Price, in.ReorderLevel} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return bad("Prices and reorder levels can't be negative.")
		}
	}
	if in.CategoryID != nil && *in.CategoryID == 0 {
		in.CategoryID = nil
	}
	if in.CategoryID != nil {
		var n int
		c.tx.QueryRow(`SELECT COUNT(*) FROM categories WHERE id=?`, *in.CategoryID).Scan(&n)
		if n == 0 {
			return bad("That category doesn't exist.")
		}
	}
	if in.Custom == nil {
		in.Custom = map[string]string{}
	}
	if in.SKU != "" {
		var other int64
		err := c.tx.QueryRow(`SELECT id FROM items WHERE sku=? AND id<>?`, in.SKU, in.ID).Scan(&other)
		if err == nil {
			return bad(fmt.Sprintf("Another item already uses the SKU %q.", in.SKU))
		}
	}
	return nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func runItemCreate(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in ItemInput
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, "", bad("The item details could not be read.")
	}
	in.ID = 0
	if err := in.clean(c); err != nil {
		return nil, "", err
	}
	custom, _ := json.Marshal(in.Custom)
	t := now()
	res, err := c.tx.Exec(`INSERT INTO items(sku,name,description,category_id,unit,barcode,cost,price,reorder_level,custom,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, nullStr(in.SKU), in.Name, in.Description, in.CategoryID, in.Unit, in.Barcode,
		in.Cost, in.Price, in.ReorderLevel, string(custom), t, t)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	summary := "Add item " + itemLabel(in.Name, in.SKU)
	if in.OpeningQty != 0 {
		if in.OpeningQty < 0 {
			return nil, "", bad("Opening stock can't be negative.")
		}
		loc, err := c.location(in.OpeningLocation)
		if err != nil {
			return nil, "", err
		}
		if err := c.changeStock(id, in.OpeningLocation, in.OpeningQty); err != nil {
			return nil, "", err
		}
		if err := c.movement(id, "receive", 0, in.OpeningLocation, in.OpeningQty, "Opening stock", ""); err != nil {
			return nil, "", err
		}
		summary += fmt.Sprintf(" with %s %s in %s", fmtQty(in.OpeningQty), in.Unit, loc)
	}
	return map[string]int64{"id": id}, summary, nil
}

func runItemUpdate(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in ItemInput
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, "", bad("The item details could not be read.")
	}
	old, err := c.item(in.ID)
	if err != nil {
		return nil, "", err
	}
	if err := in.clean(c); err != nil {
		return nil, "", err
	}
	custom, _ := json.Marshal(in.Custom)
	_, err = c.tx.Exec(`UPDATE items SET sku=?,name=?,description=?,category_id=?,unit=?,barcode=?,cost=?,price=?,reorder_level=?,custom=?,updated_at=? WHERE id=?`,
		nullStr(in.SKU), in.Name, in.Description, in.CategoryID, in.Unit, in.Barcode, in.Cost, in.Price, in.ReorderLevel, string(custom), now(), in.ID)
	if err != nil {
		return nil, "", err
	}
	changes := diffItem(old, &in)
	summary := "Edit item " + itemLabel(old.Name, old.SKU)
	if changes != "" {
		summary += ": " + changes
	}
	return map[string]int64{"id": in.ID}, summary, nil
}

func diffItem(old *itemRow, in *ItemInput) string {
	var ch []string
	add := func(label, a, b string) {
		if a != b {
			ch = append(ch, fmt.Sprintf("%s %q → %q", label, a, b))
		}
	}
	add("name", old.Name, in.Name)
	add("SKU", old.SKU, in.SKU)
	add("barcode", old.Barcode, in.Barcode)
	add("unit", old.Unit, in.Unit)
	add("cost", fmtQty(old.Cost), fmtQty(in.Cost))
	add("price", fmtQty(old.Price), fmtQty(in.Price))
	add("reorder level", fmtQty(old.ReorderLevel), fmtQty(in.ReorderLevel))
	if old.Description != in.Description {
		ch = append(ch, "description")
	}
	oc, _ := json.Marshal(old.Custom)
	nc, _ := json.Marshal(in.Custom)
	if string(oc) != string(nc) {
		ch = append(ch, "custom fields")
	}
	oldCat, newCat := int64(0), int64(0)
	if old.CategoryID != nil {
		oldCat = *old.CategoryID
	}
	if in.CategoryID != nil {
		newCat = *in.CategoryID
	}
	if oldCat != newCat {
		ch = append(ch, "category")
	}
	return strings.Join(ch, ", ")
}

func runItemDelete(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in struct{ ID int64 }
	json.Unmarshal(payload, &in)
	it, err := c.item(in.ID)
	if err != nil {
		return nil, "", err
	}
	if it.Archived {
		return nil, "", bad("This item has already been deleted.")
	}
	if _, err := c.tx.Exec(`UPDATE items SET archived=1, updated_at=? WHERE id=?`, now(), in.ID); err != nil {
		return nil, "", err
	}
	return nil, "Delete item " + itemLabel(it.Name, it.SKU), nil
}

func (s *Server) handleRestoreItem(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requireOwner(u); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var name string
	if err := s.DB.QueryRow(`SELECT name FROM items WHERE id=?`, id).Scan(&name); err != nil {
		return err
	}
	s.DB.Exec(`UPDATE items SET archived=0, updated_at=? WHERE id=?`, now(), id)
	audit(s.DB, u.ID, "item.restore", "item", id, "Restored item "+name)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// ---- Stock actions ----

type stockInput struct {
	ItemID     int64   `json:"item_id"`
	LocationID int64   `json:"location_id"`
	FromID     int64   `json:"from_location_id"`
	ToID       int64   `json:"to_location_id"`
	Qty        float64 `json:"qty"`
	Counted    float64 `json:"counted"`
	Note       string  `json:"note"`
	Reference  string  `json:"reference"`
}

func readStock(payload json.RawMessage) (stockInput, error) {
	var in stockInput
	if err := json.Unmarshal(payload, &in); err != nil {
		return in, bad("The stock details could not be read.")
	}
	in.Note = strings.TrimSpace(in.Note)
	in.Reference = strings.TrimSpace(in.Reference)
	return in, nil
}

func positive(q float64) error {
	if !(q > 0) || math.IsInf(q, 0) {
		return bad("Enter a quantity greater than zero.")
	}
	return nil
}

func runReceive(c *actionCtx, payload json.RawMessage) (any, string, error) {
	in, err := readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if err := positive(in.Qty); err != nil {
		return nil, "", err
	}
	it, err := c.activeItem(in.ItemID)
	if err != nil {
		return nil, "", err
	}
	loc, err := c.location(in.LocationID)
	if err != nil {
		return nil, "", err
	}
	if err := c.changeStock(it.ID, in.LocationID, in.Qty); err != nil {
		return nil, "", err
	}
	if err := c.movement(it.ID, "receive", 0, in.LocationID, in.Qty, in.Note, in.Reference); err != nil {
		return nil, "", err
	}
	return nil, fmt.Sprintf("Receive %s %s of %s into %s", fmtQty(in.Qty), it.Unit, itemLabel(it.Name, it.SKU), loc), nil
}

func runIssue(c *actionCtx, payload json.RawMessage) (any, string, error) {
	in, err := readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if err := positive(in.Qty); err != nil {
		return nil, "", err
	}
	it, err := c.activeItem(in.ItemID)
	if err != nil {
		return nil, "", err
	}
	loc, err := c.location(in.LocationID)
	if err != nil {
		return nil, "", err
	}
	if err := c.changeStock(it.ID, in.LocationID, -in.Qty); err != nil {
		return nil, "", err
	}
	if err := c.movement(it.ID, "issue", in.LocationID, 0, in.Qty, in.Note, in.Reference); err != nil {
		return nil, "", err
	}
	return nil, fmt.Sprintf("Take out %s %s of %s from %s", fmtQty(in.Qty), it.Unit, itemLabel(it.Name, it.SKU), loc), nil
}

func runTransfer(c *actionCtx, payload json.RawMessage) (any, string, error) {
	in, err := readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if err := positive(in.Qty); err != nil {
		return nil, "", err
	}
	if in.FromID == in.ToID {
		return nil, "", bad("Pick two different locations.")
	}
	it, err := c.activeItem(in.ItemID)
	if err != nil {
		return nil, "", err
	}
	from, err := c.location(in.FromID)
	if err != nil {
		return nil, "", err
	}
	to, err := c.location(in.ToID)
	if err != nil {
		return nil, "", err
	}
	if err := c.changeStock(it.ID, in.FromID, -in.Qty); err != nil {
		return nil, "", err
	}
	if err := c.changeStock(it.ID, in.ToID, in.Qty); err != nil {
		return nil, "", err
	}
	if err := c.movement(it.ID, "transfer", in.FromID, in.ToID, in.Qty, in.Note, in.Reference); err != nil {
		return nil, "", err
	}
	return nil, fmt.Sprintf("Move %s %s of %s from %s to %s", fmtQty(in.Qty), it.Unit, itemLabel(it.Name, it.SKU), from, to), nil
}

func runAdjust(c *actionCtx, payload json.RawMessage) (any, string, error) {
	in, err := readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if in.Counted < 0 || math.IsNaN(in.Counted) || math.IsInf(in.Counted, 0) {
		return nil, "", bad("The counted quantity can't be negative.")
	}
	it, err := c.activeItem(in.ItemID)
	if err != nil {
		return nil, "", err
	}
	loc, err := c.location(in.LocationID)
	if err != nil {
		return nil, "", err
	}
	cur := c.qtyAt(it.ID, in.LocationID)
	delta := in.Counted - cur
	if delta == 0 {
		return nil, "", bad(fmt.Sprintf("The count matches what's recorded (%s). Nothing to change.", fmtQty(cur)))
	}
	if err := c.changeStock(it.ID, in.LocationID, delta); err != nil {
		return nil, "", err
	}
	note := in.Note
	if note == "" {
		note = "Stock count"
	}
	if err := c.movement(it.ID, "adjust", 0, in.LocationID, delta, note, in.Reference); err != nil {
		return nil, "", err
	}
	return nil, fmt.Sprintf("Correct %s in %s from %s to %s %s", itemLabel(it.Name, it.SKU), loc, fmtQty(cur), fmtQty(in.Counted), it.Unit), nil
}

// ---- helpers used by actions ----

func itemLabel(name, sku string) string {
	if sku != "" {
		return fmt.Sprintf("%s (%s)", name, sku)
	}
	return name
}

func fmtQty(q float64) string {
	if q == math.Trunc(q) {
		return fmt.Sprintf("%.0f", q)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", q), "0"), ".")
}

func (c *actionCtx) item(id int64) (*itemRow, error) {
	it, err := getItem(c.tx, id)
	if err == sql.ErrNoRows {
		return nil, notFound("That item doesn't exist.")
	}
	return it, err
}

func (c *actionCtx) activeItem(id int64) (*itemRow, error) {
	it, err := c.item(id)
	if err != nil {
		return nil, err
	}
	if it.Archived {
		return nil, bad("This item has been deleted.")
	}
	return it, nil
}

// location checks the location exists, is in use, and the actor may work there. Returns its name.
func (c *actionCtx) location(id int64) (string, error) {
	var name string
	var archived bool
	if err := c.tx.QueryRow(`SELECT name, archived FROM locations WHERE id=?`, id).Scan(&name, &archived); err != nil {
		return "", bad("Pick a location.")
	}
	if archived {
		return "", bad(name + " is no longer in use.")
	}
	if !c.actor.CanLocation(id) {
		return "", forbidden("You don't have access to " + name + ".")
	}
	return name, nil
}

func (c *actionCtx) qtyAt(itemID, locID int64) float64 {
	var q float64
	c.tx.QueryRow(`SELECT qty FROM stock WHERE item_id=? AND location_id=?`, itemID, locID).Scan(&q)
	return q
}

func (c *actionCtx) changeStock(itemID, locID int64, delta float64) error {
	cur := c.qtyAt(itemID, locID)
	next := cur + delta
	if next < -1e-9 && getSetting(c.tx, "allow_negative", "0") != "1" {
		return bad(fmt.Sprintf("Not enough stock: only %s there.", fmtQty(cur)))
	}
	_, err := c.tx.Exec(`INSERT INTO stock(item_id,location_id,qty) VALUES(?,?,?)
		ON CONFLICT(item_id,location_id) DO UPDATE SET qty=excluded.qty`, itemID, locID, next)
	return err
}

func (c *actionCtx) movement(itemID int64, typ string, from, to int64, qty float64, note, ref string) error {
	nz := func(v int64) any {
		if v == 0 {
			return nil
		}
		return v
	}
	_, err := c.tx.Exec(`INSERT INTO movements(item_id,type,from_location,to_location,qty,note,reference,user_id,approved_by,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, itemID, typ, nz(from), nz(to), qty, note, ref, c.actor.ID, nz(c.approverID), now())
	return err
}
