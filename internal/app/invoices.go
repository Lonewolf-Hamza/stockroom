package app

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Sales invoices (stock goes out) and supplier bills (stock comes in).

func invoicePerm(kind string) string {
	if kind == "purchase" {
		return "purchases.create"
	}
	return "sales.create"
}

func kindLabel(kind string) string {
	if kind == "purchase" {
		return "bill"
	}
	return "invoice"
}

// ---- Contacts: customers and suppliers ----

type Contact struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Email   string `json:"email"`
	Address string `json:"address"`
	TaxID   string `json:"tax_id"`
	Notes   string `json:"notes"`
}

func (s *Server) handleListContacts(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Can("sales.view") && a.Level("sales.create") == None && a.Level("purchases.create") == None {
		return forbidden("You don't have access to customers and suppliers.")
	}
	q := `SELECT id, kind, name, phone, email, address, tax_id, notes FROM contacts WHERE project_id=? AND archived=0`
	args := []any{a.ProjectID}
	if k := r.URL.Query().Get("kind"); k == "customer" || k == "supplier" {
		q += ` AND (kind=? OR kind='both')`
		args = append(args, k)
	}
	rows, err := s.DB.Query(q+` ORDER BY name COLLATE NOCASE`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Contact{}
	for rows.Next() {
		var c Contact
		rows.Scan(&c.ID, &c.Kind, &c.Name, &c.Phone, &c.Email, &c.Address, &c.TaxID, &c.Notes)
		out = append(out, c)
	}
	writeJSON(w, 200, map[string]any{"contacts": out})
	return nil
}

func (s *Server) handleSaveContact(w http.ResponseWriter, r *http.Request, a *Access) error {
	if a.Level("sales.create") == None && a.Level("purchases.create") == None {
		return forbidden("You don't have permission to add customers or suppliers.")
	}
	var in Contact
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return bad("Enter a name.")
	}
	switch in.Kind {
	case "supplier", "both":
	default:
		in.Kind = "customer"
	}
	t := strings.TrimSpace
	var id int64
	if r.Method == http.MethodPost {
		res, err := s.DB.Exec(`INSERT INTO contacts(project_id,kind,name,phone,email,address,tax_id,notes) VALUES(?,?,?,?,?,?,?,?)`,
			a.ProjectID, in.Kind, in.Name, t(in.Phone), t(in.Email), t(in.Address), t(in.TaxID), t(in.Notes))
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		audit(s.DB, a.ProjectID, a.ID, "contact.create", "contact", id, "Added "+in.Kind+" "+in.Name)
	} else {
		var err error
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
		res, err := s.DB.Exec(`UPDATE contacts SET kind=?, name=?, phone=?, email=?, address=?, tax_id=?, notes=? WHERE id=? AND project_id=?`,
			in.Kind, in.Name, t(in.Phone), t(in.Email), t(in.Address), t(in.TaxID), t(in.Notes), id, a.ProjectID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("That contact doesn't exist.")
		}
		audit(s.DB, a.ProjectID, a.ID, "contact.update", "contact", id, "Updated "+in.Name)
	}
	writeJSON(w, 200, map[string]int64{"id": id})
	return nil
}

// ---- Invoices ----

type InvoiceLine struct {
	ID          int64   `json:"id"`
	ItemID      *int64  `json:"item_id"`
	ItemName    string  `json:"item_name,omitempty"`
	ItemSKU     string  `json:"item_sku,omitempty"`
	Unit        string  `json:"unit,omitempty"`
	Description string  `json:"description"`
	Qty         float64 `json:"qty"`
	UnitPrice   float64 `json:"unit_price"`
	Amount      float64 `json:"amount"`
}

