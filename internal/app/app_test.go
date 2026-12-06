package app

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/xuri/excelize/v2"
	_ "modernc.org/sqlite"
)

type client struct {
	t    *testing.T
	base string
	hc   *http.Client
	pid  int64
}

func newServer(t *testing.T) (*Server, string) {
	t.Helper()
	db := openTestDB(t)
	s := &Server{DB: db, Version: "test", SetupToken: "setup-secret",
		Static: fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts.URL
}

var testDBs int

// openTestDB gives each test a new database: SQLite by default, or MySQL/MariaDB when
// STOCKROOM_TEST_MYSQL is set to a server URL such as mysql://root@127.0.0.1:3306/
func openTestDB(t *testing.T) *DB {
	t.Helper()
	base := os.Getenv("STOCKROOM_TEST_MYSQL")
	if base == "" {
		db, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	testDBs++
	name := fmt.Sprintf("stockroom_test_%d_%d", os.Getpid(), testDBs)
	cfg, err := mysqlConfig(strings.TrimSuffix(base, "/") + "/mysql")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatal(err)
	}
	db, err := OpenMySQL(strings.TrimSuffix(base, "/") + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); admin.Exec("DROP DATABASE " + name); admin.Close() })
	return db
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, hc: &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	req.Header.Set("X-Stockroom", "1")
	req.Header.Set("Content-Type", "application/json")
	res, err := c.hc.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (c *client) must(method, path string, body any, want int) map[string]any {
	c.t.Helper()
	code, out := c.do(method, path, body)
	if code != want {
		c.t.Fatalf("%s %s: got %d want %d: %v", method, path, code, want, out)
	}
	return out
}

// p builds a path inside the client's current project.
func (c *client) p(path string) string { return fmt.Sprintf("/api/p/%d%s", c.pid, path) }

func num(v any) int64 { return int64(v.(float64)) }

// setup creates the Admin and their first project; returns the Admin client and the project's first location.
func setup(t *testing.T) (*Server, string, *client, int64) {
	s, base := newServer(t)
	admin := newClient(t, base)
	admin.must("POST", "/api/setup", map[string]string{"token": "wrong", "name": "Olivia", "username": "olivia", "password": "password123"}, 403)
	admin.must("POST", "/api/setup", map[string]string{"token": "setup-secret", "company": "Acme", "name": "Olivia", "username": "olivia", "password": "password123"}, 200)
	s.SetupToken = "again"
	newClient(t, base).must("POST", "/api/setup", map[string]string{"token": "again", "name": "Mallory", "username": "mallory", "password": "password123"}, 403)
	me := admin.must("GET", "/api/me", nil, 200)
	admin.pid = num(me["projects"].([]any)[0].(map[string]any)["id"])
	meta := admin.must("GET", admin.p("/meta"), nil, 200)
	loc := num(meta["locations"].([]any)[0].(map[string]any)["id"])
	return s, base, admin, loc
}

// addMember creates an account in the manager's project and signs it in.
func addMember(t *testing.T, mgr *client, base, username string, m Member) *client {
	body := map[string]any{"new": true, "username": username, "name": username, "password": "password123",
		"role": m.Role, "perms": m.Perms, "locations": m.Locations, "categories": m.Categories, "hidden": m.Hidden, "own_only": m.OwnOnly}
	mgr.must("POST", mgr.p("/members"), body, 200)
	c := newClient(t, base)
	c.pid = mgr.pid
	c.must("POST", "/api/login", map[string]string{"username": username, "password": "password123"}, 200)
	return c
}

func uid(t *testing.T, c *client) int64 {
	return num(c.must("GET", "/api/me", nil, 200)["user"].(map[string]any)["id"])
}

func qtyOf(t *testing.T, c *client, item float64) float64 {
	out := c.must("GET", c.p(fmt.Sprintf("/items/%d", int(item))), nil, 200)
	return out["item"].(map[string]any)["qty"].(float64)
}

