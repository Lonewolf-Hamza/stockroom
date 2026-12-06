package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"testing/fstest"
)

type client struct {
	t    *testing.T
	base string
	hc   *http.Client
}

func newServer(t *testing.T) (*Server, string) {
	t.Helper()
	db, err := OpenDB(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := &Server{DB: db, Version: "test", SetupToken: "setup-secret",
		Static: fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}}}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return s, ts.URL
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

// setup creates the Owner, a location and returns the Owner's client and the location ID.
func setup(t *testing.T) (*Server, string, *client, int64) {
	s, base := newServer(t)
	owner := newClient(t, base)
	owner.must("POST", "/api/setup", map[string]string{"token": "wrong", "name": "Olivia", "username": "olivia", "password": "password123"}, 403)
	owner.must("POST", "/api/setup", map[string]string{"token": "setup-secret", "company": "Acme", "name": "Olivia", "username": "olivia", "password": "password123"}, 200)
	// Setup can't run twice.
	s.SetupToken = "again"
	newClient(t, base).must("POST", "/api/setup", map[string]string{"token": "again", "name": "Mallory", "username": "mallory", "password": "password123"}, 403)
	meta := owner.must("GET", "/api/meta", nil, 200)
	loc := int64(meta["locations"].([]any)[0].(map[string]any)["id"].(float64))
	return s, base, owner, loc
}

func addUser(t *testing.T, owner *client, base, username string, perms Perms, locs []int64) *client {
	owner.must("POST", "/api/users", map[string]any{"username": username, "name": username, "password": "password123", "perms": perms, "locations": locs}, 200)
	c := newClient(t, base)
	c.must("POST", "/api/login", map[string]string{"username": username, "password": "password123"}, 200)
	return c
}

func qtyOf(t *testing.T, c *client, item float64) float64 {
	out := c.must("GET", fmt.Sprintf("/api/items/%d", int(item)), nil, 200)
	return out["item"].(map[string]any)["qty"].(float64)
}

func TestOwnerFlowAndStockRules(t *testing.T) {
	_, _, owner, loc := setup(t)

	// Requests without the custom header are refused (cross-site protection).
	req, _ := http.NewRequest("POST", owner.base+"/api/items", bytes.NewReader([]byte(`{"name":"x"}`)))
	res, _ := owner.hc.Do(req)
	if res.StatusCode != 403 {
		t.Fatalf("missing header: got %d", res.StatusCode)
	}

	out := owner.must("POST", "/api/items", map[string]any{"name": "Gloves", "sku": "GLV", "unit": "box", "cost": 4, "reorder_level": 10, "opening_qty": 25, "opening_location_id": loc}, 200)
	id := out["result"].(map[string]any)["id"].(float64)
	if q := qtyOf(t, owner, id); q != 25 {
		t.Fatalf("opening qty: %v", q)
	}
	owner.must("POST", "/api/items", map[string]any{"name": "Other", "sku": "glv"}, 400) // SKU must be unique, any case

	owner.must("POST", "/api/stock/receive", map[string]any{"item_id": id, "location_id": loc, "qty": 5}, 200)
	owner.must("POST", "/api/stock/issue", map[string]any{"item_id": id, "location_id": loc, "qty": 100}, 400) // not enough
	owner.must("POST", "/api/stock/issue", map[string]any{"item_id": id, "location_id": loc, "qty": 22}, 200)
	if q := qtyOf(t, owner, id); q != 8 {
		t.Fatalf("after issue: %v", q)
	}
	dash := owner.must("GET", "/api/dashboard", nil, 200)
	if dash["low_count"].(float64) != 1 {
		t.Fatalf("low stock should be flagged: %v", dash["low_count"])
	}

	// Transfer to a second location, then count.
	l2 := owner.must("POST", "/api/locations", map[string]string{"name": "Van"}, 200)["id"].(float64)
	owner.must("POST", "/api/stock/transfer", map[string]any{"item_id": id, "from_location_id": loc, "to_location_id": l2, "qty": 3}, 200)
	owner.must("POST", "/api/stock/adjust", map[string]any{"item_id": id, "location_id": l2, "counted": 2, "note": "one damaged"}, 200)
	if q := qtyOf(t, owner, id); q != 7 {
		t.Fatalf("after transfer+count: %v", q)
	}

	// Delete hides the item; the Owner can restore it.
	owner.must("DELETE", fmt.Sprintf("/api/items/%d", int(id)), nil, 200)
	list := owner.must("GET", "/api/items", nil, 200)
	if list["total"].(float64) != 0 {
		t.Fatal("deleted item still listed")
	}
	owner.must("POST", fmt.Sprintf("/api/items/%d/restore", int(id)), nil, 200)
}