type Invoice struct {
	ID         int64         `json:"id"`
	Kind       string        `json:"kind"`
	Number     string        `json:"number"`
	ContactID  *int64        `json:"contact_id"`
	Contact    *Contact      `json:"contact"`
	Date       string        `json:"date"`
	DueDate    string        `json:"due_date"`
	Status     string        `json:"status"`
	LocationID *int64        `json:"location_id"`
	Location   string        `json:"location"`
	Reference  string        `json:"reference"`
	Notes      string        `json:"notes"`
	Discount   float64       `json:"discount"`
	TaxRate    float64       `json:"tax_rate"`
	CreatedBy  *string       `json:"created_by"`
	CreatedAt  string        `json:"created_at"`
	IssuedAt   *string       `json:"issued_at"`
	PaidAt     *string       `json:"paid_at"`
	Lines      []InvoiceLine `json:"lines"`
	Subtotal   float64       `json:"subtotal"`
	Tax        float64       `json:"tax"`
	Total      float64       `json:"total"`
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func (inv *Invoice) totals() {
	inv.Subtotal = 0
	for i := range inv.Lines {
		inv.Lines[i].Amount = round2(inv.Lines[i].Qty * inv.Lines[i].UnitPrice)
		inv.Subtotal += inv.Lines[i].Amount
	}
	inv.Subtotal = round2(inv.Subtotal)
	taxable := math.Max(0, inv.Subtotal-inv.Discount)
	inv.Tax = round2(taxable * inv.TaxRate / 100)
	inv.Total = round2(taxable + inv.Tax)
}

func loadInvoice(q queryer, pid, id int64) (*Invoice, error) {
	inv := &Invoice{}
	err := q.QueryRow(`SELECT v.id, v.kind, v.number, v.contact_id, v.date, v.due_date, v.status, v.location_id, v.reference, v.notes, v.discount, v.tax_rate,
		u.name, v.created_at, v.issued_at, v.paid_at FROM invoices v LEFT JOIN users u ON u.id=v.created_by WHERE v.id=? AND v.project_id=?`, id, pid).
		Scan(&inv.ID, &inv.Kind, &inv.Number, &inv.ContactID, &inv.Date, &inv.DueDate, &inv.Status, &inv.LocationID, &inv.Reference, &inv.Notes,
			&inv.Discount, &inv.TaxRate, &inv.CreatedBy, &inv.CreatedAt, &inv.IssuedAt, &inv.PaidAt)
	if err != nil {
		return nil, notFound("That invoice doesn't exist.")
	}
	if inv.ContactID != nil {
		c := &Contact{}
		if q.QueryRow(`SELECT id, kind, name, phone, email, address, tax_id, notes FROM contacts WHERE id=?`, *inv.ContactID).
			Scan(&c.ID, &c.Kind, &c.Name, &c.Phone, &c.Email, &c.Address, &c.TaxID, &c.Notes) == nil {
			inv.Contact = c
		}
	}
	if inv.LocationID != nil {
		inv.Location = locationPath(q, *inv.LocationID)
	}
	rows, err := q.Query(`SELECT l.id, l.item_id, COALESCE(i.name,''), COALESCE(i.sku,''), COALESCE(i.unit,''), l.description, l.qty, l.unit_price
		FROM invoice_lines l LEFT JOIN items i ON i.id=l.item_id WHERE l.invoice_id=? ORDER BY l.position, l.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	inv.Lines = []InvoiceLine{}
	for rows.Next() {
		var l InvoiceLine
		rows.Scan(&l.ID, &l.ItemID, &l.ItemName, &l.ItemSKU, &l.Unit, &l.Description, &l.Qty, &l.UnitPrice)
		inv.Lines = append(inv.Lines, l)
	}
	inv.totals()
	return inv, nil
}

func (s *Server) handleListInvoices(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "sales.view"); err != nil {
		return err
	}
	qv := r.URL.Query()
	kind := qv.Get("kind")
	if kind != "purchase" {
		kind = "sale"
	}
	q := `SELECT v.id FROM invoices v LEFT JOIN contacts c ON c.id=v.contact_id WHERE v.project_id=? AND v.kind=?`
	args := []any{a.ProjectID, kind}
	if st := qv.Get("status"); st != "" {
		q += ` AND v.status=?`
		args = append(args, st)
	}
	if s := strings.TrimSpace(qv.Get("q")); s != "" {
		q += ` AND (v.number LIKE ? OR c.name LIKE ? OR v.reference LIKE ?)`
		like := "%" + s + "%"
		args = append(args, like, like, like)
	}
	rows, err := s.DB.Query(q+` ORDER BY v.date DESC, v.id DESC LIMIT 300`, args...)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	out := []*Invoice{}
	var unpaid float64
	for _, id := range ids {
		inv, err := loadInvoice(s.DB, a.ProjectID, id)
		if err != nil {
			return err
		}
		if inv.Status == "issued" {
			unpaid += inv.Total
		}
		inv.Lines = nil
		out = append(out, inv)
	}
	writeJSON(w, 200, map[string]any{"invoices": out, "unpaid": round2(unpaid)})
	return nil
}

func (s *Server) handleGetInvoice(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "sales.view"); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	inv, err := loadInvoice(s.DB, a.ProjectID, id)
	if err != nil {
		return err
	}
	p, _ := loadProject(s.DB, a.ProjectID)
	writeJSON(w, 200, map[string]any{"invoice": inv, "project": p})
	return nil
}

type invoiceInput struct {
	Kind       string        `json:"kind"`
	ContactID  *int64        `json:"contact_id"`
	Date       string        `json:"date"`
	DueDate    string        `json:"due_date"`
	LocationID *int64        `json:"location_id"`
	Reference  string        `json:"reference"`
	Notes      string        `json:"notes"`
	Discount   float64       `json:"discount"`
	TaxRate    *float64      `json:"tax_rate"`
	Lines      []InvoiceLine `json:"lines"`
}

func validDate(s string) bool {
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// handleSaveInvoice creates or edits a draft. Drafts don't touch stock; issuing does.
func (s *Server) handleSaveInvoice(w http.ResponseWriter, r *http.Request, a *Access) error {
	var in invoiceInput
	if err := readJSON(r, &in); err != nil {
		return err
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if r.Method == http.MethodPut {
		if id, err = pathID(r, "id"); err != nil {
			return err
		}
		old, err := loadInvoice(tx, a.ProjectID, id)
		if err != nil {
			return err
		}
		if old.Status != "draft" {
			return bad("Only drafts can be edited. Void it and make a new one instead.")
		}
		in.Kind = old.Kind
	}
	if in.Kind != "purchase" {
		in.Kind = "sale"
	}
	if a.Level(invoicePerm(in.Kind)) == None {
		return forbidden("You don't have permission to do this. Ask your manager for access.")
	}
	if in.Date == "" {
		in.Date = time.Now().Format("2006-01-02")
	}
	if !validDate(in.Date) || (in.DueDate != "" && !validDate(in.DueDate)) {
		return bad("Dates need to look like 2026-12-31.")
	}
	if in.ContactID != nil && *in.ContactID == 0 {
		in.ContactID = nil
	}
	if in.ContactID != nil {
		var n int
		tx.QueryRow(`SELECT COUNT(*) FROM contacts WHERE id=? AND project_id=?`, *in.ContactID, a.ProjectID).Scan(&n)
		if n == 0 {
			return bad("That customer or supplier doesn't exist.")
		}
	}
	if in.LocationID != nil && *in.LocationID == 0 {
		in.LocationID = nil
	}
	if in.LocationID != nil {
		c := &actionCtx{tx: tx, actor: a}
		if _, err := c.location(*in.LocationID); err != nil {
			return err
		}
	}
	tax := 0.0
	if in.TaxRate != nil {
		tax = *in.TaxRate
	} else {
		tx.QueryRow(`SELECT tax_rate FROM projects WHERE id=?`, a.ProjectID).Scan(&tax)
	}
	if tax < 0 || tax > 100 || in.Discount < 0 {
		return bad("Tax must be 0–100% and the discount can't be negative.")
	}
	c := &actionCtx{tx: tx, actor: a}
	var lines []InvoiceLine
	for i, l := range in.Lines {
		l.Description = strings.TrimSpace(l.Description)
		if l.ItemID != nil && *l.ItemID == 0 {
			l.ItemID = nil
		}
		if l.ItemID != nil {
			it, err := c.activeItem(*l.ItemID)
			if err != nil {
				return bad(fmt.Sprintf("Line %d: %s", i+1, err.Error()))
			}
			if l.Description == "" {
				l.Description = it.Name
			}
			if it.IsAsset && l.Qty != 1 {
				return bad(fmt.Sprintf("Line %d: %s is a single asset, so the quantity must be 1.", i+1, it.Name))
			}
		}
		if l.Description == "" && l.Qty == 0 && l.UnitPrice == 0 {
			continue
		}
		if l.Description == "" {
			return bad(fmt.Sprintf("Line %d needs a description or an item.", i+1))
		}
		if !(l.Qty > 0) || l.UnitPrice < 0 || math.IsInf(l.Qty, 0) || math.IsInf(l.UnitPrice, 0) {
			return bad(fmt.Sprintf("Line %d: quantity must be more than 0 and the price can't be negative.", i+1))
		}
		lines = append(lines, l)
	}
	t := strings.TrimSpace
	if id == 0 {
		res, err := tx.Exec(`INSERT INTO invoices(project_id,kind,contact_id,date,due_date,location_id,reference,notes,discount,tax_rate,created_by,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.ProjectID, in.Kind, in.ContactID, in.Date, in.DueDate, in.LocationID, t(in.Reference), t(in.Notes), in.Discount, tax, a.ID, now())
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		audit(tx, a.ProjectID, a.ID, "invoice.create", "invoice", id, "Started a draft "+kindLabel(in.Kind))
	} else {
		tx.Exec(`UPDATE invoices SET contact_id=?, date=?, due_date=?, location_id=?, reference=?, notes=?, discount=?, tax_rate=? WHERE id=?`,
			in.ContactID, in.Date, in.DueDate, in.LocationID, t(in.Reference), t(in.Notes), in.Discount, tax, id)
		tx.Exec(`DELETE FROM invoice_lines WHERE invoice_id=?`, id)
	}
	for i, l := range lines {
		if _, err := tx.Exec(`INSERT INTO invoice_lines(invoice_id,item_id,description,qty,unit_price,position) VALUES(?,?,?,?,?,?)`,
			id, l.ItemID, l.Description, l.Qty, l.UnitPrice, i); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int64{"id": id})
	return nil
}

func (s *Server) handleDeleteInvoice(w http.ResponseWriter, r *http.Request, a *Access) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	inv, err := loadInvoice(s.DB, a.ProjectID, id)
	if err != nil {
		return err
	}
	if a.Level(invoicePerm(inv.Kind)) == None {
		return forbidden("You don't have permission to do this.")
	}
	if inv.Status != "draft" {
		return bad("Only drafts can be deleted. Void it instead.")
	}
	s.DB.Exec(`DELETE FROM invoices WHERE id=?`, id)
	audit(s.DB, a.ProjectID, a.ID, "invoice.delete", "invoice", id, "Deleted a draft "+kindLabel(inv.Kind))
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) handleInvoicePaid(w http.ResponseWriter, r *http.Request, a *Access) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct{ Paid bool }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	inv, err := loadInvoice(s.DB, a.ProjectID, id)
	if err != nil {
		return err
	}
	if !a.Can(invoicePerm(inv.Kind)) {
		return forbidden("You don't have permission to do this.")
	}
	if inv.Status != "issued" && inv.Status != "paid" {
		return bad("Only issued invoices can be marked paid.")
	}
	status, paid := "issued", any(nil)
	if in.Paid {
		status, paid = "paid", now()
	}
	s.DB.Exec(`UPDATE invoices SET status=?, paid_at=? WHERE id=?`, status, paid, id)
	msg := fmt.Sprintf("Marked %s %s as %s", kindLabel(inv.Kind), inv.Number, map[bool]string{true: "paid", false: "unpaid"}[in.Paid])
	audit(s.DB, a.ProjectID, a.ID, "invoice.paid", "invoice", id, msg)
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func nextInvoiceNumber(tx *Tx, pid int64, kind string) string {
	prefix := "INV-"
	if kind == "purchase" {
		prefix = "BILL-"
	}
	var n int
	tx.QueryRow(`SELECT COUNT(*) FROM invoices WHERE project_id=? AND kind=? AND number<>''`, pid, kind).Scan(&n)
	for {
		n++
		num := fmt.Sprintf("%s%04d", prefix, n)
		var exists int
		tx.QueryRow(`SELECT COUNT(*) FROM invoices WHERE project_id=? AND number=?`, pid, num).Scan(&exists)
		if exists == 0 {
			return num
		}
	}
}

