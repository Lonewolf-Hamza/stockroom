package app

// Level says what a person may do with one permission.
type Level string

const (
	None    Level = "none"    // not allowed
	Request Level = "request" // allowed, but a manager must approve it first
	Allow   Level = "allow"   // allowed straight away
)

// PermDef describes one permission a manager can hand out.
type PermDef struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Group      string `json:"group"`
	Help       string `json:"help"`
	Approvable bool   `json:"approvable"` // can be set to "needs approval"
}

var PermDefs = []PermDef{
	{"items.view", "See items and stock", "Inventory", "Browse items, assets, quantities and history.", false},
	{"costs.view", "See costs and stock value", "Inventory", "Purchase cost and the value of stock on hand.", false},
	{"items.create", "Add items", "Inventory", "Create new items and assets.", true},
	{"items.edit", "Edit items", "Inventory", "Change details: names, prices, serials, specifications.", true},
	{"items.delete", "Delete items", "Inventory", "Remove items from the active list (a manager can restore them).", true},
	{"stock.receive", "Receive stock", "Stock", "Add stock that arrives (deliveries, returns).", true},
	{"stock.issue", "Use / sell stock", "Stock", "Take stock out (sales, usage, damage).", true},
	{"stock.transfer", "Move between locations", "Stock", "Move stock or assets from one location to another.", true},
	{"stock.adjust", "Stock counts and corrections", "Stock", "Set the counted quantity when the numbers don't match.", true},
	{"assets.assign", "Assign assets and change status", "Assets", "Give a device to someone, take it back, mark it deployed, under repair or disposed.", true},
	{"tickets.create", "Report faults", "Assets", "Open a fault ticket for a device.", false},
	{"tickets.manage", "Handle repairs", "Assets", "Update and close fault tickets, record vendors and repair costs.", false},
	{"sales.view", "See invoices and bills", "Invoices", "View sales invoices, supplier bills, customers and suppliers.", false},
	{"sales.create", "Make sales invoices", "Invoices", "Create invoices; issuing one takes the stock out.", true},
	{"purchases.create", "Record supplier bills", "Invoices", "Record bills from suppliers; issuing one brings the stock in.", true},
	{"setup.manage", "Manage sites and categories", "Setup", "Add and rename sites, departments, categories and custom fields.", false},
	{"data.import", "Import from Excel", "Data", "Bring in items, assets and stock from Excel or CSV files.", true},
	{"data.export", "Export to Excel", "Data", "Download items, stock and history as Excel files.", false},
	{"reports.view", "See the activity log", "Data", "Who did what in this project, and when.", false},
}

func permDef(key string) (PermDef, bool) {
	for _, d := range PermDefs {
		if d.Key == key {
			return d, true
		}
	}
	return PermDef{}, false
}

type Perms map[string]Level

// Presets are starting points when adding someone to a project. Every permission can be changed afterwards.
var Presets = []struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help"`
	Perms Perms  `json:"perms"`
}{
	{"viewer", "Viewer", "Can look, can't change anything.", Perms{
		"items.view": Allow,
	}},
	{"employee", "Employee", "Sees the assets assigned to them and reports faults. Pair it with \"Only their own assets\".", Perms{
		"items.view": Allow, "tickets.create": Allow,
	}},
	{"staff", "Staff", "Day-to-day work. Corrections, item changes and invoices need approval.", Perms{
		"items.view": Allow, "items.create": Request, "items.edit": Request, "items.delete": Request,
		"stock.receive": Allow, "stock.issue": Allow, "stock.transfer": Allow, "stock.adjust": Request,
		"assets.assign": Allow, "tickets.create": Allow, "tickets.manage": Allow,
		"sales.view": Allow, "sales.create": Request, "purchases.create": Request,
	}},
	{"manager", "Supervisor", "Runs the inventory. Deletes and imports still need approval.", Perms{
		"items.view": Allow, "costs.view": Allow, "items.create": Allow, "items.edit": Allow, "items.delete": Request,
		"stock.receive": Allow, "stock.issue": Allow, "stock.transfer": Allow, "stock.adjust": Allow,
		"assets.assign": Allow, "tickets.create": Allow, "tickets.manage": Allow,
		"sales.view": Allow, "sales.create": Allow, "purchases.create": Allow,
		"setup.manage": Allow, "data.import": Request, "data.export": Allow, "reports.view": Allow,
	}},
}

// Clean drops unknown keys and levels that a permission doesn't support.
func (p Perms) Clean() Perms {
	out := Perms{}
	for k, l := range p {
		d, ok := permDef(k)
		if !ok {
			continue
		}
		switch l {
		case Allow:
			out[k] = Allow
		case Request:
			if d.Approvable {
				out[k] = Request
			}
		}
	}
	return out
}

// Built-in fields a manager can hide from someone. Custom field keys can be hidden too.
var HideableFields = []struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}{
	{"price", "Selling price"},
	{"serial", "Serial numbers"},
	{"assigned_to", "Who an asset is assigned to"},
	{"purchase", "Purchase date and warranty"},
	{"barcode", "Barcodes"},
}

// User is a person's account. Accounts are shared across projects.
type User struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	Name         string  `json:"name"`
	IsAdmin      bool    `json:"is_admin"` // runs the whole Stockroom: creates projects, sees everything
	Active       bool    `json:"active"`
	MustChangePW bool    `json:"must_change_password"`
	CreatedAt    string  `json:"created_at"`
	LastLogin    *string `json:"last_login"`
}

// Member is a person's place in one project.
type Member struct {
	Role       string   `json:"role"` // "manager" runs the project; "member" has the permissions below
	Perms      Perms    `json:"perms"`
	Locations  []int64  `json:"locations"`  // empty means every location
	Categories []int64  `json:"categories"` // empty means every category
	Hidden     []string `json:"hidden"`     // fields they can't see
	OwnOnly    bool     `json:"own_only"`   // only items assigned to them
}

// Access is what one person may do inside one project.
type Access struct {
	*User
	ProjectID int64
	Member
	allLocs []int64         // Locations plus their departments
	off     map[string]bool // features the project has switched off
}

// Full means everything in this project: the Admin, or the project's manager.
func (a *Access) Full() bool { return a.IsAdmin || a.Role == "manager" }

func (a *Access) Level(key string) Level {
	if a.Full() {
		return Allow
	}
	l := a.Perms.Clean()[key]
	if l == "" {
		return None
	}
	return l
}

func (a *Access) Can(key string) bool { return a.Level(key) == Allow }

func (a *Access) CanLocation(id int64) bool {
	if a.Full() || len(a.Locations) == 0 {
		return true
	}
	for _, l := range a.allLocs {
		if l == id {
			return true
		}
	}
	return false
}

func (a *Access) CanCategory(id *int64) bool {
	if a.Full() || len(a.Categories) == 0 {
		return true
	}
	if id == nil {
		return false
	}
	for _, c := range a.Categories {
		if c == *id {
			return true
		}
	}
	return false
}

func (a *Access) Hides(field string) bool {
	if a.Full() {
		return false
	}
	if field == "cost" {
		return !a.Can("costs.view")
	}
	for _, h := range a.Hidden {
		if h == field {
			return true
		}
	}
	return false
}

func (a *Access) ownOnly() bool { return !a.Full() && a.OwnOnly }