func TestPermissionsAndApprovals(t *testing.T) {
	_, base, owner, loc := setup(t)
	id := owner.must("POST", "/api/items", map[string]any{"name": "Bolts", "cost": 1, "opening_qty": 100, "opening_location_id": loc}, 200)["result"].(map[string]any)["id"].(float64)

	viewer := addUser(t, owner, base, "vic", Perms{"items.view": Allow}, nil)
	viewer.must("GET", "/api/items", nil, 200)
	viewer.must("POST", "/api/stock/issue", map[string]any{"item_id": id, "location_id": loc, "qty": 1}, 403)
	viewer.must("GET", "/api/users", nil, 403) // only the Owner manages people
	items := viewer.must("GET", "/api/items", nil, 200)["items"].([]any)
	if items[0].(map[string]any)["cost"] != nil {
		t.Fatal("viewer without costs.view must not see cost")
	}

	staff := addUser(t, owner, base, "sam", Perms{"items.view": Allow, "stock.issue": Allow, "stock.adjust": Request, "items.delete": Request}, nil)
	staff.must("POST", "/api/stock/issue", map[string]any{"item_id": id, "location_id": loc, "qty": 10}, 200)

	// A correction needs approval: nothing changes until the Owner approves.
	out := staff.must("POST", "/api/stock/adjust", map[string]any{"item_id": id, "location_id": loc, "counted": 50}, 202)
	rid := int(out["request_id"].(float64))
	if q := qtyOf(t, owner, id); q != 90 {
		t.Fatalf("pending request changed stock: %v", q)
	}
	// An invalid request is refused up front, not filed.
	staff.must("POST", "/api/stock/adjust", map[string]any{"item_id": id, "location_id": loc, "counted": -1}, 400)
	staff.must("POST", fmt.Sprintf("/api/requests/%d/approve", rid), nil, 403) // staff can't approve
	owner.must("POST", fmt.Sprintf("/api/requests/%d/approve", rid), nil, 200)
	if q := qtyOf(t, owner, id); q != 50 {
		t.Fatalf("approved count not applied: %v", q)
	}
	owner.must("POST", fmt.Sprintf("/api/requests/%d/approve", rid), nil, 400) // only once

	// Rejected delete leaves the item alone.
	rid2 := int(staff.must("DELETE", fmt.Sprintf("/api/items/%d", int(id)), nil, 202)["request_id"].(float64))
	owner.must("POST", fmt.Sprintf("/api/requests/%d/reject", rid2), map[string]string{"note": "we still sell these"}, 200)
	if owner.must("GET", "/api/items", nil, 200)["total"].(float64) != 1 {
		t.Fatal("rejected delete removed the item")
	}
	mine := staff.must("GET", "/api/requests", nil, 200)["requests"].([]any)
	if len(mine) != 2 {
		t.Fatalf("staff should see their 2 requests, got %d", len(mine))
	}

	// Switching someone off signs them out.
	var sid float64
	for _, u := range owner.must("GET", "/api/users", nil, 200)["users"].([]any) {
		if u.(map[string]any)["username"] == "sam" {
			sid = u.(map[string]any)["id"].(float64)
		}
	}
	owner.must("PUT", fmt.Sprintf("/api/users/%d", int(sid)), map[string]any{"active": false, "perms": Perms{}}, 200)
	staff.must("GET", "/api/me", nil, 401)
}

