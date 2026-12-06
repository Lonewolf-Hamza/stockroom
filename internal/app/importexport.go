package app

import (
	"bytes"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

const maxImportRows = 20000

// Fields an import column can be mapped to. Anything else becomes a custom field.
var importFields = []struct {
	Key, Label string
	Asset      bool // only meaningful for assets
	Synonyms   []string
}{
	{"name", "Item name", false, []string{"name", "item", "item name", "product", "product name", "description of goods", "title", "article", "device name", "equipment name"}},
	{"sku", "Code / Asset ID", false, []string{"sku", "code", "item code", "product code", "part number", "part no", "part #", "ref", "article number", "asset id", "asset tag", "asset no", "asset number", "tag", "tag no"}},
	{"barcode", "Barcode", false, []string{"barcode", "bar code", "ean", "upc", "gtin", "isbn"}},
	{"category", "Category", false, []string{"category", "group", "family", "class"}},
	{"site", "Site", false, []string{"site", "branch", "plant", "office", "building"}},
	{"location", "Location / department", false, []string{"location", "warehouse", "store", "shelf", "bin", "room", "department", "location / department", "location/department", "dept", "section", "area"}},
	{"qty", "Quantity in stock", false, []string{"qty", "quantity", "stock", "in stock", "on hand", "qty on hand", "balance", "count", "units", "available", "current stock"}},
	{"unit", "Unit", false, []string{"unit", "uom", "unit of measure", "units of measure"}},
	{"cost", "Cost", false, []string{"cost", "unit cost", "purchase price", "buy price", "cost price", "purchase cost"}},
	{"price", "Selling price", false, []string{"price", "sale price", "selling price", "sell price", "retail price", "unit price", "mrp", "rate"}},
	{"reorder_level", "Reorder level", false, []string{"reorder", "reorder level", "reorder point", "min", "minimum", "min stock", "minimum stock", "par", "par level"}},
	{"description", "Description / remarks", false, []string{"description", "details", "notes", "remarks", "comment", "comments"}},
	{"brand", "Brand", true, []string{"brand", "make", "manufacturer", "vendor brand"}},
	{"model", "Model", true, []string{"model", "model no", "model number", "model name"}},
	{"serial", "Serial number", true, []string{"serial", "serial no", "serial no.", "serial number", "s/n", "sn", "serial #"}},
	{"status", "Status", true, []string{"status", "stock status", "asset status"}},
	{"condition", "Condition", true, []string{"condition", "working condition", "working status", "health"}},
	{"fault", "Fault", true, []string{"fault", "fault description", "issue", "problem", "defect"}},
	{"fault_date", "Fault date", true, []string{"fault date", "date of fault"}},
	{"assigned_to", "Assigned to", true, []string{"assigned to", "assigned to / used by", "used by", "assignee", "user", "employee", "custodian", "holder"}},
	{"purchase_date", "Purchase date", true, []string{"purchase date", "date of purchase", "bought on", "purchased"}},
	{"warranty_expiry", "Warranty expiry", true, []string{"warranty expiry", "warranty end", "warranty until", "warranty expiry date", "warranty"}},
}

// Columns that are worked out by Stockroom, so they're left out by default.
var computedHeaders = []string{"days since fault", "warranty status", "days open", "age", "s.no", "s. no", "sr", "sr.", "sr no", "#", "no.", "serial #no"}

func normHeader(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	h = strings.Trim(h, ":*")
	h = strings.Join(strings.Fields(h), " ")
	return h
}

func guessField(header string) string {
	h := normHeader(header)
	for _, f := range importFields {
		for _, s := range f.Synonyms {
			if h == s {
				return f.Key
			}
		}
	}
	return ""
}

func isComputed(header string) bool {
	h := normHeader(header)
	for _, c := range computedHeaders {
		if h == c {
			return true
		}
	}
	return false
}

type sheetPreview struct {
	Name      string     `json:"name"`
	HeaderRow int        `json:"header_row"` // which row (0-based) holds the column names
	Top       [][]string `json:"top"`        // the first rows as they are, to choose the header row from
	Headers   []string   `json:"headers"`
	Rows      [][]string `json:"rows"`
	Mapping   []string   `json:"mapping"` // "" = skip, "custom" = keep as custom field, else a field key
	Kind      string     `json:"kind"`    // suggested: asset or stock
	Skipped   int        `json:"skipped"` // rows left out because they only had a code (placeholders)
	Likely    bool       `json:"likely"`  // looks like an inventory list (not a dashboard or notes)
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request, a *Access) error {
	if a.Level("data.import") == None {
		return forbidden("You don't have permission to import. Ask your manager for access.")
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		return bad("Upload a file under 32 MB.")
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		return bad("Choose a file to upload.")
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	// The person can say which row has the column names, per sheet: {"Laptops": 2}.
	headerRows := map[string]int{}
	if v := r.FormValue("header_rows"); v != "" {
		if err := json.Unmarshal([]byte(v), &headerRows); err != nil {
			return bad("The heading rows could not be read.")
		}
	}
	name := strings.ToLower(hdr.Filename)
	grids := map[string][][]string{}
	var order []string
	switch {
	case strings.HasSuffix(name, ".csv"), strings.HasSuffix(name, ".tsv"), strings.HasSuffix(name, ".txt"):
		g, err := readCSV(data)
		if err != nil {
			return bad("The file couldn't be read: " + err.Error())
		}
		sheet := strings.TrimSuffix(hdr.Filename, hdr.Filename[strings.LastIndex(hdr.Filename, "."):])
		grids[sheet] = g
		order = []string{sheet}
	case strings.HasSuffix(name, ".xlsx"), strings.HasSuffix(name, ".xlsm"), strings.HasSuffix(name, ".xltx"):
		xf, err := excelize.OpenReader(bytes.NewReader(data))
		if err != nil {
			return bad("The file couldn't be read: " + err.Error())
		}
		defer xf.Close()
		for _, sh := range xf.GetSheetList() {
			g, err := xf.GetRows(sh)
			if err == nil {
				grids[sh] = g
				order = append(order, sh)
			}
		}
	case strings.HasSuffix(name, ".xls"):
		return bad("This is an old Excel file (.xls). Open it in Excel and choose File > Save As > Excel Workbook (.xlsx), then upload that.")
	default:
		return bad("Upload an Excel file (.xlsx) or a CSV file.")
	}
	var sheets []sheetPreview
	total := 0
	for _, sh := range order {
		if isTemplateHelpSheet(sh) {
			continue
		}
		hr, chosen := headerRows[sh]
		if !chosen {
			hr = -1
		}
		p, ok := previewGrid(sh, grids[sh], hr)
		if !ok {
			continue
		}
		total += len(p.Rows)
		if total > maxImportRows {
			return bad(fmt.Sprintf("That's more than %d rows. Split the file and import it in parts.", maxImportRows))
		}
		sheets = append(sheets, p)
	}
	if len(sheets) == 0 {
		return bad("No rows with data were found in this file.")
	}
	fields := []map[string]any{}
	for _, f := range importFields {
		fields = append(fields, map[string]any{"key": f.Key, "label": f.Label, "asset": f.Asset})
	}
	writeJSON(w, 200, map[string]any{"sheets": sheets, "fields": fields})
	return nil
}

// How many of a sheet's first rows can be chosen as the header row.
const headerRowChoices = 15

// previewGrid finds the header row (the fullest of the first rows, unless headerRow >= 0 says which),
// the data rows, and a guessed mapping.
func previewGrid(name string, grid [][]string, headerRow int) (sheetPreview, bool) {
	filled := func(row []string) int {
		n := 0
		for _, c := range row {
			if strings.TrimSpace(c) != "" {
				n++
			}
		}
		return n
	}
	start, best := -1, 1
	for i := 0; i < len(grid) && i < 12; i++ {
		if n := filled(grid[i]); n > best {
			start, best = i, n
		}
	}
	if headerRow >= 0 && headerRow < len(grid) && headerRow < headerRowChoices && filled(grid[headerRow]) > 0 {
		start = headerRow
	}
	if start < 0 {
		return sheetPreview{}, false
	}
	top := [][]string{}
	for i := 0; i < len(grid) && i < headerRowChoices; i++ {
		row := []string{}
		for j, c := range grid[i] {
			if j >= 12 {
				break
			}
			c = strings.Join(strings.Fields(c), " ")
			if r := []rune(c); len(r) > 40 {
				c = string(r[:40]) + "…"
			}
			row = append(row, c)
		}
		top = append(top, row)
	}
	headers := append([]string{}, grid[start]...)
	width := len(headers)
	for i := range headers {
		headers[i] = strings.Join(strings.Fields(headers[i]), " ")
		if headers[i] == "" {
			headers[i] = fmt.Sprintf("Column %d", i+1)
		}
	}
	mapping := make([]string, width)
	used := map[string]bool{}
	for i, h := range headers {
		if g := guessField(h); g != "" && !used[g] {
			mapping[i] = g
			used[g] = true
		} else if !isComputed(h) && !strings.HasPrefix(h, "Column ") {
			mapping[i] = "custom"
		}
	}
	// Real rows have something in a column that identifies the thing, not just a leftover default.
	ident := []int{}
	for i, m := range mapping {
		switch m {
		case "name", "sku", "serial", "brand", "model", "barcode":
			ident = append(ident, i)
		}
	}
	rows := [][]string{}
	skipped := 0
	for _, row := range grid[start+1:] {
		has := false
		for _, i := range ident {
			if i < len(row) && strings.TrimSpace(row[i]) != "" {
				has = true
				break
			}
		}
		if len(ident) == 0 {
			has = filled(row) >= 2
		}
		if !has {
			continue
		}
		if filled(row) < 2 {
			skipped++ // just a reserved code with nothing else
			continue
		}
		cp := make([]string, width)
		for i := 0; i < width && i < len(row); i++ {
			cp[i] = strings.TrimSpace(row[i])
		}
		rows = append(rows, cp)
	}
	if len(rows) == 0 && headerRow < 0 {
		return sheetPreview{}, false
	}
	kind := "stock"
	if used["serial"] || used["status"] || used["condition"] || used["assigned_to"] {
		kind = "asset"
	}
	likely := used["name"] || used["sku"] || used["brand"] || used["model"] || used["serial"]
	return sheetPreview{Name: name, HeaderRow: start, Top: top, Headers: headers, Rows: rows, Mapping: mapping, Kind: kind, Skipped: skipped, Likely: likely}, true
}

func readCSV(data []byte) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		// Most older Excel CSV exports are Windows-1252; treat bytes as Latin-1 so nothing is lost.
		var b strings.Builder
		for _, c := range data {
			b.WriteRune(rune(c))
		}
		data = []byte(b.String())
	}
	first := string(data)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	delim := ','
	best := strings.Count(first, ",")
	for _, d := range []rune{';', '\t', '|'} {
		if n := strings.Count(first, string(d)); n > best {
			best, delim = n, d
		}
	}
	rd := csv.NewReader(bytes.NewReader(data))
	rd.Comma = delim
	rd.FieldsPerRecord = -1
	rd.LazyQuotes = true
	return rd.ReadAll()
}

