package app

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
)

// An action is a change to the inventory. Depending on the person's permission level it either runs
// straight away or becomes a request that waits for a manager's approval.
type actionCtx struct {
	tx         *Tx
	actor      *Access // who asked for the change
	approverID int64   // who approved it, if it went through approval
}

func (c *actionCtx) pid() int64 { return c.actor.ProjectID }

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
		"asset.assign":   {"assets.assign", runAssetAssign},
		"stock.receive":  {"stock.receive", runReceive},
		"stock.issue":    {"stock.issue", runIssue},
		"stock.transfer": {"stock.transfer", runTransfer},
		"stock.adjust":   {"stock.adjust", runAdjust},
		"data.import":    {"data.import", runImport},
		"invoice.issue":  {"", runInvoiceIssue}, // permission depends on the invoice kind
		"invoice.void":   {"", runInvoiceVoid},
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

func (s *Server) actionRoute(name string, prep func(*http.Request, map[string]any) error) projHandler {
	return func(w http.ResponseWriter, r *http.Request, a *Access) error {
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
		status, res, err := s.perform(a, name, raw)
		if err != nil {
			return err
		}
		writeJSON(w, status, res)
		return nil
	}
}

// actionPerm finds the permission an action needs. Invoices depend on whether it's a sale or a purchase.
func actionPerm(q queryer, a *Access, name string, payload json.RawMessage) string {
	def := actions[name]
	if def.perm != "" {
		return def.perm
	}
	var in struct{ ID int64 }
	json.Unmarshal(payload, &in)
	var kind string
	q.QueryRow(`SELECT kind FROM invoices WHERE id=? AND project_id=?`, in.ID, a.ProjectID).Scan(&kind)
	if kind == "purchase" {
		return "purchases.create"
	}
	return "sales.create"
}