func TestStockRules(t *testing.T) {
	_, _, admin, loc := setup(t)

	req, _ := http.NewRequest("POST", admin.base+admin.p("/items"), bytes.NewReader([]byte(`{"name":"x"}`)))
	res, _ := admin.hc.Do(req)
	if res.StatusCode != 403 {
		t.Fatalf("missing header: got %d", res.StatusCode)
	}

	out := admin.must("POST", admin.p("/items"), map[string]any{"name": "Gloves", "sku": "GLV", "unit": "box", "cost": 4, "reorder_level": 10, "opening_qty": 25, "opening_location_id": loc}, 200)
	id := out["result"].(map[string]any)["id"].(float64)
	if q := qtyOf(t, admin, id); q != 25 {
		t.Fatalf("opening qty: %v", q)
	}
	admin.must("POST", admin.p("/items"), map[string]any{"name": "Other", "sku": "glv"}, 400)
	admin.must("POST", admin.p("/stock/receive"), map[string]any{"item_id": id, "location_id": loc, "qty": 5}, 200)
	admin.must("POST", admin.p("/stock/issue"), map[string]any{"item_id": id, "location_id": loc, "qty": 100}, 400)
	admin.must("POST", admin.p("/stock/issue"), map[string]any{"item_id": id, "location_id": loc, "qty": 22}, 200)
	if dash := admin.must("GET", admin.p("/dashboard"), nil, 200); dash["low_count"].(float64) != 1 {
		t.Fatalf("low stock should be flagged")
	}
	l2 := admin.must("POST", admin.p("/locations"), map[string]string{"name": "Van"}, 200)["id"].(float64)
	admin.must("POST", admin.p("/stock/transfer"), map[string]any{"item_id": id, "from_location_id": loc, "to_location_id": l2, "qty": 3}, 200)
	admin.must("POST", admin.p("/stock/adjust"), map[string]any{"item_id": id, "location_id": l2, "counted": 2}, 200)
	if q := qtyOf(t, admin, id); q != 7 {
		t.Fatalf("after transfer+count: %v", q)
	}
	admin.must("DELETE", admin.p(fmt.Sprintf("/items/%d", int(id))), nil, 200)
	if admin.must("GET", admin.p("/items"), nil, 200)["total"].(float64) != 0 {
		t.Fatal("deleted item still listed")
	}
	admin.must("POST", admin.p(fmt.Sprintf("/items/%d/restore", int(id))), nil, 200)
}

func TestProjectsAreSeparate(t *testing.T) {
	_, base, admin, loc := setup(t)
	admin.must("POST", admin.p("/items"), map[string]any{"name": "Router", "sku": "R1", "opening_qty": 1, "opening_location_id": loc}, 200)

	p2 := num(admin.must("POST", "/api/projects", map[string]string{"name": "Branch Two"}, 200)["id"])
	other := *admin
	other.pid = p2
	// Same code in another project is fine; items don't leak across.
	other.must("POST", other.p("/items"), map[string]any{"name": "Router", "sku": "R1"}, 200)
	if other.must("GET", other.p("/items"), nil, 200)["total"].(float64) != 1 {
		t.Fatal("project 2 should only see its own item")
	}
	// A location from project 1 can't be used in project 2.
	itemID := other.must("GET", other.p("/items"), nil, 200)["items"].([]any)[0].(map[string]any)["id"].(float64)
	other.must("POST", other.p("/stock/receive"), map[string]any{"item_id": itemID, "location_id": loc, "qty": 1}, 400)

	// A manager of project 2 runs it, but can't see project 1 or create projects.
	mgr := addMember(t, &other, base, "maya", Member{Role: "manager"})
	mgr.must("GET", mgr.p("/members"), nil, 200)
	mgr.must("GET", fmt.Sprintf("/api/p/%d/items", admin.pid), nil, 404)
	mgr.must("POST", "/api/projects", map[string]string{"name": "Mine"}, 403)
	mgr.must("PUT", mgr.p("/project"), map[string]any{"name": "Branch Store", "currency": "PKR"}, 200)
	// Managers can't make other managers.
	mgr.must("POST", mgr.p("/members"), map[string]any{"new": true, "username": "max", "name": "Max", "password": "password123", "role": "manager"}, 403)
	mgr.must("POST", mgr.p("/members"), map[string]any{"new": true, "username": "max", "name": "Max", "password": "password123", "perms": Perms{"items.view": Allow}}, 200)
	if ps := mgr.must("GET", "/api/me", nil, 200)["projects"].([]any); len(ps) != 1 {
		t.Fatalf("manager should see 1 project, got %d", len(ps))
	}
	// The Admin's log shows everything, with the project.
	entries := admin.must("GET", "/api/audit", nil, 200)["entries"].([]any)
	found := false
	for _, e := range entries {
		m := e.(map[string]any)
		if m["project"] == "Branch Store" && m["user"] == "maya" {
			found = true
		}
	}
	if !found {
		t.Fatal("admin log should show what the manager did")
	}
}