type ImportRow struct {
	Name           string            `json:"name"`
	SKU            string            `json:"sku"`
	Barcode        string            `json:"barcode"`
	Category       string            `json:"category"`
	Site           string            `json:"site"`
	Location       string            `json:"location"`
	Qty            string            `json:"qty"`
	Unit           string            `json:"unit"`
	Cost           string            `json:"cost"`
	Price          string            `json:"price"`
	ReorderLevel   string            `json:"reorder_level"`
	Description    string            `json:"description"`
	Brand          string            `json:"brand"`
	Model          string            `json:"model"`
	Serial         string            `json:"serial"`
	Status         string            `json:"status"`
	Condition      string            `json:"condition"`
	Fault          string            `json:"fault"`
	FaultDate      string            `json:"fault_date"`
	AssignedTo     string            `json:"assigned_to"`
	PurchaseDate   string            `json:"purchase_date"`
	WarrantyExpiry string            `json:"warranty_expiry"`
	Custom         map[string]string `json:"custom"` // label -> value
}

type importSheet struct {
	Category string      `json:"category"` // every row goes in this category (unless the row names one)
	Kind     string      `json:"kind"`     // asset or stock
	Fields   []string    `json:"fields"`   // extra columns, in sheet order; they become the category's fields
	Rows     []ImportRow `json:"rows"`
}