// perform runs an action now, or files it for approval, depending on the person's level.
func (s *Server) perform(a *Access, name string, payload json.RawMessage) (int, any, error) {
	def := actions[name]
	level := a.Level(actionPerm(s.DB, a, name, payload))
	if level == None {
		return 0, nil, forbidden("You don't have permission to do this. Ask your manager for access.")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	result, summary, err := def.run(&actionCtx{tx: tx, actor: a}, payload)
	if err != nil {
		return 0, nil, err
	}
	if level == Allow {
		if err := audit(tx, a.ProjectID, a.ID, name, "", 0, summary); err != nil {
			return 0, nil, err
		}
		if err := tx.Commit(); err != nil {
			return 0, nil, err
		}
		return 200, map[string]any{"ok": true, "result": result, "summary": summary}, nil
	}
	// Needs approval: it was run only to check it would work. Undo, and file a request instead.
	tx.Rollback()
	res, err := s.DB.Exec(`INSERT INTO requests(project_id,user_id,action,summary,payload,created_at) VALUES(?,?,?,?,?,?)`,
		a.ProjectID, a.ID, name, summary, string(payload), now())
	if err != nil {
		return 0, nil, err
	}
	rid, _ := res.LastInsertId()
	audit(s.DB, a.ProjectID, a.ID, "request.create", "request", rid, "Asked for approval: "+summary)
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

func (s *Server) handleListRequests(w http.ResponseWriter, r *http.Request, a *Access) error {
	status := r.URL.Query().Get("status")
	q := `SELECT q.id,q.user_id,u.name,q.action,q.summary,q.status,q.review_note,v.name,q.created_at,q.reviewed_at
	      FROM requests q JOIN users u ON u.id=q.user_id LEFT JOIN users v ON v.id=q.reviewer_id WHERE q.project_id=?`
	args := []any{a.ProjectID}
	if status != "" {
		q += ` AND q.status=?`
		args = append(args, status)
	}
	if !a.Full() {
		q += ` AND q.user_id=?`
		args = append(args, a.ID)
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

func (s *Server) loadPending(a *Access, id int64) (userID int64, action, payload, summary string, err error) {
	var status string
	err = s.DB.QueryRow(`SELECT user_id,action,payload,summary,status FROM requests WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&userID, &action, &payload, &summary, &status)
	if err != nil {
		return
	}
	if status != "pending" {
		err = bad("This request has already been handled.")
	}
	return
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requireFull(a); err != nil {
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
	uid, action, payload, _, err := s.loadPending(a, id)
	if err != nil {
		return err
	}
	requester, err := loadUser(s.DB, uid)
	if err != nil {
		return err
	}
	// Run it as the person who asked, so their location and category limits still apply.
	ra, err := loadAccess(s.DB, requester, a.ProjectID)
	if err != nil {
		return bad("The person who asked is no longer in this project. Reject the request instead.")
	}
	def, ok := actions[action]
	if !ok {
		return bad("Unknown request type.")
	}
	if strings.HasPrefix(action, "invoice.") && a.Off("invoices") {
		return featureOffError("invoices")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, summary, err := def.run(&actionCtx{tx: tx, actor: ra, approverID: a.ID}, json.RawMessage(payload))
	if err != nil {
		if ae, ok := err.(*apiError); ok {
			return bad("This can't be approved any more: " + ae.Msg)
		}
		return err
	}
	if _, err := tx.Exec(`UPDATE requests SET status='approved', reviewer_id=?, review_note=?, reviewed_at=? WHERE id=?`, a.ID, strings.TrimSpace(in.Note), now(), id); err != nil {
		return err
	}
	audit(tx, a.ProjectID, a.ID, "request.approve", "request", id, "Approved "+requester.Name+"'s request: "+summary)
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requireFull(a); err != nil {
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
	_, _, _, summary, err := s.loadPending(a, id)
	if err != nil {
		return err
	}
	s.DB.Exec(`UPDATE requests SET status='rejected', reviewer_id=?, review_note=?, reviewed_at=? WHERE id=?`, a.ID, strings.TrimSpace(in.Note), now(), id)
	audit(s.DB, a.ProjectID, a.ID, "request.reject", "request", id, "Rejected: "+summary)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleCancelRequest(w http.ResponseWriter, r *http.Request, a *Access) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	uid, _, _, summary, err := s.loadPending(a, id)
	if err != nil {
		return err
	}
	if uid != a.ID {
		return forbidden("You can only cancel your own requests.")
	}
	s.DB.Exec(`UPDATE requests SET status='cancelled', reviewed_at=? WHERE id=?`, now(), id)
	audit(s.DB, a.ProjectID, a.ID, "request.cancel", "request", id, "Cancelled their request: "+summary)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// ---- Item actions ----

var assetStatuses = map[string]string{"in_stock": "In stock", "deployed": "Deployed", "repair": "Under repair", "reserved": "Reserved", "disposed": "Disposed"}
var assetConditions = map[string]string{"working": "Working", "partial": "Partially working", "not_working": "Not working", "not_tested": "Not tested"}

type ItemInput struct {
	ID             int64             `json:"id"`
	SKU            string            `json:"sku"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	CategoryID     *int64            `json:"category_id"`
	Unit           string            `json:"unit"`
	Barcode        string            `json:"barcode"`
	Cost           float64           `json:"cost"`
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
	NewEmployee    *EmployeeInput    `json:"new_employee"` // added to the employees list when saved
	PurchaseDate   string            `json:"purchase_date"`
	WarrantyExpiry string            `json:"warranty_expiry"`
	// Opening stock when creating. For assets, where the asset is.
	OpeningQty      float64 `json:"opening_qty"`
	OpeningLocation int64   `json:"opening_location_id"`
}

func (in *ItemInput) clean(c *actionCtx) (isAsset bool, err error) {
	t := strings.TrimSpace
	in.Name, in.SKU, in.Barcode, in.Unit, in.Description = t(in.Name), t(in.SKU), t(in.Barcode), t(in.Unit), t(in.Description)
	in.Serial, in.Brand, in.Model, in.Fault, in.AssignedTo = t(in.Serial), t(in.Brand), t(in.Model), t(in.Fault), t(in.AssignedTo)
	in.FaultDate, in.PurchaseDate, in.WarrantyExpiry = t(in.FaultDate), t(in.PurchaseDate), t(in.WarrantyExpiry)
	if in.Name == "" {
		in.Name = strings.TrimSpace(in.Brand + " " + in.Model)
	}
	if in.Name == "" {
		return false, bad("Every item needs a name (or a brand and model).")
	}
	if in.Unit == "" {
		in.Unit = "pcs"
	}
	for _, v := range []float64{in.Cost, in.Price, in.ReorderLevel} {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			return false, bad("Prices and reorder levels can't be negative.")
		}
	}
	if in.CategoryID != nil && *in.CategoryID == 0 {
		in.CategoryID = nil
	}
	if in.CategoryID != nil {
		var kind string
		if err := c.tx.QueryRow(`SELECT kind FROM categories WHERE id=? AND project_id=?`, *in.CategoryID, c.pid()).Scan(&kind); err != nil {
			return false, bad("That category doesn't exist.")
		}
		isAsset = kind == "asset"
	}
	if !c.actor.CanCategory(in.CategoryID) {
		return false, forbidden("You don't have access to that category.")
	}
	if in.Custom == nil {
		in.Custom = map[string]string{}
	}
	if isAsset {
		if in.Status == "" {
			in.Status = "in_stock"
		}
		if in.Condition == "" {
			in.Condition = "working"
		}
		if _, ok := assetStatuses[in.Status]; !ok {
			return false, bad("Unknown status.")
		}
		if _, ok := assetConditions[in.Condition]; !ok {
			return false, bad("Unknown condition.")
		}
		name, uid, eid, _, err := c.resolveHolder(holderInput{AssignedTo: &in.AssignedTo, AssignedUserID: in.AssignedUserID, EmployeeID: in.EmployeeID, NewEmployee: in.NewEmployee})
		if err != nil {
			return false, err
		}
		in.AssignedTo, in.AssignedUserID, in.EmployeeID, in.NewEmployee = name, uid, eid, nil
		// Given to someone means it's in use, not on the shelf.
		if name != "" && in.Status == "in_stock" {
			in.Status = "deployed"
		}
	} else {
		in.Status, in.Condition, in.Fault, in.FaultDate, in.AssignedTo, in.AssignedUserID, in.EmployeeID, in.NewEmployee = "", "", "", "", "", nil, nil, nil
	}
	if in.SKU != "" {
		var other int64
		if c.tx.QueryRow(`SELECT id FROM items WHERE project_id=? AND sku=? AND id<>?`, c.pid(), in.SKU, in.ID).Scan(&other) == nil {
			return false, bad(fmt.Sprintf("Another item already uses the code %q.", in.SKU))
		}
	}
	return isAsset, nil
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

const itemWriteCols = `sku,name,description,category_id,unit,barcode,cost,price,reorder_level,custom,serial,brand,model,status,condition,fault,fault_date,assigned_to,assigned_user_id,employee_id,purchase_date,warranty_expiry`

func (in *ItemInput) values() []any {
	custom, _ := json.Marshal(in.Custom)
	return []any{nullStr(in.SKU), in.Name, in.Description, in.CategoryID, in.Unit, in.Barcode, in.Cost, in.Price, in.ReorderLevel, string(custom),
		in.Serial, in.Brand, in.Model, in.Status, in.Condition, in.Fault, in.FaultDate, in.AssignedTo, in.AssignedUserID, in.EmployeeID, in.PurchaseDate, in.WarrantyExpiry}
}

func runItemCreate(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in ItemInput
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, "", bad("The item details could not be read.")
	}
	in.ID = 0
	isAsset, err := in.clean(c)
	if err != nil {
		return nil, "", err
	}
	if isAsset {
		in.Unit = "unit"
		in.ReorderLevel = 0
	}
	t := now()
	res, err := c.tx.Exec(`INSERT INTO items(project_id,`+itemWriteCols+`,created_at,updated_at) VALUES(`+strings.Repeat("?,", strings.Count(itemWriteCols, ",")+3)+`?)`,
		append(append([]any{c.pid()}, in.values()...), t, t)...)
	if err != nil {
		return nil, "", err
	}
	id, _ := res.LastInsertId()
	summary := "Add item " + itemLabel(in.Name, in.SKU)
	qty := in.OpeningQty
	if isAsset {
		qty = 1
		summary = "Add asset " + itemLabel(in.Name, in.SKU)
	}
	if qty != 0 {
		if qty < 0 {
			return nil, "", bad("Opening stock can't be negative.")
		}
		in.OpeningLocation = c.resolveLoc(in.OpeningLocation)
		loc, err := c.location(in.OpeningLocation)
		if err != nil {
			return nil, "", err
		}
		if err := c.changeStock(id, in.OpeningLocation, qty); err != nil {
			return nil, "", err
		}
		if err := c.movement(id, "receive", 0, in.OpeningLocation, qty, "Opening stock", ""); err != nil {
			return nil, "", err
		}
		if isAsset {
			summary += " at " + loc
		} else {
			summary += fmt.Sprintf(" with %s %s in %s", fmtQty(qty), in.Unit, loc)
		}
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
	// Fields this person can't see keep their current values.
	a := c.actor
	if a.Hides("cost") {
		in.Cost = old.Cost
	}
	if a.Hides("price") {
		in.Price = old.Price
	}
	if a.Hides("serial") {
		in.Serial = old.Serial
	}
	if a.Hides("barcode") {
		in.Barcode = old.Barcode
	}
	if a.Hides("assigned_to") {
		in.AssignedTo, in.AssignedUserID, in.EmployeeID, in.NewEmployee = old.AssignedTo, old.AssignedUserID, old.EmployeeID, nil
	}
	if a.Hides("purchase") {
		in.PurchaseDate, in.WarrantyExpiry = old.PurchaseDate, old.WarrantyExpiry
	}
	if in.Custom == nil {
		in.Custom = map[string]string{}
	}
	for k, v := range old.Custom {
		if a.Hides(k) {
			in.Custom[k] = v
		}
	}
	isAsset, err := in.clean(c)
	if err != nil {
		return nil, "", err
	}
	if isAsset != old.IsAsset {
		return nil, "", bad("An item can't move between a stock category and an asset category.")
	}
	if isAsset {
		in.Unit = old.Unit
	}
	_, err = c.tx.Exec(`UPDATE items SET `+strings.ReplaceAll(itemWriteCols, ",", "=?,")+`=?, updated_at=? WHERE id=?`,
		append(in.values(), now(), in.ID)...)
	if err != nil {
		return nil, "", err
	}
	changes := diffItem(old, &in)
	summary := "Edit " + itemLabel(old.Name, old.SKU)
	if changes != "" {
		summary += ": " + changes
	}
	return map[string]int64{"id": in.ID}, summary, nil
}

func diffItem(old *itemRow, in *ItemInput) string {
	var ch []string
	add := func(label, a, b string) {
		if a != b {
			if len(a)+len(b) > 60 {
				ch = append(ch, label)
			} else {
				ch = append(ch, fmt.Sprintf("%s %q → %q", label, a, b))
			}
		}
	}
	add("name", old.Name, in.Name)
	add("code", old.SKU, in.SKU)
	add("barcode", old.Barcode, in.Barcode)
	add("unit", old.Unit, in.Unit)
	add("cost", fmtQty(old.Cost), fmtQty(in.Cost))
	add("price", fmtQty(old.Price), fmtQty(in.Price))
	add("reorder level", fmtQty(old.ReorderLevel), fmtQty(in.ReorderLevel))
	add("serial", old.Serial, in.Serial)
	add("brand", old.Brand, in.Brand)
	add("model", old.Model, in.Model)
	add("status", assetStatuses[old.Status], assetStatuses[in.Status])
	add("condition", assetConditions[old.Condition], assetConditions[in.Condition])
	add("fault", old.Fault, in.Fault)
	add("assigned to", old.AssignedTo, in.AssignedTo)
	add("purchase date", old.PurchaseDate, in.PurchaseDate)
	add("warranty", old.WarrantyExpiry, in.WarrantyExpiry)
	if old.Description != in.Description {
		ch = append(ch, "description")
	}
	for k, v := range in.Custom {
		if old.Custom[k] != v {
			add(strings.ReplaceAll(k, "_", " "), old.Custom[k], v)
		}
	}
	for k, v := range old.Custom {
		if _, ok := in.Custom[k]; !ok && v != "" {
			add(strings.ReplaceAll(k, "_", " "), v, "")
		}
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
	return nil, "Delete " + itemLabel(it.Name, it.SKU), nil
}

func (s *Server) handleRestoreItem(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requireFull(a); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var name string
	if err := s.DB.QueryRow(`SELECT name FROM items WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&name); err != nil {
		return err
	}
	s.DB.Exec(`UPDATE items SET archived=0, updated_at=? WHERE id=?`, now(), id)
	audit(s.DB, a.ProjectID, a.ID, "item.restore", "item", id, "Restored "+name)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// runAssetAssign changes who has an asset, its status and condition, and optionally where it is.
func runAssetAssign(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in struct {
		holderInput
		ID         int64   `json:"id"`
		Status     *string `json:"status"`
		Condition  *string `json:"condition"`
		Fault      *string `json:"fault"`
		LocationID int64   `json:"location_id"`
		Note       string  `json:"note"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, "", bad("The details could not be read.")
	}
	it, err := c.activeItem(in.ID)
	if err != nil {
		return nil, "", err
	}
	if !it.IsAsset {
		return nil, "", bad("Only assets can be assigned.")
	}
	origStatus := it.Status
	var ch []string
	if in.Status != nil && *in.Status != it.Status {
		if _, ok := assetStatuses[*in.Status]; !ok {
			return nil, "", bad("Unknown status.")
		}
		ch = append(ch, fmt.Sprintf("status %s → %s", assetStatuses[it.Status], assetStatuses[*in.Status]))
		it.Status = *in.Status
	}
	if in.Condition != nil && *in.Condition != it.Condition {
		if _, ok := assetConditions[*in.Condition]; !ok {
			return nil, "", bad("Unknown condition.")
		}
		ch = append(ch, fmt.Sprintf("condition %s → %s", assetConditions[it.Condition], assetConditions[*in.Condition]))
		if *in.Condition != "working" && it.FaultDate == "" {
			it.FaultDate = now()[:10]
		}
		if *in.Condition == "working" {
			it.Fault, it.FaultDate = "", ""
		}
		it.Condition = *in.Condition
	}
	if in.Fault != nil && strings.TrimSpace(*in.Fault) != it.Fault {
		it.Fault = strings.TrimSpace(*in.Fault)
		if it.Fault != "" {
			ch = append(ch, "fault: "+it.Fault)
			if it.FaultDate == "" {
				it.FaultDate = now()[:10]
			}
		}
	}
	if in.given() {
		name, uid, eid, added, err := c.resolveHolder(in.holderInput)
		if err != nil {
			return nil, "", err
		}
		if added != "" {
			ch = append(ch, added)
		}
		if name != it.AssignedTo || !sameID(uid, it.AssignedUserID) || !sameID(eid, it.EmployeeID) {
			if name == "" {
				ch = append(ch, "returned from "+orDash(it.AssignedTo))
			} else {
				ch = append(ch, "assigned to "+name)
			}
			// Given out it's in use; handed back it's on the shelf again, unless a status was chosen.
			chose := in.Status != nil && *in.Status != origStatus
			if !chose && name != "" && it.Status == "in_stock" {
				ch = append(ch, "status "+assetStatuses["in_stock"]+" → "+assetStatuses["deployed"])
				it.Status = "deployed"
			}
			if !chose && name == "" && it.Status == "deployed" {
				ch = append(ch, "status "+assetStatuses["deployed"]+" → "+assetStatuses["in_stock"])
				it.Status = "in_stock"
			}
			it.AssignedTo, it.AssignedUserID, it.EmployeeID = name, uid, eid
		}
	}
	if in.LocationID != 0 {
		from := c.assetLocation(it.ID)
		if from != in.LocationID {
			to, err := c.location(in.LocationID)
			if err != nil {
				return nil, "", err
			}
			if from != 0 {
				if _, err := c.location(from); err != nil {
					return nil, "", err
				}
				if err := c.changeStock(it.ID, from, -1); err != nil {
					return nil, "", err
				}
			}
			if err := c.changeStock(it.ID, in.LocationID, 1); err != nil {
				return nil, "", err
			}
			typ := "transfer"
			if from == 0 {
				typ = "receive"
			}
			if err := c.movement(it.ID, typ, from, in.LocationID, 1, in.Note, ""); err != nil {
				return nil, "", err
			}
			ch = append(ch, "moved to "+to)
		}
	}
	if len(ch) == 0 {
		return nil, "", bad("Nothing changed.")
	}
	if _, err := c.tx.Exec(`UPDATE items SET status=?, condition=?, fault=?, fault_date=?, assigned_to=?, assigned_user_id=?, employee_id=?, updated_at=? WHERE id=?`,
		it.Status, it.Condition, it.Fault, it.FaultDate, it.AssignedTo, it.AssignedUserID, it.EmployeeID, now(), it.ID); err != nil {
		return nil, "", err
	}
	summary := itemLabel(it.Name, it.SKU) + ": " + strings.Join(ch, ", ")
	if err := c.movement(it.ID, "status", 0, 0, 0, strings.TrimSpace(strings.Join(ch, ", ")+". "+in.Note), ""); err != nil {
		return nil, "", err
	}
	return nil, summary, nil
}

func sameID(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}
	return s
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

func (c *actionCtx) readStock(payload json.RawMessage) (stockInput, error) {
	var in stockInput
	if err := json.Unmarshal(payload, &in); err != nil {
		return in, bad("The stock details could not be read.")
	}
	in.LocationID = c.resolveLoc(in.LocationID)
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

// stockItem loads an item for a quantity change. Assets are moved with "assign" instead, except transfers.
func (c *actionCtx) stockItem(id int64, allowAsset bool) (*itemRow, error) {
	it, err := c.activeItem(id)
	if err != nil {
		return nil, err
	}
	if it.IsAsset && !allowAsset {
		return nil, bad(it.Name + " is an asset. Change its status or move it instead.")
	}
	return it, nil
}

func runReceive(c *actionCtx, payload json.RawMessage) (any, string, error) {
	in, err := c.readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if err := positive(in.Qty); err != nil {
		return nil, "", err
	}
	it, err := c.stockItem(in.ItemID, false)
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
	in, err := c.readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if err := positive(in.Qty); err != nil {
		return nil, "", err
	}
	it, err := c.stockItem(in.ItemID, false)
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
	verb := "Take out"
	if it.Kind == "consumable" {
		verb = "Use" // accessories are used up
	}
	return nil, fmt.Sprintf("%s %s %s of %s from %s", verb, fmtQty(in.Qty), it.Unit, itemLabel(it.Name, it.SKU), loc), nil
}

func runTransfer(c *actionCtx, payload json.RawMessage) (any, string, error) {
	in, err := c.readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if c.actor.Off("locations") {
		return nil, "", featureOffError("locations")
	}
	it, err := c.stockItem(in.ItemID, true)
	if err != nil {
		return nil, "", err
	}
	if it.IsAsset {
		in.Qty = 1
		if from := c.assetLocation(it.ID); from != 0 {
			in.FromID = from
		}
	}
	if err := positive(in.Qty); err != nil {
		return nil, "", err
	}
	if in.FromID == in.ToID {
		return nil, "", bad("Pick two different locations.")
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
	in, err := c.readStock(payload)
	if err != nil {
		return nil, "", err
	}
	if in.Counted < 0 || math.IsNaN(in.Counted) || math.IsInf(in.Counted, 0) {
		return nil, "", bad("The counted quantity can't be negative.")
	}
	it, err := c.stockItem(in.ItemID, false)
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

// item loads an item in this project that the actor is allowed to see.
func (c *actionCtx) item(id int64) (*itemRow, error) {
	it, err := getItem(c.tx, c.pid(), id)
	if err == sql.ErrNoRows {
		return nil, notFound("That item doesn't exist.")
	}
	if err != nil {
		return nil, err
	}
	if !canSeeItem(c.actor, it) {
		return nil, forbidden("You don't have access to this item.")
	}
	return it, nil
}

func canSeeItem(a *Access, it *itemRow) bool {
	if !a.CanCategory(it.CategoryID) {
		return false
	}
	if a.ownOnly() && (it.AssignedUserID == nil || *it.AssignedUserID != a.ID) {
		return false
	}
	return true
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

// location checks the location is in this project, in use, and the actor may work there. Returns its full name.
func (c *actionCtx) location(id int64) (string, error) {
	var name string
	var archived bool
	if err := c.tx.QueryRow(`SELECT name, archived FROM locations WHERE id=? AND project_id=?`, id, c.pid()).Scan(&name, &archived); err != nil {
		return "", bad("Pick a location.")
	}
	full := locationPath(c.tx, id)
	if archived {
		return "", bad(full + " is no longer in use.")
	}
	if !c.actor.CanLocation(id) {
		return "", forbidden("You don't have access to " + full + ".")
	}
	return full, nil
}

// assetLocation returns where an asset is (0 if nowhere).
func (c *actionCtx) assetLocation(itemID int64) int64 {
	var id int64
	c.tx.QueryRow(`SELECT location_id FROM stock WHERE item_id=? AND qty>0 ORDER BY qty DESC LIMIT 1`, itemID).Scan(&id)
	return id
}

func (c *actionCtx) qtyAt(itemID, locID int64) float64 {
	var q float64
	c.tx.QueryRow(`SELECT qty FROM stock WHERE item_id=? AND location_id=?`, itemID, locID).Scan(&q)
	return q
}

func (c *actionCtx) changeStock(itemID, locID int64, delta float64) error {
	cur := c.qtyAt(itemID, locID)
	next := cur + delta
	var allowNeg bool
	c.tx.QueryRow(`SELECT allow_negative FROM projects WHERE id=?`, c.pid()).Scan(&allowNeg)
	if next < -1e-9 && !allowNeg {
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
	_, err := c.tx.Exec(`INSERT INTO movements(project_id,item_id,type,from_location,to_location,qty,note,reference,user_id,approved_by,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?)`, c.pid(), itemID, typ, nz(from), nz(to), qty, strings.TrimSpace(note), ref, c.actor.ID, nz(c.approverID), now())
	return err
}