func TestLocationRestriction(t *testing.T) {
	_, base, owner, loc := setup(t)
	shop := int64(owner.must("POST", "/api/locations", map[string]string{"name": "Shop"}, 200)["id"].(float64))
	id := owner.must("POST", "/api/items", map[string]any{"name": "Cable", "opening_qty": 10, "opening_location_id": loc}, 200)["result"].(map[string]any)["id"].(float64)
	owner.must("POST", "/api/stock/transfer", map[string]any{"item_id": id, "from_location_id": loc, "to_location_id": shop, "qty": 4}, 200)

	clerk := addUser(t, owner, base, "cleo", Perms{"items.view": Allow, "stock.issue": Allow}, []int64{shop})
	if q := qtyOf(t, clerk, id); q != 4 {
		t.Fatalf("clerk should only see Shop stock: %v", q)
	}
	clerk.must("POST", "/api/stock/issue", map[string]any{"item_id": id, "location_id": loc, "qty": 1}, 403)
	clerk.must("POST", "/api/stock/issue", map[string]any{"item_id": id, "location_id": shop, "qty": 1}, 200)
}

func TestImportFromSpreadsheet(t *testing.T) {
	_, base, owner, _ := setup(t)

	// Preview a CSV the way people export it from Excel.
	csv := "Product Code;Product Name;Qty on hand;Warehouse;Unit Cost;Colour\nA-1;Red paint;12;Store B;$1,250.00;Red\nA-2;Blue paint;;Store B;3;Blue\n;;;;;\n"
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "stock.csv")
	fw.Write([]byte(csv))
	mw.Close()
	req, _ := http.NewRequest("POST", base+"/api/import/preview", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Stockroom", "1")
	res, err := owner.hc.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("preview: %v %v", err, res.StatusCode)
	}
	var prev struct {
		Headers []string
		Rows    [][]string
		Mapping []string
	}
	json.NewDecoder(res.Body).Decode(&prev)
	if len(prev.Rows) != 2 || prev.Mapping[0] != "sku" || prev.Mapping[1] != "name" || prev.Mapping[2] != "qty" || prev.Mapping[3] != "location" || prev.Mapping[4] != "cost" {
		t.Fatalf("bad preview: %+v", prev)
	}

	rows := []ImportRow{
		{SKU: "A-1", Name: "Red paint", Qty: "12", Location: "Store B", Cost: "$1,250.00", Category: "Paint", Custom: map[string]string{"Colour": "Red"}},
		{SKU: "A-2", Name: "Blue paint", Location: "Store B", Cost: "3"},
	}
	out := owner.must("POST", "/api/import", map[string]any{"rows": rows, "update_existing": true}, 200)
	r := out["result"].(map[string]any)
	if r["created"].(float64) != 2 || r["stock_set"].(float64) != 1 {
		t.Fatalf("import result: %v", r)
	}
	// Importing again updates instead of duplicating, and sets stock to the sheet's number.
	rows[0].Qty = "7"
	owner.must("POST", "/api/import", map[string]any{"rows": rows, "update_existing": true}, 200)
	list := owner.must("GET", "/api/items?q=paint", nil, 200)
	if list["total"].(float64) != 2 {
		t.Fatalf("duplicate items after re-import: %v", list["total"])
	}
	for _, it := range list["items"].([]any) {
		m := it.(map[string]any)
		if m["sku"] == "A-1" && (m["qty"].(float64) != 7 || m["cost"].(float64) != 1250 || m["custom"].(map[string]any)["colour"] != "Red") {
			t.Fatalf("re-import values wrong: %v", m)
		}
	}
	owner.must("POST", "/api/import", map[string]any{"rows": []ImportRow{{Name: "Bad", Qty: "lots"}}}, 400)

	// Export works and is an xlsx file.
	req, _ = http.NewRequest("GET", base+"/api/export/items.xlsx", nil)
	res, _ = owner.hc.Do(req)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !bytes.HasPrefix(body, []byte("PK")) {
		t.Fatalf("export: %d", res.StatusCode)
	}
}

func TestParseNum(t *testing.T) {
	for in, want := range map[string]float64{"12": 12, "$1,200.50": 1200.5, "(5)": -5, "3 pcs": 3, " 0.25 ": 0.25} {
		got, ok, err := parseNum(in)
		if err != nil || !ok || got != want {
			t.Errorf("parseNum(%q) = %v %v %v", in, got, ok, err)
		}
	}
	if _, _, err := parseNum("abc"); err == nil {
		t.Error("abc should fail")
	}
}