var numClean = regexp.MustCompile(`[^0-9.\-]`)

// parseNum reads numbers the way people type them in spreadsheets: "$1,200.50", "12 pcs", "(5)".
func parseNum(s string) (float64, bool, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || s == "–" {
		return 0, false, nil
	}
	neg := strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")
	c := numClean.ReplaceAllString(s, "")
	if c == "" || c == "-" || c == "." {
		return 0, false, fmt.Errorf("%q is not a number", s)
	}
	v, err := strconv.ParseFloat(c, 64)
	if err != nil {
		return 0, false, fmt.Errorf("%q is not a number", s)
	}
	if neg {
		v = -v
	}
	return v, true, nil
}

// normDate turns the ways spreadsheets show dates into 2006-01-02. Unknown formats are kept as typed.
func normDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02", "02-Jan-2006", "2-Jan-2006", "02-Jan-06", "2-Jan-06", "01-02-06", "1-2-06", "01/02/2006", "1/2/2006", "02/01/2006",
		"2006/01/02", "Jan 2, 2006", "2 Jan 2006", "02 Jan 2006", "January 2, 2006", "2006-01-02 15:04:05", "01-02-2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02")
		}
	}
	// Excel serial day number.
	if n, err := strconv.ParseFloat(s, 64); err == nil && n > 20000 && n < 80000 {
		return time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC).AddDate(0, 0, int(n)).Format("2006-01-02")
	}
	return s
}

func matchKey(s string, options map[string]string, aliases map[string]string, def string) string {
	k := strings.ToLower(strings.Join(strings.Fields(s), " "))
	if k == "" {
		return def
	}
	if v, ok := aliases[k]; ok {
		return v
	}
	for key, label := range options {
		if k == key || k == strings.ToLower(label) {
			return key
		}
	}
	return def
}

var statusAliases = map[string]string{"in stock": "in_stock", "instock": "in_stock", "available": "in_stock", "spare": "in_stock", "deployed": "deployed", "in use": "deployed",
	"issued": "deployed", "assigned": "deployed", "under repair": "repair", "repair": "repair", "in repair": "repair", "reserved": "reserved", "disposed": "disposed",
	"scrapped": "disposed", "scrap": "disposed", "written off": "disposed", "sold": "disposed"}
var conditionAliases = map[string]string{"working": "working", "ok": "working", "good": "working", "partially working": "partial", "partial": "partial",
	"not working": "not_working", "dead": "not_working", "faulty": "not_working", "broken": "not_working", "not tested": "not_tested", "untested": "not_tested"}

// assetName builds a readable name from brand and model when there's no name column.
func assetName(row ImportRow) string {
	if row.Name != "" {
		return row.Name
	}
	b, m := strings.TrimSpace(row.Brand), strings.TrimSpace(row.Model)
	switch {
	case m != "" && b != "" && !strings.HasPrefix(strings.ToLower(m), strings.ToLower(b)):
		return b + " " + m
	case m != "":
		return m
	case b != "":
		return b
	}
	if row.SKU != "" {
		return row.SKU
	}
	return row.Serial
}