func TestPermissionsAndApprovals(t *testing.T) {
	_, base, admin, loc := setup(t)
	id := admin.must("POST", admin.p("/items"), map[string]any{"name": "Bolts", "cost": 1, "opening_qty": 100, "opening_location_id": loc}, 200)["result"].(map[string]any)["id"].(float64)

	viewer := addMember(t, admin, base, "vic", Member{Perms: Perms{"items.view": Allow}})
	viewer.must("POST", viewer.p("/stock/issue"), map[string]any{"item_id": id, "location_id": loc, "qty": 1}, 403)
	viewer.must("GET", viewer.p("/members"), nil, 403)
	viewer.must("GET", "/api/users", nil, 403)
	if viewer.must("GET", viewer.p("/items"), nil, 200)["items"].([]any)[0].(map[string]any)["cost"] != nil {
		t.Fatal("cost must be hidden without costs.view")
	}

	staff := addMember(t, admin, base, "sam", Member{Perms: Perms{"items.view": Allow, "items.edit": Allow, "stock.issue": Allow, "stock.adjust": Request, "items.delete": Request}})
	staff.must("POST", staff.p("/stock/issue"), map[string]any{"item_id": id, "location_id": loc, "qty": 10}, 200)
	rid := num(staff.must("POST", staff.p("/stock/adjust"), map[string]any{"item_id": id, "location_id": loc, "counted": 50}, 202)["request_id"])
	if q := qtyOf(t, admin, id); q != 90 {
		t.Fatalf("pending request changed stock: %v", q)
	}
	staff.must("POST", staff.p("/stock/adjust"), map[string]any{"item_id": id, "location_id": loc, "counted": -1}, 400)
	staff.must("POST", staff.p(fmt.Sprintf("/requests/%d/approve", rid)), nil, 403)
	admin.must("POST", admin.p(fmt.Sprintf("/requests/%d/approve", rid)), nil, 200)
	if q := qtyOf(t, admin, id); q != 50 {
		t.Fatalf("approved count not applied: %v", q)
	}
	admin.must("POST", admin.p(fmt.Sprintf("/requests/%d/approve", rid)), nil, 400)

	// Editing without seeing the cost must not wipe the cost.
	staff.must("PUT", staff.p(fmt.Sprintf("/items/%d", int(id))), map[string]any{"name": "Bolts M10"}, 200)
	it := admin.must("GET", admin.p(fmt.Sprintf("/items/%d", int(id))), nil, 200)["item"].(map[string]any)
	if it["cost"].(float64) != 1 || it["name"] != "Bolts M10" {
		t.Fatalf("hidden cost was overwritten: %v", it["cost"])
	}

	rid2 := num(staff.must("DELETE", staff.p(fmt.Sprintf("/items/%d", int(id))), nil, 202)["request_id"])
	admin.must("POST", admin.p(fmt.Sprintf("/requests/%d/reject", rid2)), map[string]string{"note": "we still sell these"}, 200)
	if admin.must("GET", admin.p("/items"), nil, 200)["total"].(float64) != 1 {
		t.Fatal("rejected delete removed the item")
	}

	sid := uid(t, staff)
	admin.must("PUT", fmt.Sprintf("/api/users/%d", sid), map[string]any{"active": false}, 200)
	staff.must("GET", "/api/me", nil, 401)
}

