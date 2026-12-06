package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// ---- Features a project can switch off ----
//
// Switched off, a feature disappears for everyone in the project (the Admin too) and its addresses
// refuse requests. Nothing is deleted: switching it back on brings everything back.

type featureDef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Help  string `json:"help"`
}

var FeatureDefs = []featureDef{
	{"invoices", "Invoices & bills", "Sales invoices, supplier bills, customers and suppliers."},
	{"faults", "Faults & repairs", "Reporting faults and following repairs."},
	{"locations", "Sites & locations", "Keeping stock in more than one place. Switched off, everything is kept in one place."},
}

func isFeature(key string) bool {
	for _, f := range FeatureDefs {
		if f.Key == key {
			return true
		}
	}
	return false
}

func parseFeaturesOff(s string) map[string]bool {
	var keys []string
	json.Unmarshal([]byte(s), &keys)
	off := map[string]bool{}
	for _, k := range keys {
		if isFeature(k) {
			off[k] = true
		}
	}
	return off
}

// Off reports whether the project has switched a feature off.
func (a *Access) Off(feature string) bool { return a.off[feature] }

func featureOffError(feature string) error {
	for _, f := range FeatureDefs {
		if f.Key == feature {
			return forbidden(f.Label + " are switched off for this project. The project manager or the Admin can switch them on in Project settings.")
		}
	}
	return forbidden("This is switched off for this project.")
}

// needs wraps a project handler so it only runs while the feature is on.
func needs(feature string, h projHandler) projHandler {
	return func(w http.ResponseWriter, r *http.Request, a *Access) error {
		if a.Off(feature) {
			return featureOffError(feature)
		}
		return h(w, r, a)
	}
}

// ---- Kinds of item ----
//
// asset:      tracked one by one, has a status and can be assigned to someone (laptops, printers).
// stock:      counted, kept as spares or for sale.
// consumable: counted and used up (paper, connectors, clips). Taking it out is recorded as used.

var itemKinds = []string{"asset", "stock", "consumable"}

var defaultKindLabels = map[string]string{"asset": "Assets", "stock": "Stock / spares", "consumable": "Accessories"}

func validKind(k string) bool {
	return k == "asset" || k == "stock" || k == "consumable"
}

// kindLabels gives the project's names for the kinds, with the defaults where it has none.
func kindLabels(s string) map[string]string {
	var in map[string]string
	json.Unmarshal([]byte(s), &in)
	out := map[string]string{}
	for _, k := range itemKinds {
		out[k] = defaultKindLabels[k]
		if v := strings.TrimSpace(in[k]); v != "" {
			out[k] = v
		}
	}
	return out
}

// cleanKindLabels keeps only names that differ from the defaults.
func cleanKindLabels(in map[string]string) (string, error) {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, k := range itemKinds {
		v := strings.Join(strings.Fields(in[k]), " ")
		if v == "" {
			v = defaultKindLabels[k]
		}
		if len([]rune(v)) > 30 {
			return "", bad("Names for kinds of item can be at most 30 characters.")
		}
		if seen[strings.ToLower(v)] {
			return "", bad("Give each kind of item a different name.")
		}
		seen[strings.ToLower(v)] = true
		if v != defaultKindLabels[k] {
			out[k] = v
		}
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

// ---- One place for everything, when Sites & locations is off ----

// mainLocation is where stock is kept when the project doesn't use locations: the place that holds
// stock (there is at most one), or else the project's first location.
func mainLocation(q queryer, pid int64) int64 {
	var id int64
	if q.QueryRow(`SELECT s.location_id FROM stock s JOIN items i ON i.id=s.item_id WHERE i.project_id=? AND s.qty<>0 ORDER BY s.location_id LIMIT 1`, pid).Scan(&id) == nil {
		return id
	}
	q.QueryRow(`SELECT id FROM locations WHERE project_id=? AND archived=0 ORDER BY parent_id IS NOT NULL, id LIMIT 1`, pid).Scan(&id)
	return id
}

// resolveLoc fills in the main location when locations are off and none was given.
func (c *actionCtx) resolveLoc(id int64) int64 {
	if id == 0 && c.actor.Off("locations") {
		return mainLocation(c.tx, c.pid())
	}
	return id
}

// placesWithStock counts the locations that hold stock in a project.
func placesWithStock(q queryer, pid int64) int {
	var n int
	q.QueryRow(`SELECT COUNT(DISTINCT s.location_id) FROM stock s JOIN items i ON i.id=s.item_id WHERE i.project_id=? AND s.qty<>0`, pid).Scan(&n)
	return n
}

// cleanFeaturesOff checks a new list of switched-off features for a project.
func cleanFeaturesOff(q queryer, pid int64, keys []string, wasOff map[string]bool) (string, map[string]bool, error) {
	off := map[string]bool{}
	list := []string{}
	for _, k := range keys {
		if isFeature(k) && !off[k] {
			off[k] = true
			list = append(list, k)
		}
	}
	if off["locations"] && !wasOff["locations"] {
		if n := placesWithStock(q, pid); n > 1 {
			return "", nil, bad(fmt.Sprintf("Your stock is kept in %d different locations. Move it all to one location first (Stock in / out > Move), then switch Sites & locations off.", n))
		}
	}
	b, _ := json.Marshal(list)
	return string(b), off, nil
}

func featureChanges(was, now map[string]bool) []string {
	var ch []string
	for _, f := range FeatureDefs {
		if was[f.Key] != now[f.Key] {
			ch = append(ch, map[bool]string{true: "switched off ", false: "switched on "}[now[f.Key]]+f.Label)
		}
	}
	return ch
}
