package app

import (
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
)

// Fault & repair tickets: a device stops working, someone reports it, someone fixes it.

var ticketStatuses = map[string]string{"open": "Open", "in_progress": "In progress", "waiting_parts": "Waiting for parts", "resolved": "Resolved", "unrepairable": "Unrepairable"}

type ticketOut struct {
	ID          int64    `json:"id"`
	Number      int64    `json:"number"`
	ItemID      *int64   `json:"item_id"`
	ItemName    *string  `json:"item_name"`
	ItemSKU     *string  `json:"item_sku"`
	Category    *string  `json:"category"`
	Description string   `json:"description"`
	ReportedBy  string   `json:"reported_by"`
	ReportedAt  string   `json:"reported_at"`
	Action      string   `json:"action_taken"`
	Vendor      string   `json:"vendor"`
	Status      string   `json:"status"`
	ResolvedAt  *string  `json:"resolved_at"`
	Cost        *float64 `json:"cost"`
	UpdatedAt   string   `json:"updated_at"`
}

func (s *Server) tickets(a *Access, cond string, args []any, limit int) ([]ticketOut, error) {
	q := `SELECT t.id, t.number, t.item_id, i.name, i.sku, c.name, t.description, t.reported_by, t.reported_at, t.action_taken, t.vendor, t.status, t.resolved_at, t.cost, t.updated_at
		FROM tickets t LEFT JOIN items i ON i.id=t.item_id LEFT JOIN categories c ON c.id=i.category_id
		WHERE t.project_id=? AND ` + cond
	args = append([]any{a.ProjectID}, args...)
	if !a.Full() && (len(a.Categories) > 0 || a.ownOnly()) {
		fc, fa := itemFilter(a, "i")
		// Tickets about items they can't see are hidden, except ones they reported.
		q += ` AND ((t.item_id IS NOT NULL` + fc + `) OR t.created_by=?)`
		args = append(append(args, fa...), a.ID)
	}
	q += ` ORDER BY t.status IN ('resolved','unrepairable'), t.id DESC LIMIT ?`
	rows, err := s.DB.Query(q, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ticketOut{}
	for rows.Next() {
		var t ticketOut
		var cost float64
		if err := rows.Scan(&t.ID, &t.Number, &t.ItemID, &t.ItemName, &t.ItemSKU, &t.Category, &t.Description, &t.ReportedBy, &t.ReportedAt,
			&t.Action, &t.Vendor, &t.Status, &t.ResolvedAt, &cost, &t.UpdatedAt); err != nil {
			return nil, err
		}
		if !a.Hides("cost") {
			t.Cost = &cost
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Server) handleListTickets(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Can("items.view") && !a.Can("tickets.create") && !a.Can("tickets.manage") {
		return forbidden("You don't have access to fault tickets.")
	}
	cond, args := "1=1", []any{}
	switch st := r.URL.Query().Get("status"); st {
	case "", "all":
	case "open":
		cond = "t.status NOT IN ('resolved','unrepairable')"
	default:
		cond = "t.status=?"
		args = append(args, st)
	}
	if id, _ := strconv.ParseInt(r.URL.Query().Get("item"), 10, 64); id > 0 {
		cond += " AND t.item_id=?"
		args = append(args, id)
	}
	t, err := s.tickets(a, cond, args, 500)
	if err != nil {
		return err
	}
	writeJSON(w, 200, map[string]any{"tickets": t, "statuses": ticketStatuses})
	return nil
}

func (s *Server) handleCreateTicket(w http.ResponseWriter, r *http.Request, a *Access) error {
	if !a.Can("tickets.create") && !a.Can("tickets.manage") {
		return forbidden("You don't have permission to report faults.")
	}
	var in struct {
		ItemID      int64  `json:"item_id"`
		Description string `json:"description"`
		ReportedBy  string `json:"reported_by"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	in.Description = strings.TrimSpace(in.Description)
	if in.Description == "" {
		return bad("Describe the fault.")
	}
	if strings.TrimSpace(in.ReportedBy) == "" {
		in.ReportedBy = a.Name
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c := &actionCtx{tx: tx, actor: a}
	var itemID any
	label := "no specific item"
	if in.ItemID != 0 {
		it, err := c.activeItem(in.ItemID)
		if err != nil {
			return err
		}
		itemID = it.ID
		label = itemLabel(it.Name, it.SKU)
		if it.IsAsset {
			tx.Exec(`UPDATE items SET condition=CASE WHEN condition='working' OR condition='not_tested' THEN 'not_working' ELSE condition END,
				fault=?, fault_date=?, updated_at=? WHERE id=?`, in.Description, now()[:10], now(), it.ID)
			c.movement(it.ID, "status", 0, 0, 0, "Fault reported: "+in.Description, "")
		}
	}
	var num int64
	tx.QueryRow(`SELECT COALESCE(MAX(number),0)+1 FROM tickets WHERE project_id=?`, a.ProjectID).Scan(&num)
	res, err := tx.Exec(`INSERT INTO tickets(project_id,number,item_id,description,reported_by,reported_at,created_by,updated_at) VALUES(?,?,?,?,?,?,?,?)`,
		a.ProjectID, num, itemID, in.Description, strings.TrimSpace(in.ReportedBy), now(), a.ID, now())
	if err != nil {
		return err
	}
	id, _ := res.LastInsertId()
	audit(tx, a.ProjectID, a.ID, "ticket.create", "ticket", id, fmt.Sprintf("Reported fault #%d on %s: %s", num, label, in.Description))
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int64{"id": id, "number": num})
	return nil
}

func (s *Server) handleUpdateTicket(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "tickets.manage"); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var in struct {
		Status string   `json:"status"`
		Action string   `json:"action_taken"`
		Vendor string   `json:"vendor"`
		Cost   *float64 `json:"cost"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if _, ok := ticketStatuses[in.Status]; !ok {
		return bad("Unknown ticket status.")
	}
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var num int64
	var oldStatus string
	var itemID *int64
	var oldCost float64
	if err := tx.QueryRow(`SELECT number, status, item_id, cost FROM tickets WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&num, &oldStatus, &itemID, &oldCost); err != nil {
		return notFound("That ticket doesn't exist.")
	}
	c := &actionCtx{tx: tx, actor: a}
	if itemID != nil {
		if _, err := c.item(*itemID); err != nil {
			return err
		}
	}
	cost := oldCost
	if in.Cost != nil && !a.Hides("cost") {
		if *in.Cost < 0 || math.IsNaN(*in.Cost) {
			return bad("Repair cost can't be negative.")
		}
		cost = *in.Cost
	}
	closed := in.Status == "resolved" || in.Status == "unrepairable"
	var resolved any
	if closed {
		resolved = now()
	}
	tx.Exec(`UPDATE tickets SET status=?, action_taken=?, vendor=?, cost=?, resolved_at=?, updated_at=? WHERE id=?`,
		in.Status, strings.TrimSpace(in.Action), strings.TrimSpace(in.Vendor), cost, resolved, now(), id)
	// Keep the device's condition in step with its ticket.
	if itemID != nil && in.Status != oldStatus {
		it, _ := getItem(tx, a.ProjectID, *itemID)
		if it != nil && it.IsAsset {
			switch in.Status {
			case "resolved":
				status := it.Status
				if status == "repair" {
					status = "in_stock"
				}
				tx.Exec(`UPDATE items SET condition='working', fault='', fault_date='', status=?, updated_at=? WHERE id=?`, status, now(), it.ID)
				c.movement(it.ID, "status", 0, 0, 0, fmt.Sprintf("Fault #%d resolved: working again", num), "")
			case "in_progress", "waiting_parts":
				if it.Status != "repair" {
					tx.Exec(`UPDATE items SET status='repair', updated_at=? WHERE id=?`, now(), it.ID)
					c.movement(it.ID, "status", 0, 0, 0, fmt.Sprintf("Fault #%d: sent for repair", num), "")
				}
			case "unrepairable":
				tx.Exec(`UPDATE items SET condition='not_working', updated_at=? WHERE id=?`, now(), it.ID)
				c.movement(it.ID, "status", 0, 0, 0, fmt.Sprintf("Fault #%d: can't be repaired", num), "")
			}
		}
	}
	msg := fmt.Sprintf("Updated fault #%d", num)
	if in.Status != oldStatus {
		msg = fmt.Sprintf("Fault #%d: %s → %s", num, ticketStatuses[oldStatus], ticketStatuses[in.Status])
	}
	audit(tx, a.ProjectID, a.ID, "ticket.update", "ticket", id, msg)
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}