func TestVisibility(t *testing.T) {
	_, base, admin, loc := setup(t)
	shop := num(admin.must("POST", admin.p("/locations"), map[string]any{"name": "Shop"}, 200)["id"])
	dept := num(admin.must("POST", admin.p("/locations"), map[string]any{"name": "Counter", "parent_id": shop}, 200)["id"])
	laptops := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Laptops", "kind": "asset",
		"fields": []map[string]string{{"label": "RAM"}, {"label": "IP Address"}}}, 200)["id"])
	servers := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Servers", "kind": "asset"}, 200)["id"])

	emp := addMember(t, admin, base, "erin", Member{Perms: Perms{"items.view": Allow, "tickets.create": Allow}, OwnOnly: true, Hidden: []string{"serial", "ip_address"}})
	erin := uid(t, emp)
	mine := admin.must("POST", admin.p("/items"), map[string]any{"category_id": laptops, "sku": "LT-1", "brand": "Dell", "model": "Latitude 5440", "serial": "SN1",
		"assigned_user_id": erin, "status": "deployed", "custom": map[string]string{"ram": "16 GB", "ip_address": "10.0.0.5"}, "opening_location_id": dept}, 200)["result"].(map[string]any)["id"].(float64)
	admin.must("POST", admin.p("/items"), map[string]any{"category_id": laptops, "sku": "LT-2", "brand": "HP", "model": "ProBook", "opening_location_id": loc}, 200)
	admin.must("POST", admin.p("/items"), map[string]any{"category_id": servers, "sku": "SV-1", "brand": "Dell", "model": "R740", "opening_location_id": loc}, 200)

	// Own-only: Erin sees just her laptop, without the serial or IP.
	list := emp.must("GET", emp.p("/items"), nil, 200)
	if list["total"].(float64) != 1 {
		t.Fatalf("own-only should see 1 item, got %v", list["total"])
	}
	it := list["items"].([]any)[0].(map[string]any)
	if it["serial"] != "" || it["custom"].(map[string]any)["ip_address"] != nil || it["custom"].(map[string]any)["ram"] != "16 GB" {
		t.Fatalf("hidden fields leaked: %v", it)
	}
	if it["name"] != "Dell Latitude 5440" || it["location"] != "Shop › Counter" {
		t.Fatalf("asset name/location: %v %v", it["name"], it["location"])
	}
	emp.must("GET", emp.p("/items/lookup?code=SV-1"), nil, 404)
	// She can report a fault on her own laptop, which marks it not working.
	emp.must("POST", emp.p("/tickets"), map[string]any{"item_id": mine, "description": "Keyboard dead"}, 200)
	got := admin.must("GET", admin.p(fmt.Sprintf("/items/%d", int(mine))), nil, 200)
	if got["item"].(map[string]any)["condition"] != "not_working" || len(got["tickets"].([]any)) != 1 {
		t.Fatalf("fault report didn't update the asset: %v", got["item"].(map[string]any)["condition"])
	}

	// Category limit: sees laptops, not servers.
	lt := addMember(t, admin, base, "leo", Member{Perms: Perms{"items.view": Allow}, Categories: []int64{laptops}})
	if lt.must("GET", lt.p("/items"), nil, 200)["total"].(float64) != 2 {
		t.Fatal("category-limited user should see 2 laptops")
	}
	// Site limit includes its departments.
	sh := addMember(t, admin, base, "sia", Member{Perms: Perms{"items.view": Allow, "stock.transfer": Allow}, Locations: []int64{shop}})
	if sh.must("GET", sh.p("/items?location="+fmt.Sprint(shop)), nil, 200)["total"].(float64) != 1 {
		t.Fatal("site filter should include its departments")
	}
	sh.must("POST", sh.p("/stock/transfer"), map[string]any{"item_id": mine, "to_location_id": loc}, 403)
}

