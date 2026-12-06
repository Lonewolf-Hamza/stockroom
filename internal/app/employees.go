package app

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
)

// Employees are people who hold the company's equipment (a laptop, a phone) but don't sign in to
// Stockroom. They're entered once, with a phone number and email, and then picked when assigning.

type Employee struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Code       string `json:"code"` // their employee ID, if the company uses them
	Phone      string `json:"phone"`
	Email      string `json:"email"`
	Department string `json:"department"`
	Notes      string `json:"notes"`
	Archived   bool   `json:"archived"`
	Assets     int    `json:"assets"` // how many assets they have now
}

type EmployeeInput struct {
	Name       string `json:"name"`
	Code       string `json:"code"` // their employee ID, if the company uses them
	Phone      string `json:"phone"`
	Email      string `json:"email"`
	Department string `json:"department"`
	Notes      string `json:"notes"`
}

func (in *EmployeeInput) clean() error {
	t := strings.TrimSpace
	in.Name, in.Phone, in.Email, in.Department, in.Notes = t(in.Name), t(in.Phone), t(in.Email), t(in.Department), t(in.Notes)
	in.Code = t(in.Code)
	if in.Name == "" {
		return bad("Enter the employee's name.")
	}
	if len(in.Name) > 200 || len(in.Code) > 100 || len(in.Phone) > 100 || len(in.Email) > 200 || len(in.Department) > 200 {
		return bad("That's too long.")
	}
	if in.Email != "" && (!strings.Contains(in.Email, "@") || strings.ContainsAny(in.Email, " ,;")) {
		return bad("That email address doesn't look right.")
	}
	return nil
}

// canSeeHolders: the list of employees shows who has what, so it needs the same access.
func canSeeHolders(a *Access) error {
	if err := requirePerm(a, "items.view"); err != nil {
		return err
	}
	if a.Hides("assigned_to") || a.ownOnly() {
		return forbidden("You don't have access to who has the equipment.")
	}
	return nil
}

// canManageEmployees: anyone who can assign assets without approval may add and edit employees.
// Someone whose assigning needs approval can still add a new employee while assigning.
func canManageEmployees(a *Access) error {
	if err := canSeeHolders(a); err != nil {
		return err
	}
	if !a.Full() && !a.Can("assets.assign") {
		return forbidden("You don't have permission to add or change employees.")
	}
	return nil
}