// runInvoiceIssue finalises a draft: gives it a number and moves the stock.
func runInvoiceIssue(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in struct{ ID int64 }
	json.Unmarshal(payload, &in)
	inv, err := loadInvoice(c.tx, c.pid(), in.ID)
	if err != nil {
		return nil, "", err
	}
	if inv.Status != "draft" {
		return nil, "", bad("This " + kindLabel(inv.Kind) + " has already been issued.")
	}
	if len(inv.Lines) == 0 {
		return nil, "", bad("Add at least one line first.")
	}
	num := nextInvoiceNumber(c.tx, c.pid(), inv.Kind)
	needsLoc := false
	for _, l := range inv.Lines {
		if l.ItemID != nil {
			needsLoc = true
		}
	}
	var loc int64
	if needsLoc {
		if inv.LocationID == nil && c.actor.Off("locations") {
			main := mainLocation(c.tx, c.pid())
			inv.LocationID = &main
		}
		if inv.LocationID == nil {
			return nil, "", bad("Choose which location the stock " + map[string]string{"sale": "goes out of", "purchase": "comes into"}[inv.Kind] + ".")
		}
		loc = *inv.LocationID
		if _, err := c.location(loc); err != nil {
			return nil, "", err
		}
	}
	for _, l := range inv.Lines {
		if l.ItemID == nil {
			continue
		}
		it, err := c.activeItem(*l.ItemID)
		if err != nil {
			return nil, "", err
		}
		if inv.Kind == "sale" {
			from := loc
			if it.IsAsset {
				if from = c.assetLocation(it.ID); from == 0 {
					return nil, "", bad(it.Name + " isn't at any location, so it can't be sold.")
				}
			}
			if err := c.changeStock(it.ID, from, -l.Qty); err != nil {
				return nil, "", bad(it.Name + ": " + err.Error())
			}
			c.movement(it.ID, "issue", from, 0, l.Qty, "Sold", num)
			if it.IsAsset {
				c.tx.Exec(`UPDATE items SET status='disposed', updated_at=? WHERE id=?`, now(), it.ID)
			}
		} else {
			if it.IsAsset && c.assetLocation(it.ID) != 0 {
				// Already in stock: record the cost only.
			} else if err := c.changeStock(it.ID, loc, l.Qty); err != nil {
				return nil, "", err
			} else {
				c.movement(it.ID, "receive", 0, loc, l.Qty, "Bought", num)
			}
			// The latest purchase price becomes the item's cost.
			c.tx.Exec(`UPDATE items SET cost=?, updated_at=? WHERE id=?`, l.UnitPrice, now(), it.ID)
			if it.IsAsset && it.PurchaseDate == "" {
				c.tx.Exec(`UPDATE items SET purchase_date=? WHERE id=?`, inv.Date, it.ID)
			}
		}
	}
	c.tx.Exec(`UPDATE invoices SET status='issued', number=?, issued_at=? WHERE id=?`, num, now(), inv.ID)
	who := ""
	if inv.Contact != nil {
		who = " for " + inv.Contact.Name
		if inv.Kind == "purchase" {
			who = " from " + inv.Contact.Name
		}
	}
	p, _ := loadProject(c.tx, c.pid())
	cur := "USD"
	if p != nil {
		cur = p.Currency
	}
	return map[string]string{"number": num}, fmt.Sprintf("Issue %s %s%s, total %s %s", kindLabel(inv.Kind), num, who, cur, strconv.FormatFloat(inv.Total, 'f', 2, 64)), nil
}

