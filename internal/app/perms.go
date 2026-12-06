package app

// Level says what a user may do with one permission.
type Level string

const (
	None    Level = "none"    // not allowed
	Request Level = "request" // allowed, but the Owner must approve it first
	Allow   Level = "allow"   // allowed straight away
)

// PermDef describes one permission the Owner can hand out.
type PermDef struct {
	Key        string `json:"key"`
	Label      string `json:"label"`
	Group      string `json:"group"`
	Help       string `json:"help"`
	Approvable bool   `json:"approvable"` // can be set to "needs approval"
}

var PermDefs = []PermDef{
	{"items.view", "See items and stock", "Inventory", "Browse items, quantities and history.", false},
	{"costs.view", "See costs and stock value", "Inventory", "Purchase cost and the value of stock on hand.", false},
	{"items.create", "Add items", "Inventory", "Create new items.", true},
	{"items.edit", "Edit items", "Inventory", "Change names, prices, barcodes and other details.", true},
	{"items.delete", "Delete items", "Inventory", "Remove items from the active list (the Owner can restore them).", true},
	{"stock.receive", "Receive stock", "Stock", "Add stock that arrives (deliveries, returns).", true},
	{"stock.issue", "Use / sell stock", "Stock", "Take stock out (sales, usage, damage).", true},
	{"stock.transfer", "Move stock between locations", "Stock", "Transfer stock from one location to another.", true},
	{"stock.adjust", "Stock counts and corrections", "Stock", "Set the counted quantity when the numbers don't match.", true},
	{"setup.manage", "Manage locations and categories", "Setup", "Add and rename locations, categories and custom fields.", false},
	{"data.import", "Import from Excel", "Data", "Bring in items and stock from Excel or CSV files.", true},
	{"data.export", "Export to Excel", "Data", "Download items, stock and history as Excel files.", false},
	{"reports.view", "See the activity log", "Data", "Who did what, and when.", false},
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

// Presets are starting points when the Owner adds someone. Every permission can be changed afterwards.
var Presets = []struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help"`
	Perms Perms  `json:"perms"`
}{
	{"viewer", "Viewer", "Can look, can't change anything.", Perms{
		"items.view": Allow,
	}},
	{"staff", "Staff", "Day-to-day stock work. Corrections and item changes need your approval.", Perms{
		"items.view": Allow, "items.create": Request, "items.edit": Request, "items.delete": Request,
		"stock.receive": Allow, "stock.issue": Allow, "stock.transfer": Allow, "stock.adjust": Request,
	}},
	{"manager", "Manager", "Runs the inventory. Deletes and imports still need your approval.", Perms{
		"items.view": Allow, "costs.view": Allow, "items.create": Allow, "items.edit": Allow, "items.delete": Request,
		"stock.receive": Allow, "stock.issue": Allow, "stock.transfer": Allow, "stock.adjust": Allow,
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

type User struct {
	ID           int64   `json:"id"`
	Username     string  `json:"username"`
	Name         string  `json:"name"`
	IsOwner      bool    `json:"is_owner"`
	Active       bool    `json:"active"`
	Perms        Perms   `json:"perms"`
	Locations    []int64 `json:"locations"` // empty means every location
	MustChangePW bool    `json:"must_change_password"`
	CreatedAt    string  `json:"created_at"`
	LastLogin    *string `json:"last_login"`
}

// Level returns what this user may do for a permission. The Owner may do everything.
func (u *User) Level(key string) Level {
	if u.IsOwner {
		return Allow
	}
	l := u.Perms.Clean()[key]
	if l == "" {
		return None
	}
	return l
}

func (u *User) Can(key string) bool { return u.Level(key) == Allow }

// CanLocation reports whether the user may work with stock in a location.
func (u *User) CanLocation(id int64) bool {
	if u.IsOwner || len(u.Locations) == 0 {
		return true
	}
	for _, l := range u.Locations {
		if l == id {
			return true
		}
	}
	return false
}
