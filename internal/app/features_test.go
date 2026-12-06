package app

import (
	"fmt"
	"strings"
	"testing"
)

func saveProject(c *client, extra map[string]any, want int) map[string]any {
	body := map[string]any{"name": "Acme", "currency": "USD"}
	for k, v := range extra {
		body[k] = v
	}
	return c.must("PUT", c.p("/project"), body, want)
}

func getProject(c *client) map[string]any {
	return c.must("GET", c.p("/project"), nil, 200)["project"].(map[string]any)
}

func TestFeatureSwitches(t *testing.T) {
	_, base, admin, loc := setup(t)

	p := getProject(admin)
	if len(p["features_off"].([]any)) != 0 {
		t.Fatalf("nothing should start switched off: %v", p["features_off"])
	}
	admin.must("GET", admin.p("/invoices"), nil, 200)
	admin.must("GET", admin.p("/tickets"), nil, 200)

	// Saving other settings without features_off keeps what's there.
	saveProject(admin, map[string]any{"features_off": []string{"invoices", "faults", "nonsense"}}, 200)
	saveProject(admin, nil, 200)
	if got := fmt.Sprint(getProject(admin)["features_off"]); got != "[invoices faults]" {
		t.Fatalf("features_off: %s", got)
	}

	// Off for everyone, the Admin included.
	admin.must("GET", admin.p("/invoices"), nil, 403)
	admin.must("POST", admin.p("/invoices"), map[string]any{"kind": "sale"}, 403)
	admin.must("GET", admin.p("/contacts"), nil, 403)
	admin.must("GET", admin.p("/tickets"), nil, 403)
	staff := addMember(t, admin, base, "sam", Member{Perms: Perms{"items.view": Allow, "sales.view": Allow, "tickets.create": Allow}})
	staff.must("GET", staff.p("/invoices"), nil, 403)
	staff.must("POST", staff.p("/tickets"), map[string]any{"description": "x"}, 403)
	// A member can't change the switches.
	staff.must("PUT", staff.p("/project"), map[string]any{"name": "Acme", "features_off": []string{}}, 403)

	// The rest still works.
	admin.must("POST", admin.p("/items"), map[string]any{"name": "Gloves", "opening_qty": 5, "opening_location_id": loc}, 200)

	// Switched back on, it's all there again.
	saveProject(admin, map[string]any{"features_off": []string{}}, 200)
	admin.must("GET", admin.p("/invoices"), nil, 200)
	staff.must("GET", staff.p("/tickets"), nil, 200)

	// The change is in the activity log.
	entries := admin.must("GET", admin.p("/audit"), nil, 200)["entries"].([]any)
	found := false
	for _, e := range entries {
		if strings.Contains(e.(map[string]any)["details"].(string), "switched off Invoices & bills") {
			found = true
		}
	}
	if !found {
		t.Fatal("switching off should be logged")
	}
}

func TestLocationsSwitchedOff(t *testing.T) {
	_, base, admin, loc := setup(t)
	other := num(admin.must("POST", admin.p("/locations"), map[string]any{"name": "Branch"}, 200)["id"])
	item := num(admin.must("POST", admin.p("/items"), map[string]any{"name": "Toner", "opening_qty": 10, "opening_location_id": loc}, 200)["result"].(map[string]any)["id"])
	admin.must("POST", admin.p("/stock/transfer"), map[string]any{"item_id": item, "from_location_id": loc, "to_location_id": other, "qty": 4}, 200)

	// Stock is in two places: switching off would lose track of it.
	out := saveProject(admin, map[string]any{"features_off": []string{"locations"}}, 400)
	if !strings.Contains(fmt.Sprint(out["error"]), "2 different locations") {
		t.Fatalf("expected a clear reason: %v", out)
	}
	admin.must("POST", admin.p("/stock/transfer"), map[string]any{"item_id": item, "from_location_id": other, "to_location_id": loc, "qty": 4}, 200)

	// A member limited to the branch.
	staff := addMember(t, admin, base, "sam", Member{Perms: Perms{"items.view": Allow, "stock.receive": Allow, "stock.issue": Allow}, Locations: []int64{other}})
	staff.must("POST", staff.p("/stock/issue"), map[string]any{"item_id": item, "location_id": loc, "qty": 1}, 403)

	saveProject(admin, map[string]any{"features_off": []string{"locations"}}, 200)

	// No location needed any more: everything happens in the one place.
	admin.must("POST", admin.p("/stock/receive"), map[string]any{"item_id": item, "qty": 5}, 200)
	staff.must("POST", staff.p("/stock/issue"), map[string]any{"item_id": item, "qty": 3}, 200)
	if q := qtyOf(t, admin, float64(item)); q != 12 {
		t.Fatalf("qty: %v", q)
	}
	created := admin.must("POST", admin.p("/items"), map[string]any{"name": "Paper", "opening_qty": 7}, 200)
	if q := qtyOf(t, admin, created["result"].(map[string]any)["id"].(float64)); q != 7 {
		t.Fatalf("opening stock without a location: %v", q)
	}
	admin.must("POST", admin.p("/stock/transfer"), map[string]any{"item_id": item, "from_location_id": loc, "to_location_id": other, "qty": 1}, 403)
	admin.must("POST", admin.p("/locations"), map[string]any{"name": "Another"}, 403)

	// Selling still takes stock from the one place.
	contact := num(admin.must("POST", admin.p("/contacts"), map[string]any{"kind": "customer", "name": "Bilal"}, 200)["id"])
	inv := num(admin.must("POST", admin.p("/invoices"), map[string]any{"kind": "sale", "contact_id": contact, "date": "2026-12-01",
		"lines": []map[string]any{{"item_id": item, "description": "Toner", "qty": 2, "unit_price": 50}}}, 200)["id"])
	admin.must("POST", admin.p(fmt.Sprintf("/invoices/%d/issue", inv)), nil, 200)
	if q := qtyOf(t, admin, float64(item)); q != 10 {
		t.Fatalf("after sale: %v", q)
	}
}