func TestAssetsTicketsAndInvoices(t *testing.T) {
	_, _, admin, loc := setup(t)
	cat := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Monitors", "kind": "asset"}, 200)["id"])
	mon := admin.must("POST", admin.p("/items"), map[string]any{"category_id": cat, "brand": "Dell", "model": "P2422H", "opening_location_id": loc}, 200)["result"].(map[string]any)["id"].(float64)
	admin.must("POST", admin.p("/stock/issue"), map[string]any{"item_id": mon, "location_id": loc, "qty": 1}, 400) // assets aren't counted
	admin.must("POST", admin.p(fmt.Sprintf("/items/%d/assign", int(mon))), map[string]any{"assigned_to": "Sohail", "status": "deployed"}, 200)
	it := admin.must("GET", admin.p(fmt.Sprintf("/items/%d", int(mon))), nil, 200)["item"].(map[string]any)
	if it["assigned_to"] != "Sohail" || it["status"] != "deployed" {
		t.Fatalf("assign: %v", it)
	}
	tk := num(admin.must("POST", admin.p("/tickets"), map[string]any{"item_id": mon, "description": "Flickers"}, 200)["id"])
	admin.must("PUT", admin.p(fmt.Sprintf("/tickets/%d", tk)), map[string]any{"status": "in_progress", "vendor": "FixIt"}, 200)
	if admin.must("GET", admin.p(fmt.Sprintf("/items/%d", int(mon))), nil, 200)["item"].(map[string]any)["status"] != "repair" {
		t.Fatal("in-progress ticket should mark the asset under repair")
	}
	admin.must("PUT", admin.p(fmt.Sprintf("/tickets/%d", tk)), map[string]any{"status": "resolved", "cost": 25}, 200)
	it = admin.must("GET", admin.p(fmt.Sprintf("/items/%d", int(mon))), nil, 200)["item"].(map[string]any)
	if it["condition"] != "working" || it["status"] != "in_stock" {
		t.Fatalf("resolved ticket should make it working again: %v %v", it["condition"], it["status"])
	}

	// A supplier bill brings stock in and sets the cost; a sales invoice takes it out; voiding puts it back.
	toner := admin.must("POST", admin.p("/items"), map[string]any{"name": "Toner 85A"}, 200)["result"].(map[string]any)["id"].(float64)
	sup := num(admin.must("POST", admin.p("/contacts"), map[string]any{"name": "Paper Co", "kind": "supplier"}, 200)["id"])
	bill := num(admin.must("POST", admin.p("/invoices"), map[string]any{"kind": "purchase", "contact_id": sup, "location_id": loc,
		"lines": []map[string]any{{"item_id": toner, "qty": 10, "unit_price": 30}}}, 200)["id"])
	admin.must("POST", admin.p(fmt.Sprintf("/invoices/%d/issue", bill)), nil, 200)
	if q := qtyOf(t, admin, toner); q != 10 {
		t.Fatalf("bill should add 10: %v", q)
	}
	cust := num(admin.must("POST", admin.p("/contacts"), map[string]any{"name": "Ali Traders"}, 200)["id"])
	inv := num(admin.must("POST", admin.p("/invoices"), map[string]any{"kind": "sale", "contact_id": cust, "location_id": loc, "tax_rate": 10, "discount": 5,
		"lines": []map[string]any{{"item_id": toner, "qty": 4, "unit_price": 50}, {"description": "Installation", "qty": 1, "unit_price": 20}}}, 200)["id"])
	admin.must("POST", admin.p(fmt.Sprintf("/invoices/%d/issue", inv)), nil, 200)
	got := admin.must("GET", admin.p(fmt.Sprintf("/invoices/%d", inv)), nil, 200)["invoice"].(map[string]any)
	if got["number"] != "INV-0001" || got["total"].(float64) != 236.5 { // (200+20-5)*1.1
		t.Fatalf("invoice: %v %v", got["number"], got["total"])
	}
	if q := qtyOf(t, admin, toner); q != 6 {
		t.Fatalf("sale should leave 6: %v", q)
	}
	admin.must("PUT", admin.p(fmt.Sprintf("/invoices/%d", inv)), map[string]any{"lines": []map[string]any{}}, 400) // issued can't be edited
	admin.must("POST", admin.p(fmt.Sprintf("/invoices/%d/void", inv)), nil, 200)
	if q := qtyOf(t, admin, toner); q != 10 {
		t.Fatalf("void should put stock back: %v", q)
	}
}