func runImport(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in struct {
		Rows           []ImportRow   `json:"rows"`
		Sheets         []importSheet `json:"sheets"`
		UpdateExisting bool          `json:"update_existing"`
		FileName       string        `json:"file_name"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, "", bad("The import could not be read.")
	}
	if len(in.Rows) > 0 {
		in.Sheets = append(in.Sheets, importSheet{Kind: "stock", Rows: in.Rows})
	}
	total := 0
	for _, sh := range in.Sheets {
		total += len(sh.Rows)
	}
	if total == 0 {
		return nil, "", bad("There are no rows to import.")
	}
	if total > maxImportRows {
		return nil, "", bad(fmt.Sprintf("Import at most %d rows at a time.", maxImportRows))
	}
	im := &importer{c: c, matched: map[int64]bool{}, catIDs: map[string]int64{}, catKind: map[int64]string{}, locIDs: map[string]int64{}, people: map[string]int64{}, updateExisting: in.UpdateExisting}
	c.tx.QueryRow(`SELECT id FROM locations WHERE project_id=? AND archived=0 ORDER BY parent_id IS NOT NULL, id LIMIT 1`, c.pid()).Scan(&im.defaultLoc)
	noLocations := c.actor.Off("locations")
	if noLocations {
		im.defaultLoc = mainLocation(c.tx, c.pid())
	}
	prow, _ := c.tx.Query(`SELECT u.id, u.name FROM users u JOIN project_members m ON m.user_id=u.id WHERE m.project_id=?`, c.pid())
	for prow != nil && prow.Next() {
		var id int64
		var name string
		prow.Scan(&id, &name)
		im.people[strings.ToLower(name)] = id
	}
	if prow != nil {
		prow.Close()
	}
	// Employees already on the list are linked by name too. (New names aren't added as employees:
	// the column often holds a department or a desk.)
	im.employees = map[string]int64{}
	erow, _ := c.tx.Query(`SELECT id, name FROM employees WHERE project_id=? AND archived=0 ORDER BY id DESC`, c.pid())
	for erow != nil && erow.Next() {
		var id int64
		var name string
		erow.Scan(&id, &name)
		im.employees[strings.ToLower(name)] = id
	}
	if erow != nil {
		erow.Close()
	}
	im.note = "Imported from spreadsheet"
	if in.FileName != "" {
		im.note = "Imported from " + in.FileName
	}
	for si, sh := range in.Sheets {
		kind := "stock"
		if validKind(sh.Kind) {
			kind = sh.Kind
		}
		if cn := strings.TrimSpace(sh.Category); cn != "" && len(sh.Fields) > 0 {
			id, err := im.category(cn, kind)
			if err != nil {
				return nil, "", bad(cn + ": " + err.Error())
			}
			im.addFieldDefs(id, sh.Fields)
		}
		for ri, row := range sh.Rows {
			if row.Category == "" {
				row.Category = strings.TrimSpace(sh.Category)
			}
			if noLocations {
				row.Site, row.Location = "", "" // everything goes in the one place
			}
			if err := im.row(row, kind); err != nil {
				where := fmt.Sprintf("Row %d", ri+1)
				if len(in.Sheets) > 1 && sh.Category != "" {
					where = fmt.Sprintf("%s, row %d", sh.Category, ri+1)
				} else if len(in.Sheets) > 1 {
					where = fmt.Sprintf("Sheet %d, row %d", si+1, ri+1)
				}
				return nil, "", bad(where + ": " + err.Error())
			}
		}
	}
	src := "a spreadsheet"
	if in.FileName != "" {
		src = in.FileName
	}
	summary := fmt.Sprintf("Import %d rows from %s: %d new, %d updated, %d skipped", total, src, im.created, im.updated, im.skipped)
	if im.newCats > 0 || im.newLocs > 0 {
		summary += fmt.Sprintf(" (%d new categories, %d new locations)", im.newCats, im.newLocs)
	}
	return map[string]int{"created": im.created, "updated": im.updated, "skipped": im.skipped, "stock_set": im.stockSet,
		"categories": im.newCats, "locations": im.newLocs}, summary, nil
}

type importer struct {
	c                                                     *actionCtx
	catIDs                                                map[string]int64
	catKind                                               map[int64]string
	locIDs                                                map[string]int64
	people                                                map[string]int64
	employees                                             map[string]int64
	matched                                               map[int64]bool // items already matched by an earlier row
	defaultLoc                                            int64
	updateExisting                                        bool
	note                                                  string
	created, updated, skipped, stockSet, newCats, newLocs int
}

func (im *importer) category(name, kind string) (int64, error) {
	key := strings.ToLower(name)
	if id, ok := im.catIDs[key]; ok {
		return id, nil
	}
	c := im.c
	var id int64
	var have string
	err := c.tx.QueryRow(`SELECT id, kind FROM categories WHERE project_id=? AND name=?`, c.pid(), name).Scan(&id, &have)
	if err == sql.ErrNoRows {
		res, err := c.tx.Exec(`INSERT INTO categories(project_id,name,kind) VALUES(?,?,?)`, c.pid(), name, kind)
		if err != nil {
			return 0, err
		}
		id, _ = res.LastInsertId()
		have = kind
		im.newCats++
	} else if err != nil {
		return 0, err
	}
	if !c.actor.CanCategory(&id) {
		return 0, fmt.Errorf("you don't have access to the category %s", name)
	}
	im.catIDs[key] = id
	im.catKind[id] = have
	return id, nil
}

func (im *importer) location(site, dept string) (int64, error) {
	key := strings.ToLower(site + "\x00" + dept)
	if id, ok := im.locIDs[key]; ok {
		return id, nil
	}
	id, created, err := findOrCreateLocation(im.c.tx, im.c.pid(), site, dept)
	if err != nil {
		return 0, err
	}
	if created {
		im.newLocs++
	}
	if id != 0 && !im.c.actor.CanLocation(id) {
		return 0, fmt.Errorf("you don't have access to %s", locationPath(im.c.tx, id))
	}
	im.locIDs[key] = id
	return id, nil
}

func (im *importer) addFieldDefs(catID int64, labels []string) {
	c := im.c
	var fj string
	c.tx.QueryRow(`SELECT fields FROM categories WHERE id=?`, catID).Scan(&fj)
	var defs []FieldDef
	json.Unmarshal([]byte(fj), &defs)
	have := map[string]bool{}
	for _, d := range defs {
		have[d.Key] = true
	}
	changed := false
	for _, l := range labels {
		k := fieldKey(l)
		if k != "" && !have[k] {
			typ := "text"
			if strings.Contains(strings.ToLower(l), "date") || strings.Contains(strings.ToLower(l), "expiry") {
				typ = "date"
			}
			defs = append(defs, FieldDef{Key: k, Label: l, Type: typ})
			have[k] = true
			changed = true
		}
	}
	if changed {
		nj, _ := json.Marshal(defs)
		c.tx.Exec(`UPDATE categories SET fields=? WHERE id=?`, string(nj), catID)
	}
}

func (im *importer) row(row ImportRow, kind string) error {
	c := im.c
	t := strings.TrimSpace
	row.Name, row.SKU, row.Serial, row.Brand, row.Model = t(row.Name), t(row.SKU), t(row.Serial), t(row.Brand), t(row.Model)
	if row.Name == "" && row.SKU == "" && row.Serial == "" && row.Brand == "" && row.Model == "" && row.Barcode == "" {
		im.skipped++
		return nil
	}
	qty, hasQty, err := parseNum(row.Qty)
	if err != nil {
		return err
	}
	cost, hasCost, err := parseNum(row.Cost)
	if err != nil {
		return err
	}
	price, hasPrice, err := parseNum(row.Price)
	if err != nil {
		return err
	}
	reorder, hasReorder, err := parseNum(row.ReorderLevel)
	if err != nil {
		return err
	}
	if cost < 0 || price < 0 || reorder < 0 {
		return fmt.Errorf("prices and reorder levels can't be negative")
	}
	var catID *int64
	if cn := t(row.Category); cn != "" {
		id, err := im.category(cn, kind)
		if err != nil {
			return err
		}
		catID = &id
		kind = im.catKind[id]
	} else if !c.actor.CanCategory(nil) {
		return fmt.Errorf("choose a category you have access to")
	}
	isAsset := kind == "asset"
	custom := map[string]string{}
	var labels []string
	for l, v := range row.Custom {
		if k := fieldKey(l); k != "" && t(v) != "" {
			custom[k] = t(v)
			labels = append(labels, t(l))
		}
	}
	if catID != nil && len(labels) > 0 {
		im.addFieldDefs(*catID, labels)
	}
	name := row.Name
	if isAsset {
		name = assetName(row)
	} else if name == "" {
		name = row.SKU
	}

	// Find the existing item: by code; for assets also by serial; for stock by name.
	var itemID int64
	var findErr error = sql.ErrNoRows
	if row.SKU != "" {
		findErr = c.tx.QueryRow(`SELECT id FROM items WHERE project_id=? AND sku=?`, c.pid(), row.SKU).Scan(&itemID)
	}
	if findErr == sql.ErrNoRows && isAsset && row.Serial != "" {
		findErr = c.tx.QueryRow(`SELECT id FROM items WHERE project_id=? AND serial=? AND archived=0 LIMIT 1`, c.pid(), row.Serial).Scan(&itemID)
	}
	if findErr == sql.ErrNoRows && !isAsset && row.SKU == "" {
		findErr = c.tx.QueryRow(`SELECT id FROM items WHERE project_id=? AND name=? COLLATE NOCASE AND archived=0 ORDER BY id LIMIT 1`, c.pid(), name).Scan(&itemID)
	}
	// Assets with no code and no serial (e.g. a stack of identical monitors): match one unmatched
	// asset of the same category, name and place, so importing the same file twice doesn't duplicate.
	locID := int64(0)
	if t(row.Site) != "" || t(row.Location) != "" {
		if locID, err = im.location(row.Site, row.Location); err != nil {
			return err
		}
	}
	if findErr == sql.ErrNoRows && isAsset && row.SKU == "" && row.Serial == "" && catID != nil {
		at := locID
		if at == 0 {
			at = im.defaultLoc
		}
		rows, err := c.tx.Query(`SELECT i.id FROM items i JOIN stock s ON s.item_id=i.id AND s.qty>0 WHERE i.project_id=? AND i.category_id=? AND i.name=?
			AND i.sku IS NULL AND i.serial='' AND i.archived=0 AND s.location_id=? ORDER BY i.id`, c.pid(), *catID, name, at)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			if !im.matched[id] {
				itemID, findErr = id, nil
				break
			}
		}
		rows.Close()
	}
	if findErr != nil && findErr != sql.ErrNoRows {
		return findErr
	}
	if itemID != 0 {
		im.matched[itemID] = true
	}

	status, condition := "", ""
	var assignedUser, employee *int64
	if isAsset {
		status = matchKey(row.Status, assetStatuses, statusAliases, "in_stock")
		condition = matchKey(row.Condition, assetConditions, conditionAliases, "not_tested")
		if t(row.AssignedTo) != "" {
			if id, ok := im.people[strings.ToLower(t(row.AssignedTo))]; ok {
				assignedUser = &id
			} else if id, ok := im.employees[strings.ToLower(t(row.AssignedTo))]; ok {
				employee = &id
			}
			if row.Status == "" {
				status = "deployed"
			}
		}
	}

	ts := now()
	if itemID == 0 {
		unit := t(row.Unit)
		if unit == "" {
			unit = "pcs"
		}
		if isAsset {
			unit, reorder = "unit", 0
		}
		cj, _ := json.Marshal(custom)
		res, err := c.tx.Exec(`INSERT INTO items(project_id,sku,name,description,category_id,unit,barcode,cost,price,reorder_level,custom,serial,brand,model,status,condition,fault,fault_date,assigned_to,assigned_user_id,employee_id,purchase_date,warranty_expiry,created_at,updated_at)
			VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			c.pid(), nullStr(row.SKU), name, t(row.Description), catID, unit, t(row.Barcode), cost, price, reorder, string(cj),
			row.Serial, row.Brand, row.Model, status, condition, t(row.Fault), normDate(row.FaultDate), t(row.AssignedTo), assignedUser, employee,
			normDate(row.PurchaseDate), normDate(row.WarrantyExpiry), ts, ts)
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return fmt.Errorf("the code %q is used twice", row.SKU)
			}
			return err
		}
		itemID, _ = res.LastInsertId()
		im.created++
	} else if im.updateExisting {
		it, err := getItem(c.tx, c.pid(), itemID)
		if err != nil {
			return err
		}
		if !canSeeItem(c.actor, it) {
			return fmt.Errorf("%s exists but you don't have access to it", it.Name)
		}
		set := func(dst *string, v string) {
			if v = t(v); v != "" {
				*dst = v
			}
		}
		if row.Name != "" || isAsset {
			it.Name = name
		}
		set(&it.Description, row.Description)
		set(&it.Barcode, row.Barcode)
		set(&it.Serial, row.Serial)
		set(&it.Brand, row.Brand)
		set(&it.Model, row.Model)
		set(&it.Fault, row.Fault)
		set(&it.FaultDate, normDate(row.FaultDate))
		set(&it.PurchaseDate, normDate(row.PurchaseDate))
		set(&it.WarrantyExpiry, normDate(row.WarrantyExpiry))
		if !isAsset {
			set(&it.Unit, row.Unit)
		}
		if t(row.AssignedTo) != "" {
			it.AssignedTo, it.AssignedUserID, it.EmployeeID = t(row.AssignedTo), assignedUser, employee
		}
		if isAsset {
			if row.Status != "" || t(row.AssignedTo) != "" {
				it.Status = status
			}
			if row.Condition != "" {
				it.Condition = condition
			}
		}
		if catID != nil {
			it.CategoryID = catID
		}
		if hasCost {
			it.Cost = cost
		}
		if hasPrice {
			it.Price = price
		}
		if hasReorder {
			it.ReorderLevel = reorder
		}
		for k, v := range custom {
			it.Custom[k] = v
		}
		cj, _ := json.Marshal(it.Custom)
		_, err = c.tx.Exec(`UPDATE items SET name=?,description=?,category_id=?,unit=?,barcode=?,cost=?,price=?,reorder_level=?,custom=?,serial=?,brand=?,model=?,
			status=?,condition=?,fault=?,fault_date=?,assigned_to=?,assigned_user_id=?,employee_id=?,purchase_date=?,warranty_expiry=?,archived=0,updated_at=? WHERE id=?`,
			it.Name, it.Description, it.CategoryID, it.Unit, it.Barcode, it.Cost, it.Price, it.ReorderLevel, string(cj), it.Serial, it.Brand, it.Model,
			it.Status, it.Condition, it.Fault, it.FaultDate, it.AssignedTo, it.AssignedUserID, it.EmployeeID, it.PurchaseDate, it.WarrantyExpiry, ts, itemID)
		if err != nil {
			return err
		}
		im.updated++
	} else {
		im.skipped++
		return nil
	}

	// Where it is.
	im.matched[itemID] = true
	if isAsset {
		if locID == 0 {
			locID = im.defaultLoc
		}
		cur := c.assetLocation(itemID)
		if locID != 0 && cur != locID {
			if cur != 0 {
				c.changeStock(itemID, cur, -1)
			}
			c.changeStock(itemID, locID, 1)
			typ := "import"
			if cur != 0 {
				typ = "transfer"
			}
			if err := c.movement(itemID, typ, cur, locID, 1, im.note, ""); err != nil {
				return err
			}
			im.stockSet++
		}
		return nil
	}
	if hasQty {
		if qty < 0 {
			return fmt.Errorf("stock quantity can't be negative")
		}
		if locID == 0 {
			locID = im.defaultLoc
		}
		if locID == 0 {
			return fmt.Errorf("add a location first, or include a Location column")
		}
		if !c.actor.CanLocation(locID) {
			return fmt.Errorf("you don't have access to that location")
		}
		cur := c.qtyAt(itemID, locID)
		if delta := qty - cur; delta != 0 {
			if _, err := c.tx.Exec(`INSERT INTO stock(item_id,location_id,qty) VALUES(?,?,?) ON CONFLICT(item_id,location_id) DO UPDATE SET qty=excluded.qty`, itemID, locID, qty); err != nil {
				return err
			}
			if err := c.movement(itemID, "import", 0, locID, delta, im.note, ""); err != nil {
				return err
			}
		}
		im.stockSet++
	}
	return nil
}