// runInvoiceVoid cancels an issued invoice and puts the stock back.
func runInvoiceVoid(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in struct{ ID int64 }
	json.Unmarshal(payload, &in)
	inv, err := loadInvoice(c.tx, c.pid(), in.ID)
	if err != nil {
		return nil, "", err
	}
	if inv.Status != "issued" && inv.Status != "paid" {
		return nil, "", bad("Only issued " + kindLabel(inv.Kind) + "s can be voided.")
	}
	rows, err := c.tx.Query(`SELECT item_id, type, from_location, to_location, qty FROM movements WHERE project_id=? AND reference=? AND type IN ('issue','receive')`, c.pid(), inv.Number)
	if err != nil {
		return nil, "", err
	}
	type mv struct {
		item     int64
		typ      string
		from, to *int64
		qty      float64
	}
	var moves []mv
	for rows.Next() {
		var m mv
		rows.Scan(&m.item, &m.typ, &m.from, &m.to, &m.qty)
		moves = append(moves, m)
	}
	rows.Close()
	for _, m := range moves {
		if m.typ == "issue" && m.from != nil {
			c.changeStock(m.item, *m.from, m.qty)
			c.movement(m.item, "receive", 0, *m.from, m.qty, "Voided "+inv.Number, inv.Number+"-VOID")
			c.tx.Exec(`UPDATE items SET status='in_stock' WHERE id=? AND status='disposed'`, m.item)
		} else if m.typ == "receive" && m.to != nil {
			if err := c.changeStock(m.item, *m.to, -m.qty); err != nil {
				return nil, "", bad("Can't void: some of this stock has already been used. " + err.Error())
			}
			c.movement(m.item, "issue", *m.to, 0, m.qty, "Voided "+inv.Number, inv.Number+"-VOID")
		}
	}
	c.tx.Exec(`UPDATE invoices SET status='void' WHERE id=?`, inv.ID)
	return nil, fmt.Sprintf("Void %s %s and return its stock", kindLabel(inv.Kind), inv.Number), nil
}