func TestImportWorkbook(t *testing.T) {
	_, base, admin, _ := setup(t)
	// A register laid out like a typical IT inventory: title row, group row, then headers.
	f := excelize.NewFile()
	f.SetSheetName("Sheet1", "Laptops")
	rows := [][]any{
		{"LAPTOPS INVENTORY"},
		{"IDENTIFICATION", "", "", "", "", "", "STATUS"},
		{"Asset ID", "Site", "Location / Department", "Brand", "Model", "Serial No.", "Stock Status", "Working Condition", "Fault Description", "Days Since Fault", "RAM", "Purchase Date", "Assigned To / Used By"},
		{"IT000345", "Head Office", "Procurement", "HP", "HP Pro Book 450 G9", "5CD2391XQV", "Deployed", "Working", "", "", "8GB DDR4", "23-Nov-2026", "Sohail Ayub"},
		{"IT000052", "Head Office", "IT Spinning", "Dell", "Dell Latitude 3510", "8L7LZ93", "Under Repair", "Not Working", "Hinge broken", "8", "4GB", "", ""},
		{"", "", "", "", "", "", "", "Working"}, // leftover template row
	}
	for i, r := range rows {
		f.SetSheetRow("Laptops", fmt.Sprintf("A%d", i+1), &r)
	}
	f.NewSheet("Monitors")
	mrows := [][]any{{"Asset ID", "Site", "Location / Department", "Brand", "Model", "Stock Status", "Working Condition", "Screen Size (inch)"},
		{"", "North Branch", "Warehouse", "Dell", "Dell LCD", "In Stock", "Not Working", "22"}, {"", "North Branch", "Warehouse", "Dell", "Dell LCD", "In Stock", "Working", "17"}}
	for i, r := range mrows {
		f.SetSheetRow("Monitors", fmt.Sprintf("A%d", i+1), &r)
	}
	var xb bytes.Buffer
	f.Write(&xb)

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "inventory.xlsx")
	fw.Write(xb.Bytes())
	mw.Close()
	req, _ := http.NewRequest("POST", base+admin.p("/import/preview"), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Stockroom", "1")
	res, err := admin.hc.Do(req)
	if err != nil || res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("preview: %v %v %s", err, res.StatusCode, b)
	}
	var prev struct{ Sheets []sheetPreview }
	json.NewDecoder(res.Body).Decode(&prev)
	if len(prev.Sheets) != 2 || len(prev.Sheets[0].Rows) != 2 || prev.Sheets[0].Kind != "asset" {
		t.Fatalf("preview sheets: %+v", prev.Sheets)
	}
	lp := prev.Sheets[0]
	want := map[string]string{"Asset ID": "sku", "Site": "site", "Location / Department": "location", "Serial No.": "serial", "Stock Status": "status",
		"Working Condition": "condition", "Assigned To / Used By": "assigned_to", "Days Since Fault": "", "RAM": "custom"}
	for i, h := range lp.Headers {
		if w, ok := want[h]; ok && lp.Mapping[i] != w {
			t.Errorf("%s mapped to %q, want %q", h, lp.Mapping[i], w)
		}
	}

	// Build the import the way the browser does.
	toRows := func(p sheetPreview) []map[string]any {
		var out []map[string]any
		for _, r := range p.Rows {
			o := map[string]any{}
			custom := map[string]string{}
			for i, m := range p.Mapping {
				switch m {
				case "":
				case "custom":
					custom[p.Headers[i]] = r[i]
				default:
					o[m] = r[i]
				}
			}
			o["custom"] = custom
			out = append(out, o)
		}
		return out
	}
	body := map[string]any{"update_existing": true, "file_name": "inventory.xlsx", "sheets": []map[string]any{
		{"category": "Laptops", "kind": "asset", "rows": toRows(prev.Sheets[0])},
		{"category": "Monitors", "kind": "asset", "rows": toRows(prev.Sheets[1])},
	}}
	r := admin.must("POST", admin.p("/import"), body, 200)["result"].(map[string]any)
	if r["created"].(float64) != 4 {
		t.Fatalf("import result: %v", r)
	}
	// Re-import updates by Asset ID instead of duplicating.
	admin.must("POST", admin.p("/import"), body, 200)
	if n := admin.must("GET", admin.p("/items?limit=1"), nil, 200)["total"].(float64); n != 4 {
		t.Fatalf("re-import should update, not add: %v items", n)
	}
	list := admin.must("GET", admin.p("/items?q=IT000052"), nil, 200)
	if list["total"].(float64) != 1 {
		t.Fatalf("re-import duplicated: %v", list["total"])
	}
	it := list["items"].([]any)[0].(map[string]any)
	if it["status"] != "repair" || it["condition"] != "not_working" || it["fault"] != "Hinge broken" || it["location"] != "Head Office › IT Spinning" || it["custom"].(map[string]any)["ram"] != "4GB" {
		t.Fatalf("imported asset: %v", it)
	}
	lt := admin.must("GET", admin.p("/items?q=IT000345"), nil, 200)["items"].([]any)[0].(map[string]any)
	if lt["purchase_date"] != "2026-11-23" || lt["assigned_to"] != "Sohail Ayub" {
		t.Fatalf("dates/assignee: %v %v", lt["purchase_date"], lt["assigned_to"])
	}

	// Export gives one sheet per asset category.
	req, _ = http.NewRequest("GET", base+admin.p("/export/items.xlsx"), nil)
	res, _ = admin.hc.Do(req)
	xf, err := excelize.OpenReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if sl := xf.GetSheetList(); len(sl) != 2 || sl[0] != "Laptops" {
		t.Fatalf("export sheets: %v", sl)
	}
}