func TestItemKinds(t *testing.T) {
	_, _, admin, loc := setup(t)

	// Default names, renamed per project.
	labels := getProject(admin)["kind_labels"].(map[string]any)
	if labels["asset"] != "Assets" || labels["stock"] != "Stock / spares" || labels["consumable"] != "Accessories" {
		t.Fatalf("default names: %v", labels)
	}
	saveProject(admin, map[string]any{"kind_labels": map[string]string{"asset": "Assets", "stock": "Spares", "consumable": "Spares"}}, 400)
	saveProject(admin, map[string]any{"kind_labels": map[string]string{"stock": "  Spares  ", "consumable": "Consumables"}}, 200)
	labels = getProject(admin)["kind_labels"].(map[string]any)
	if labels["asset"] != "Assets" || labels["stock"] != "Spares" || labels["consumable"] != "Consumables" {
		t.Fatalf("renamed: %v", labels)
	}

	// Accessories: counted, used up.
	acc := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Cables", "kind": "consumable"}, 200)["id"])
	spare := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Spare parts", "kind": "stock"}, 200)["id"])
	laptops := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Laptops", "kind": "asset"}, 200)["id"])
	cable := admin.must("POST", admin.p("/items"), map[string]any{"name": "HDMI cable", "category_id": acc, "opening_qty": 20, "opening_location_id": loc}, 200)
	cableID := cable["result"].(map[string]any)["id"].(float64)
	admin.must("POST", admin.p("/items"), map[string]any{"name": "Fan", "category_id": spare, "opening_qty": 2, "opening_location_id": loc}, 200)
	admin.must("POST", admin.p("/items"), map[string]any{"name": "Dell", "category_id": laptops, "opening_location_id": loc}, 200)

	it := admin.must("GET", admin.p(fmt.Sprintf("/items/%d", int(cableID))), nil, 200)["item"].(map[string]any)
	if it["kind"] != "consumable" || it["is_asset"] != false {
		t.Fatalf("accessory: kind=%v is_asset=%v", it["kind"], it["is_asset"])
	}
	used := admin.must("POST", admin.p("/stock/issue"), map[string]any{"item_id": cableID, "location_id": loc, "qty": 3}, 200)
	if !strings.HasPrefix(used["summary"].(string), "Use 3") {
		t.Fatalf("accessories are used: %v", used["summary"])
	}

	count := func(kind string) int {
		return len(admin.must("GET", admin.p("/items?kind="+kind), nil, 200)["items"].([]any))
	}
	if count("consumable") != 1 || count("stock") != 1 || count("asset") != 1 || count("counted") != 2 {
		t.Fatalf("filters: consumable=%d stock=%d asset=%d counted=%d", count("consumable"), count("stock"), count("asset"), count("counted"))
	}
	if d := admin.must("GET", admin.p("/dashboard"), nil, 200); d["consumables"].(float64) != 1 {
		t.Fatalf("dashboard consumables: %v", d["consumables"])
	}

	// Counted kinds can switch; assets can't switch once they have items.
	admin.must("PUT", admin.p(fmt.Sprintf("/categories/%d", acc)), map[string]any{"name": "Cables", "kind": "stock"}, 200)
	admin.must("PUT", admin.p(fmt.Sprintf("/categories/%d", acc)), map[string]any{"name": "Cables", "kind": "consumable"}, 200)
	admin.must("PUT", admin.p(fmt.Sprintf("/categories/%d", acc)), map[string]any{"name": "Cables", "kind": "asset"}, 400)
	admin.must("PUT", admin.p(fmt.Sprintf("/categories/%d", laptops)), map[string]any{"name": "Laptops", "kind": "consumable"}, 400)
}