func (s *Server) handleListEmployees(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := canSeeHolders(a); err != nil {
		return err
	}
	fc, fa := itemFilter(a, "i")
	args := append(fa, a.ProjectID, r.URL.Query().Get("archived") == "1")
	rows, err := s.DB.Query(`SELECT e.id, e.name, e.code, e.phone, e.email, e.department, e.notes, e.archived,
		(SELECT COUNT(*) FROM items i WHERE i.employee_id=e.id AND i.archived=0`+fc+`)
		FROM employees e WHERE e.project_id=? AND e.archived=? ORDER BY e.name COLLATE NOCASE, e.id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	out := []Employee{}
	for rows.Next() {
		var e Employee
		if err := rows.Scan(&e.ID, &e.Name, &e.Code, &e.Phone, &e.Email, &e.Department, &e.Notes, &e.Archived, &e.Assets); err != nil {
			return err
		}
		out = append(out, e)
	}
	writeJSON(w, 200, map[string]any{"employees": out})
	return rows.Err()
}

func (s *Server) handleSaveEmployee(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := canManageEmployees(a); err != nil {
		return err
	}
	var in struct {
		EmployeeInput
		Archived bool `json:"archived"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if err := in.clean(); err != nil {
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
	}
	if in.Code != "" {
		var other string
		if tx.QueryRow(`SELECT name FROM employees WHERE project_id=? AND LOWER(code)=LOWER(?) AND id<>?`, a.ProjectID, in.Code, id).Scan(&other) == nil {
			return bad(fmt.Sprintf("Employee ID %s already belongs to %s.", in.Code, other))
		}
	}
	if r.Method == http.MethodPost {
		var created bool
		if id, created, err = findOrAddEmployee(tx, a.ProjectID, &in.EmployeeInput); err != nil {
			return err
		}
		if !created {
			return bad(fmt.Sprintf("%s is already on the list of employees.", in.Name))
		}
		audit(tx, a.ProjectID, a.ID, "employee.create", "employee", id, "Added employee "+in.Name)
	} else {
		var old Employee
		if err := tx.QueryRow(`SELECT name, archived FROM employees WHERE id=? AND project_id=?`, id, a.ProjectID).Scan(&old.Name, &old.Archived); err == sql.ErrNoRows {
			return notFound("That employee doesn't exist.")
		} else if err != nil {
			return err
		}
		if in.Archived && !old.Archived {
			var n int
			tx.QueryRow(`SELECT COUNT(*) FROM items WHERE employee_id=? AND archived=0`, id).Scan(&n)
			if n > 0 {
				return bad(fmt.Sprintf("%s still has %d asset%s. Take %s back or give %s to someone else first.",
					old.Name, n, plural(n), them(n), them(n)))
			}
		}
		if _, err := tx.Exec(`UPDATE employees SET name=?, code=?, phone=?, email=?, department=?, notes=?, archived=?, updated_at=? WHERE id=? AND project_id=?`,
			in.Name, in.Code, in.Phone, in.Email, in.Department, in.Notes, in.Archived, now(), id, a.ProjectID); err != nil {
			return err
		}
		// Their assets show the name they have now.
		if in.Name != old.Name {
			if _, err := tx.Exec(`UPDATE items SET assigned_to=? WHERE employee_id=? AND project_id=?`, in.Name, id, a.ProjectID); err != nil {
				return err
			}
		}
		what := "Updated employee " + in.Name
		switch {
		case in.Archived && !old.Archived:
			what = "Removed employee " + in.Name
		case !in.Archived && old.Archived:
			what = "Brought back employee " + in.Name
		}
		audit(tx, a.ProjectID, a.ID, "employee.update", "employee", id, what)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]int64{"id": id})
	return nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func them(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

// findOrAddEmployee returns the employee with this employee ID, or this name and the same phone or
// email, or adds them. So typing someone in twice doesn't make two of them.
func findOrAddEmployee(tx queryer, pid int64, in *EmployeeInput) (id int64, created bool, err error) {
	if err := in.clean(); err != nil {
		return 0, false, err
	}
	if in.Code != "" {
		var name string
		var archived bool
		if err := tx.QueryRow(`SELECT id, name, archived FROM employees WHERE project_id=? AND LOWER(code)=LOWER(?)`, pid, in.Code).Scan(&id, &name, &archived); err == nil {
			if !strings.EqualFold(name, in.Name) {
				return 0, false, bad(fmt.Sprintf("Employee ID %s already belongs to %s.", in.Code, name))
			}
			if archived {
				tx.Exec(`UPDATE employees SET archived=0, updated_at=? WHERE id=?`, now(), id)
			}
			return id, false, nil
		}
	}
	rows, err := tx.Query(`SELECT id, code, phone, email, archived FROM employees WHERE project_id=? AND LOWER(name)=LOWER(?)`, pid, in.Name)
	if err != nil {
		return 0, false, err
	}
	type match struct {
		id       int64
		archived bool
	}
	var found []match
	for rows.Next() {
		var m match
		var code, phone, email string
		rows.Scan(&m.id, &code, &phone, &email, &m.archived)
		if in.Code != "" && code != "" {
			continue // a different employee ID: a different person with the same name
		}
		sameEmail := in.Email != "" && strings.EqualFold(email, in.Email)
		samePhone := in.Phone != "" && digits(phone) != "" && digits(phone) == digits(in.Phone)
		noDetails := in.Email == "" && in.Phone == ""
		if sameEmail || samePhone || noDetails {
			found = append(found, m)
		}
	}
	rows.Close()
	if len(found) > 0 {
		m := found[0]
		if m.archived {
			if _, err := tx.Exec(`UPDATE employees SET archived=0, updated_at=? WHERE id=?`, now(), m.id); err != nil {
				return 0, false, err
			}
		}
		return m.id, false, nil
	}
	ts := now()
	res, err := tx.Exec(`INSERT INTO employees(project_id,name,code,phone,email,department,notes,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
		pid, in.Name, in.Code, in.Phone, in.Email, in.Department, in.Notes, ts, ts)
	if err != nil {
		return 0, false, err
	}
	id, err = res.LastInsertId()
	return id, true, err
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// holderInput says who an asset goes to: a team member, an employee (picked from the list, or
// added there and then), or just a name. All empty means nobody: it's back in stock.
type holderInput struct {
	AssignedTo     *string        `json:"assigned_to"`
	AssignedUserID *int64         `json:"assigned_user_id"`
	EmployeeID     *int64         `json:"employee_id"`
	NewEmployee    *EmployeeInput `json:"new_employee"`
}

func (h *holderInput) given() bool {
	return h.AssignedTo != nil || h.AssignedUserID != nil || h.EmployeeID != nil || h.NewEmployee != nil
}

// resolveHolder turns a holderInput into the name shown and the team member or employee it links to.
// A new employee is added (or found, if they're already on the list).
func (c *actionCtx) resolveHolder(h holderInput) (name string, uid, eid *int64, note string, err error) {
	switch {
	case h.NewEmployee != nil:
		id, created, err := findOrAddEmployee(c.tx, c.pid(), h.NewEmployee)
		if err != nil {
			return "", nil, nil, "", err
		}
		c.tx.QueryRow(`SELECT name FROM employees WHERE id=?`, id).Scan(&name)
		if created {
			note = "added employee " + name
		}
		return name, nil, &id, note, nil
	case h.EmployeeID != nil && *h.EmployeeID != 0:
		if err := c.tx.QueryRow(`SELECT name FROM employees WHERE id=? AND project_id=? AND archived=0`, *h.EmployeeID, c.pid()).Scan(&name); err != nil {
			return "", nil, nil, "", bad("That employee isn't on this project's list.")
		}
		id := *h.EmployeeID
		return name, nil, &id, "", nil
	case h.AssignedUserID != nil && *h.AssignedUserID != 0:
		if err := c.tx.QueryRow(`SELECT u.name FROM users u JOIN project_members m ON m.user_id=u.id WHERE u.id=? AND m.project_id=?`, *h.AssignedUserID, c.pid()).Scan(&name); err != nil {
			return "", nil, nil, "", bad("That person isn't in this project.")
		}
		id := *h.AssignedUserID
		return name, &id, nil, "", nil
	case h.AssignedTo != nil:
		return strings.TrimSpace(*h.AssignedTo), nil, nil, "", nil
	}
	return "", nil, nil, "", nil
}