func TestMigrateFromV1(t *testing.T) {
	if os.Getenv("STOCKROOM_TEST_MYSQL") != "" {
		t.Skip("SQLite-only")
	}
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old.Exec(migrations[0])
	old.Exec(`PRAGMA user_version=1`)
	old.Exec(`INSERT INTO settings VALUES('company','Old Co'),('currency','PKR')`)
	old.Exec(`INSERT INTO users(id,username,name,password_hash,is_owner,created_at) VALUES(1,'boss','Boss','x',1,'t'),(2,'sam','Sam','x',0,'t')`)
	old.Exec(`UPDATE users SET perms='{"items.view":"allow"}' WHERE id=2`)
	old.Exec(`INSERT INTO categories(id,name) VALUES(1,'Safety')`)
	old.Exec(`INSERT INTO locations(id,name) VALUES(1,'Main')`)
	old.Exec(`INSERT INTO items(id,sku,name,category_id,created_at,updated_at) VALUES(1,'G1','Gloves',1,'t','t')`)
	old.Exec(`INSERT INTO stock VALUES(1,1,12)`)
	old.Exec(`INSERT INTO movements(item_id,type,to_location,qty,created_at) VALUES(1,'receive',1,12,'t')`)
	old.Close()

	db, err := OpenDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var name, cur string
	db.QueryRow(`SELECT name, currency FROM projects WHERE id=1`).Scan(&name, &cur)
	var cat, pid int64
	db.QueryRow(`SELECT category_id, project_id FROM items WHERE id=1`).Scan(&cat, &pid)
	var qty float64
	db.QueryRow(`SELECT qty FROM stock WHERE item_id=1`).Scan(&qty)
	var perms string
	db.QueryRow(`SELECT perms FROM project_members WHERE user_id=2 AND project_id=1`).Scan(&perms)
	if name != "Old Co" || cur != "PKR" || cat != 1 || pid != 1 || qty != 12 || perms != `{"items.view":"allow"}` {
		t.Fatalf("migration lost data: %q %q cat=%d pid=%d qty=%v perms=%q", name, cur, cat, pid, qty, perms)
	}
}

func TestParseHelpers(t *testing.T) {
	for in, want := range map[string]float64{"12": 12, "$1,200.50": 1200.5, "(5)": -5, "3 pcs": 3, " 0.25 ": 0.25} {
		got, ok, err := parseNum(in)
		if err != nil || !ok || got != want {
			t.Errorf("parseNum(%q) = %v %v %v", in, got, ok, err)
		}
	}
	if _, _, err := parseNum("abc"); err == nil {
		t.Error("abc should fail")
	}
	for in, want := range map[string]string{"24-Nov-2026": "2026-11-24", "11-23-26": "2026-11-23", "2026-01-05": "2026-01-05", "46000": "2025-12-09", "soon": "soon"} {
		if got := normDate(in); got != want {
			t.Errorf("normDate(%q) = %q want %q", in, got, want)
		}
	}
}

