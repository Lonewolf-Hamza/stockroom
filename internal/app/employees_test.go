package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestEmployees(t *testing.T) {
	_, base, admin, loc := setup(t)
	laptops := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Laptops", "kind": "asset"}, 200)["id"])
	printers := num(admin.must("POST", admin.p("/categories"), map[string]any{"name": "Printers", "kind": "asset"}, 200)["id"])
	newAsset := func(cat int64, name string) int {
		r := admin.must("POST", admin.p("/items"), map[string]any{"name": name, "category_id": cat, "opening_location_id": loc}, 200)
		return int(r["result"].(map[string]any)["id"].(float64))
	}
	laptop := newAsset(laptops, "Dell Latitude 5440")
	phone := newAsset(laptops, "Company phone")
	printer := newAsset(printers, "HP LaserJet")
	newAsset(printers, "Canon spare printer")

	// Giving the laptop to John, entered once there and then: it's in use now, not in stock.
	john := map[string]any{"name": "John Smith", "code": "EMP-104", "phone": "0300-1234567", "email": "john@example.com", "department": "HR"}
	r := admin.must("POST", admin.p(fmt.Sprintf("/items/%d/assign", laptop)), map[string]any{"new_employee": john}, 200)
	if !strings.Contains(r["summary"].(string), "added employee John Smith") || !strings.Contains(r["summary"].(string), "assigned to John Smith") {
		t.Fatalf("summary: %v", r["summary"])
	}
	it := admin.must("GET", admin.p(fmt.Sprintf("/items/%d", laptop)), nil, 200)["item"].(map[string]any)
	if it["assigned_to"] != "John Smith" || it["status"] != "deployed" || it["employee_id"] == nil {
		t.Fatalf("laptop: %v %v %v", it["assigned_to"], it["status"], it["employee_id"])
	}
	johnID := it["employee_id"].(float64)

	// Typed in again with the same details, it's the same John.
	admin.must("POST", admin.p(fmt.Sprintf("/items/%d/assign", phone)), map[string]any{"new_employee": map[string]any{"name": "john smith", "phone": "0300 1234567"}}, 200)
	emps := admin.must("GET", admin.p("/employees"), nil, 200)["employees"].([]any)
	if len(emps) != 1 || emps[0].(map[string]any)["assets"].(float64) != 2 {
		t.Fatalf("employees: %v", emps)
	}
	admin.must("POST", admin.p(fmt.Sprintf("/items/%d/assign", printer)), map[string]any{"employee_id": johnID}, 200)
	// The ID belongs to John: someone else can't take it.
	admin.must("POST", admin.p("/employees"), map[string]any{"name": "Jane", "code": "emp-104"}, 400)

	// Search by name, employee ID, email or phone (typed any way) finds everything John has.
	search := func(q string) int {
		return len(admin.must("GET", admin.p("/items?q="+q), nil, 200)["items"].([]any))
	}
	for _, q := range []string{"John", "EMP-104", "john%40example.com", "03001234567", "0300-1234567"} {
		if n := search(q); n != 3 {
			t.Fatalf("search %q: %d items", q, n)
		}
	}
	if n := len(admin.must("GET", admin.p(fmt.Sprintf("/items?employee=%d", int(johnID))), nil, 200)["items"].([]any)); n != 3 {
		t.Fatalf("by employee: %d", n)
	}
	// "printer" finds every printer by its category; "in use" narrows it to the one someone has.
	if n := search("printer"); n != 2 {
		t.Fatalf("printers: %d", n)
	}
	if n := len(admin.must("GET", admin.p("/items?q=printer&assigned=1"), nil, 200)["items"].([]any)); n != 1 {
		t.Fatalf("printers in use: %d", n)
	}

	// Someone who can't see who has what can't find things by the person.
	staff := addMember(t, admin, base, "sam", Member{Perms: Perms{"items.view": Allow}, Hidden: []string{"assigned_to"}})
	if n := len(staff.must("GET", staff.p("/items?q=EMP-104"), nil, 200)["items"].([]any)); n != 0 {
		t.Fatalf("hidden holder found by search: %d", n)
	}
	staff.must("GET", staff.p("/employees"), nil, 403)

	// Renaming John renames him on his assets. He can't be removed while he has them.
	id := int(johnID)
	admin.must("PUT", admin.p(fmt.Sprintf("/employees/%d", id)), map[string]any{"name": "John A. Smith", "code": "EMP-104", "archived": true}, 400)
	admin.must("PUT", admin.p(fmt.Sprintf("/employees/%d", id)), map[string]any{"name": "John A. Smith", "code": "EMP-104"}, 200)
	it = admin.must("GET", admin.p(fmt.Sprintf("/items/%d", laptop)), nil, 200)["item"].(map[string]any)
	if it["assigned_to"] != "John A. Smith" {
		t.Fatalf("renamed: %v", it["assigned_to"])
	}

	// Handed back: in stock again, and nobody has it.
	admin.must("POST", admin.p(fmt.Sprintf("/items/%d/assign", laptop)), map[string]any{"assigned_to": "", "assigned_user_id": 0}, 200)
	it = admin.must("GET", admin.p(fmt.Sprintf("/items/%d", laptop)), nil, 200)["item"].(map[string]any)
	if it["assigned_to"] != "" || it["status"] != "in_stock" || it["employee_id"] != nil {
		t.Fatalf("returned: %v %v %v", it["assigned_to"], it["status"], it["employee_id"])
	}
}