// ---- Export ----

func sendXLSX(w http.ResponseWriter, f *excelize.File, name string) error {
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	return f.Write(w)
}

func writeSheet(f *excelize.File, sheet string, headers []string, rows [][]any) {
	sw, _ := f.NewStreamWriter(sheet)
	style, _ := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"E8EEF5"}, Pattern: 1}})
	hdr := make([]any, len(headers))
	for i, h := range headers {
		hdr[i] = excelize.Cell{StyleID: style, Value: h}
	}
	sw.SetColWidth(1, len(headers), 16)
	sw.SetRow("A1", hdr)
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		sw.SetRow(cell, r)
	}
	sw.Flush()
	f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
	f.AutoFilter(sheet, "A1:"+mustCell(len(headers), len(rows)+1), nil)
}

func mustCell(col, row int) string {
	c, _ := excelize.CoordinatesToCellName(col, row)
	return c
}

// sheetName makes a valid, unique Excel sheet name.
func sheetName(name string, used map[string]bool) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`[]:*?/\`, r) {
			return '-'
		}
		return r
	}, name)
	if len([]rune(name)) > 28 {
		name = string([]rune(name)[:28])
	}
	if name == "" {
		name = "Sheet"
	}
	base, n := name, 2
	for used[strings.ToLower(name)] {
		name = fmt.Sprintf("%s %d", base, n)
		n++
	}
	used[strings.ToLower(name)] = true
	return name
}

// handleExportItems writes one sheet for stock items and one per asset category, like a typical register.
func (s *Server) handleExportItems(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "data.export"); err != nil {
		return err
	}
	locs, err := s.listLocations(a.ProjectID, false)
	if err != nil {
		return err
	}
	visible := []locationRow{}
	for _, l := range locs {
		if a.CanLocation(l.ID) {
			visible = append(visible, l)
		}
	}
	cats, _ := s.listCategories(a.ProjectID)
	catFields := map[int64][]FieldDef{}
	for _, c := range cats {
		catFields[c.ID] = c.Fields
	}
	fc, fa := itemFilter(a, "i")
	rows, err := s.DB.Query(`SELECT `+itemCols+` FROM items i LEFT JOIN categories c ON c.id=i.category_id WHERE i.project_id=? AND i.archived=0`+fc+
		` ORDER BY c.name COLLATE NOCASE, i.name COLLATE NOCASE`, append([]any{a.ProjectID}, fa...)...)
	if err != nil {
		return err
	}
	var items []*itemRow
	for rows.Next() {
		it, err := scanItem(rows)
		if err != nil {
			rows.Close()
			return err
		}
		items = append(items, it)
	}
	rows.Close()
	stock := map[[2]int64]float64{}
	srows, err := s.DB.Query(`SELECT s.item_id, s.location_id, s.qty FROM stock s JOIN items i ON i.id=s.item_id WHERE i.project_id=?`, a.ProjectID)
	if err != nil {
		return err
	}
	for srows.Next() {
		var i, l int64
		var q float64
		srows.Scan(&i, &l, &q)
		stock[[2]int64{i, l}] = q
	}
	srows.Close()
	where := func(it *itemRow) (string, string) {
		for _, l := range locs {
			if stock[[2]int64{it.ID, l.ID}] > 0 {
				if l.ParentID != nil {
					site := strings.SplitN(l.Path, " › ", 2)[0]
					return site, l.Name
				}
				return l.Name, ""
			}
		}
		return "", ""
	}
	customCols := func(list []*itemRow, catID *int64) ([]string, []string) {
		var keys, labels []string
		seen := map[string]bool{}
		if catID != nil {
			for _, f := range catFields[*catID] {
				if !a.Hides(f.Key) && !seen[f.Key] {
					seen[f.Key] = true
					keys, labels = append(keys, f.Key), append(labels, f.Label)
				}
			}
		}
		for _, it := range list {
			for k := range it.Custom {
				if !a.Hides(k) && !seen[k] {
					seen[k] = true
					keys, labels = append(keys, k), append(labels, strings.ReplaceAll(k, "_", " "))
				}
			}
		}
		return keys, labels
	}

	f := excelize.NewFile()
	defer f.Close()
	used := map[string]bool{}
	first := true
	addSheet := func(name string, headers []string, data [][]any) {
		sn := sheetName(name, used)
		if first {
			f.SetSheetName("Sheet1", sn)
			first = false
		} else {
			f.NewSheet(sn)
		}
		writeSheet(f, sn, headers, data)
	}

	// Stock items.
	var stockItems []*itemRow
	byCat := map[int64][]*itemRow{}
	var catOrder []int64
	for _, it := range items {
		if it.IsAsset {
			if _, ok := byCat[*it.CategoryID]; !ok {
				catOrder = append(catOrder, *it.CategoryID)
			}
			byCat[*it.CategoryID] = append(byCat[*it.CategoryID], it)
		} else {
			stockItems = append(stockItems, it)
		}
	}
	if len(stockItems) > 0 || len(catOrder) == 0 {
		keys, labels := customCols(stockItems, nil)
		headers := []string{"Code", "Name", "Category", "Unit"}
		if !a.Hides("barcode") {
			headers = append(headers, "Barcode")
		}
		if !a.Hides("cost") {
			headers = append(headers, "Cost")
		}
		if !a.Hides("price") {
			headers = append(headers, "Price")
		}
		headers = append(headers, "Reorder level", "Total qty")
		for _, l := range visible {
			headers = append(headers, "Qty: "+l.Path)
		}
		if !a.Hides("cost") {
			headers = append(headers, "Stock value")
		}
		headers = append(append(headers, labels...), "Description")
		var data [][]any
		for _, it := range stockItems {
			var total float64
			per := make([]any, len(visible))
			for i, l := range visible {
				q := stock[[2]int64{it.ID, l.ID}]
				per[i] = q
				total += q
			}
			row := []any{it.SKU, it.Name, it.Category, it.Unit}
			if !a.Hides("barcode") {
				row = append(row, it.Barcode)
			}
			if !a.Hides("cost") {
				row = append(row, it.Cost)
			}
			if !a.Hides("price") {
				row = append(row, it.Price)
			}
			row = append(append(row, it.ReorderLevel, total), per...)
			if !a.Hides("cost") {
				row = append(row, total*it.Cost)
			}
			for _, k := range keys {
				row = append(row, it.Custom[k])
			}
			data = append(data, append(row, it.Description))
		}
		addSheet("Stock", headers, data)
	}
	// One sheet per asset category.
	for _, cid := range catOrder {
		list := byCat[cid]
		keys, labels := customCols(list, &cid)
		headers := []string{"Asset ID", "Site", "Location / Department", "Brand", "Model"}
		if !a.Hides("serial") {
			headers = append(headers, "Serial No.")
		}
		headers = append(headers, "Status", "Condition", "Fault", "Fault date")
		headers = append(headers, labels...)
		if !a.Hides("purchase") {
			headers = append(headers, "Purchase date", "Warranty expiry")
		}
		if !a.Hides("cost") {
			headers = append(headers, "Cost")
		}
		if !a.Hides("assigned_to") {
			headers = append(headers, "Assigned to")
		}
		headers = append(headers, "Remarks")
		var data [][]any
		for _, it := range list {
			site, dept := where(it)
			row := []any{it.SKU, site, dept, it.Brand, it.Model}
			if !a.Hides("serial") {
				row = append(row, it.Serial)
			}
			row = append(row, assetStatuses[it.Status], assetConditions[it.Condition], it.Fault, it.FaultDate)
			for _, k := range keys {
				row = append(row, it.Custom[k])
			}
			if !a.Hides("purchase") {
				row = append(row, it.PurchaseDate, it.WarrantyExpiry)
			}
			if !a.Hides("cost") {
				row = append(row, it.Cost)
			}
			if !a.Hides("assigned_to") {
				row = append(row, it.AssignedTo)
			}
			data = append(data, append(row, it.Description))
		}
		addSheet(list[0].Category, headers, data)
	}
	p, _ := loadProject(s.DB, a.ProjectID)
	audit(s.DB, a.ProjectID, a.ID, "export", "", 0, fmt.Sprintf("Exported %d items to Excel", len(items)))
	return sendXLSX(w, f, fileSafe(p.Name)+"-inventory-"+time.Now().Format("2006-01-02")+".xlsx")
}

func fileSafe(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, s)
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.Trim(s, "-")
	if s == "" {
		return "stockroom"
	}
	return strings.ToLower(s)
}

func (s *Server) handleExportMovements(w http.ResponseWriter, r *http.Request, a *Access) error {
	if err := requirePerm(a, "data.export"); err != nil {
		return err
	}
	moves, err := s.movements(a, "1=1", nil, 100000)
	if err != nil {
		return err
	}
	headers := []string{"Date", "Type", "Code", "Item", "Quantity", "Unit", "From", "To", "By", "Approved by", "Reference", "Note"}
	var data [][]any
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	for _, m := range moves {
		t, _ := time.Parse(time.RFC3339, m.CreatedAt)
		data = append(data, []any{t.Local().Format("2006-01-02 15:04"), m.Type, m.ItemSKU, m.ItemName, m.Qty, m.Unit, str(m.From), str(m.To), str(m.User), str(m.ApprovedBy), m.Reference, m.Note})
	}
	f := excelize.NewFile()
	defer f.Close()
	f.SetSheetName("Sheet1", "History")
	writeSheet(f, "History", headers, data)
	audit(s.DB, a.ProjectID, a.ID, "export", "", 0, fmt.Sprintf("Exported %d history entries to Excel", len(moves)))
	return sendXLSX(w, f, "history-"+time.Now().Format("2006-01-02")+".xlsx")
}