func TestCopyData(t *testing.T) {
	s, _, admin, loc := setup(t)
	cat := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Routers", "kind": "asset", "fields": []map[string]string{{"label": "IP Address"}}}, 200)["id"])
	admin.must("POST", admin.p("/items"), map[string]any{"category_id": cat, "sku": "R-1", "brand": "TP-Link", "model": "Archer", "custom": map[string]string{"ip_address": "10.0.0.1"}, "condition": "not_working", "opening_location_id": loc}, 200)
	dept := num(admin.must("POST", admin.p("/locations"), map[string]any{"name": "Racks", "parent_id": loc}, 200)["id"])
	_ = dept
	out, err := OpenDB(filepath.Join(t.TempDir(), "copy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := CopyData(s.DB, out); err != nil {
		t.Fatal(err)
	}
	var name, cond, custom string
	out.QueryRow(`SELECT name, condition, custom FROM items WHERE sku='R-1'`).Scan(&name, &cond, &custom)
	var users, locs int
	out.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&users)
	out.QueryRow(`SELECT COUNT(*) FROM locations WHERE parent_id IS NOT NULL`).Scan(&locs)
	if name != "TP-Link Archer" || cond != "not_working" || !strings.Contains(custom, "10.0.0.1") || users != 1 || locs != 1 {
		t.Fatalf("copy lost data: %q %q %q users=%d depts=%d", name, cond, custom, users, locs)
	}
	if err := CopyData(s.DB, out); err == nil {
		t.Fatal("copying into a database with data should be refused")
	}
	// And back the other way, into a new database of the kind under test (SQLite, or MySQL when set).
	back := openTestDB(t)
	if err := CopyData(out, back); err != nil {
		t.Fatal(err)
	}
	var cond2 string
	back.QueryRow(`SELECT condition FROM items WHERE sku='R-1'`).Scan(&cond2)
	var nextID int64
	back.Exec(`INSERT INTO audit(action,created_at) VALUES('x','t')`)
	back.QueryRow(`SELECT MAX(id) FROM audit`).Scan(&nextID)
	if cond2 != "not_working" || nextID < 2 {
		t.Fatalf("copy back: condition %q, next audit id %d", cond2, nextID)
	}
}

func TestResetPassword(t *testing.T) {
	s, url, admin, _ := setup(t)
	_ = admin
	pw, err := ResetPassword(s.DB, "Olivia")
	if err != nil {
		t.Fatal(err)
	}
	c := newClient(t, url)
	c.must("POST", "/api/login", map[string]any{"username": "olivia", "password": pw}, 200)
	res := c.must("GET", "/api/me", nil, 200)
	if !strings.Contains(fmt.Sprint(res), "must_change_password:true") {
		t.Fatalf("should have to change the password: %v", res)
	}
	if _, err := ResetPassword(s.DB, "nobody"); err == nil {
		t.Fatal("unknown user should fail")
	}
}

func TestMySQLAddress(t *testing.T) {
	cfg, err := mysqlConfig("mysql://stock:p%40ss%3Aw%2Frd%23@db.local/inv?tls=skip-verify")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.User != "stock" || cfg.Passwd != "p@ss:w/rd#" || cfg.Addr != "db.local:3306" || cfg.DBName != "inv" || cfg.TLSConfig != "skip-verify" {
		t.Fatalf("%+v", cfg)
	}
	if _, err := mysqlConfig("mysql://stock@db.local"); err == nil {
		t.Fatal("a missing database name should be refused")
	}
	got := toMySQL(`INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`)
	if got != "INSERT INTO settings(`key`,value) VALUES(?,?) ON DUPLICATE KEY UPDATE value=VALUES(value)" {
		t.Fatal(got)
	}
}
