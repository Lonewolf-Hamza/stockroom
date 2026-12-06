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
	Synonyms   []string
}{
	{"name", "Item name", []string{"name", "item", "item name", "product", "product name", "description of goods", "title", "article"}},
	{"sku", "SKU / code", []string{"sku", "code", "item code", "product code", "part number", "part no", "part #", "ref", "reference", "article number", "model"}},
	{"barcode", "Barcode", []string{"barcode", "bar code", "ean", "upc", "gtin", "isbn"}},
	{"category", "Category", []string{"category", "type", "group", "family", "department", "class"}},
	{"location", "Location", []string{"location", "warehouse", "store", "shelf", "bin", "site", "branch", "room"}},
	{"qty", "Quantity in stock", []string{"qty", "quantity", "stock", "in stock", "on hand", "qty on hand", "balance", "count", "units", "available", "current stock"}},
	{"unit", "Unit", []string{"unit", "uom", "unit of measure", "units of measure"}},
	{"cost", "Cost", []string{"cost", "unit cost", "purchase price", "buy price", "cost price"}},
	{"price", "Selling price", []string{"price", "sale price", "selling price", "sell price", "retail price", "unit price", "mrp", "rate"}},
	{"reorder_level", "Reorder level", []string{"reorder", "reorder level", "reorder point", "min", "minimum", "min stock", "minimum stock", "par", "par level"}},
	{"description", "Description", []string{"description", "details", "notes", "remarks", "comment"}},
}

func guessField(header string) string {
	h := strings.ToLower(strings.TrimSpace(header))
	h = strings.Trim(h, ":#*")
	h = strings.TrimSpace(h)
	for _, f := range importFields {
		for _, s := range f.Synonyms {
			if h == s {
				return f.Key
			}
		}
	}
	return ""
}

func (s *Server) handleImportPreview(w http.ResponseWriter, r *http.Request, u *User) error {
	if u.Level("data.import") == None {
		return forbidden("You don't have permission to import. Ask the Owner for access.")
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
	name := strings.ToLower(hdr.Filename)
	var sheets []string
	var grid [][]string
	sheet := r.FormValue("sheet")
	switch {
	case strings.HasSuffix(name, ".csv"), strings.HasSuffix(name, ".tsv"), strings.HasSuffix(name, ".txt"):
		grid, err = readCSV(data)
	case strings.HasSuffix(name, ".xlsx"), strings.HasSuffix(name, ".xlsm"), strings.HasSuffix(name, ".xltx"):
		sheets, sheet, grid, err = readXLSX(data, sheet)
	case strings.HasSuffix(name, ".xls"):
		return bad("This is an old Excel file (.xls). Open it in Excel and choose File > Save As > Excel Workbook (.xlsx), then upload that.")
	default:
		return bad("Upload an Excel file (.xlsx) or a CSV file.")
	}
	if err != nil {
		return bad("The file couldn't be read: " + err.Error())
	}
	// The header row is the first row with at least two filled cells.
	start := -1
	for i, row := range grid {
		n := 0
		for _, c := range row {
			if strings.TrimSpace(c) != "" {
				n++
			}
		}
		if n >= 2 || (n == 1 && len(grid) > i+1) {
			start = i
			break
		}
	}
	if start < 0 {
		return bad("This sheet looks empty.")
	}
	headers := grid[start]
	width := len(headers)
	for _, row := range grid[start+1:] {
		if len(row) > width {
			width = len(row)
		}
	}
	for len(headers) < width {
		headers = append(headers, fmt.Sprintf("Column %d", len(headers)+1))
	}
	for i := range headers {
		headers[i] = strings.TrimSpace(headers[i])
		if headers[i] == "" {
			headers[i] = fmt.Sprintf("Column %d", i+1)
		}
	}
	rows := [][]string{}
	for _, row := range grid[start+1:] {
		empty := true
		for _, c := range row {
			if strings.TrimSpace(c) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		for len(row) < width {
			row = append(row, "")
		}
		rows = append(rows, row)
		if len(rows) > maxImportRows {
			return bad(fmt.Sprintf("That's more than %d rows. Split the file and import it in parts.", maxImportRows))
		}
	}
	mapping := make([]string, width)
	used := map[string]bool{}
	for i, h := range headers {
		if g := guessField(h); g != "" && !used[g] {
			mapping[i] = g
			used[g] = true
		}
	}
	fields := []map[string]string{}
	for _, f := range importFields {
		fields = append(fields, map[string]string{"key": f.Key, "label": f.Label})
	}
	writeJSON(w, 200, map[string]any{"sheets": sheets, "sheet": sheet, "headers": headers, "rows": rows, "mapping": mapping, "fields": fields})
	return nil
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

func readXLSX(data []byte, want string) (sheets []string, sheet string, grid [][]string, err error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, "", nil, err
	}
	defer f.Close()
	sheets = f.GetSheetList()
	sheet = want
	if idx, _ := f.GetSheetIndex(sheet); sheet == "" || idx < 0 {
		sheet = ""
		for _, sh := range sheets {
			rows, _ := f.GetRows(sh)
			if len(rows) > 0 {
				sheet = sh
				break
			}
		}
		if sheet == "" && len(sheets) > 0 {
			sheet = sheets[0]
		}
	}
	grid, err = f.GetRows(sheet)
	return sheets, sheet, grid, err
}

type ImportRow struct {
	Name         string            `json:"name"`
	SKU          string            `json:"sku"`
	Barcode      string            `json:"barcode"`
	Category     string            `json:"category"`
	Location     string            `json:"location"`
	Qty          string            `json:"qty"`
	Unit         string            `json:"unit"`
	Cost         string            `json:"cost"`
	Price        string            `json:"price"`
	ReorderLevel string            `json:"reorder_level"`
	Description  string            `json:"description"`
	Custom       map[string]string `json:"custom"` // label -> value
}

var numClean = regexp.MustCompile(`[^0-9.\-]`)

// parseNum reads numbers the way people type them in spreadsheets: "$1,200.50", "12 pcs", "(5)".
func parseNum(s string) (float64, bool, error) {
	s = strings.TrimSpace(s)
	if s == "" {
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

func runImport(c *actionCtx, payload json.RawMessage) (any, string, error) {
	var in struct {
		Rows           []ImportRow `json:"rows"`
		UpdateExisting bool        `json:"update_existing"`
		FileName       string      `json:"file_name"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return nil, "", bad("The import could not be read.")
	}
	if len(in.Rows) == 0 {
		return nil, "", bad("There are no rows to import.")
	}
	if len(in.Rows) > maxImportRows {
		return nil, "", bad(fmt.Sprintf("Import at most %d rows at a time.", maxImportRows))
	}
	catIDs := map[string]int64{}
	locIDs := map[string]int64{}
	var created, updated, skipped, stockSet int
	var defaultLoc int64
	c.tx.QueryRow(`SELECT id FROM locations WHERE archived=0 ORDER BY id LIMIT 1`).Scan(&defaultLoc)

	category := func(name string) (int64, error) {
		key := strings.ToLower(name)
		if id, ok := catIDs[key]; ok {
			return id, nil
		}
		var id int64
		err := c.tx.QueryRow(`SELECT id FROM categories WHERE name=?`, name).Scan(&id)
		if err == sql.ErrNoRows {
			res, err := c.tx.Exec(`INSERT INTO categories(name) VALUES(?)`, name)
			if err != nil {
				return 0, err
			}
			id, _ = res.LastInsertId()
		} else if err != nil {
			return 0, err
		}
		catIDs[key] = id
		return id, nil
	}
	location := func(name string) (int64, error) {
		key := strings.ToLower(name)
		if id, ok := locIDs[key]; ok {
			return id, nil
		}
		var id int64
		var archived bool
		err := c.tx.QueryRow(`SELECT id, archived FROM locations WHERE name=?`, name).Scan(&id, &archived)
		if err == sql.ErrNoRows {
			res, err := c.tx.Exec(`INSERT INTO locations(name) VALUES(?)`, name)
			if err != nil {
				return 0, err
			}
			id, _ = res.LastInsertId()
		} else if err != nil {
			return 0, err
		} else if archived {
			return 0, bad("Location " + name + " is no longer in use.")
		}
		if !c.actor.CanLocation(id) {
			return 0, forbidden("You don't have access to " + name + ".")
		}
		locIDs[key] = id
		return id, nil
	}
	addFieldDefs := func(catID int64, labels []string) {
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
				defs = append(defs, FieldDef{Key: k, Label: l, Type: "text"})
				have[k] = true
				changed = true
			}
		}
		if changed {
			nj, _ := json.Marshal(defs)
			c.tx.Exec(`UPDATE categories SET fields=? WHERE id=?`, string(nj), catID)
		}
	}

	for i, row := range in.Rows {
		line := i + 1
		fail := func(msg string) error { return bad(fmt.Sprintf("Row %d: %s", line, msg)) }
		row.Name = strings.TrimSpace(row.Name)
		row.SKU = strings.TrimSpace(row.SKU)
		if row.Name == "" && row.SKU == "" {
			skipped++
			continue
		}
		qty, hasQty, err := parseNum(row.Qty)
		if err != nil {
			return nil, "", fail(err.Error())
		}
		cost, hasCost, err := parseNum(row.Cost)
		if err != nil {
			return nil, "", fail(err.Error())
		}
		price, hasPrice, err := parseNum(row.Price)
		if err != nil {
			return nil, "", fail(err.Error())
		}
		reorder, hasReorder, err := parseNum(row.ReorderLevel)
		if err != nil {
			return nil, "", fail(err.Error())
		}
		if cost < 0 || price < 0 || reorder < 0 {
			return nil, "", fail("prices and reorder levels can't be negative")
		}
		var catID *int64
		if cn := strings.TrimSpace(row.Category); cn != "" {
			id, err := category(cn)
			if err != nil {
				return nil, "", err
			}
			catID = &id
		}
		custom := map[string]string{}
		var labels []string
		for l, v := range row.Custom {
			if k := fieldKey(l); k != "" && strings.TrimSpace(v) != "" {
				custom[k] = strings.TrimSpace(v)
				labels = append(labels, strings.TrimSpace(l))
			}
		}
		if catID != nil && len(labels) > 0 {
			addFieldDefs(*catID, labels)
		}

		// Find an existing item: by SKU, or by name when the row has no SKU.
		var itemID int64
		var findErr error
		if row.SKU != "" {
			findErr = c.tx.QueryRow(`SELECT id FROM items WHERE sku=?`, row.SKU).Scan(&itemID)
		} else {
			findErr = c.tx.QueryRow(`SELECT id FROM items WHERE name=? COLLATE NOCASE AND archived=0 ORDER BY id LIMIT 1`, row.Name).Scan(&itemID)
		}
		if findErr != nil && findErr != sql.ErrNoRows {
			return nil, "", findErr
		}
		t := now()
		if itemID == 0 {
			name := row.Name
			if name == "" {
				name = row.SKU
			}
			unit := strings.TrimSpace(row.Unit)
			if unit == "" {
				unit = "pcs"
			}
			cj, _ := json.Marshal(custom)
			res, err := c.tx.Exec(`INSERT INTO items(sku,name,description,category_id,unit,barcode,cost,price,reorder_level,custom,created_at,updated_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, nullStr(row.SKU), name, strings.TrimSpace(row.Description), catID, unit,
				strings.TrimSpace(row.Barcode), cost, price, reorder, string(cj), t, t)
			if err != nil {
				return nil, "", fail(err.Error())
			}
			itemID, _ = res.LastInsertId()
			created++
		} else if in.UpdateExisting {
			it, err := getItem(c.tx, itemID)
			if err != nil {
				return nil, "", err
			}
			if row.Name != "" {
				it.Name = row.Name
			}
			if v := strings.TrimSpace(row.Description); v != "" {
				it.Description = v
			}
			if v := strings.TrimSpace(row.Barcode); v != "" {
				it.Barcode = v
			}
			if v := strings.TrimSpace(row.Unit); v != "" {
				it.Unit = v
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
			_, err = c.tx.Exec(`UPDATE items SET name=?,description=?,category_id=?,unit=?,barcode=?,cost=?,price=?,reorder_level=?,custom=?,archived=0,updated_at=? WHERE id=?`,
				it.Name, it.Description, it.CategoryID, it.Unit, it.Barcode, it.Cost, it.Price, it.ReorderLevel, string(cj), t, itemID)
			if err != nil {
				return nil, "", err
			}
			updated++
		} else {
			skipped++
			continue
		}

		if hasQty {
			if qty < 0 {
				return nil, "", fail("stock quantity can't be negative")
			}
			locID := defaultLoc
			if ln := strings.TrimSpace(row.Location); ln != "" {
				if locID, err = location(ln); err != nil {
					return nil, "", fail(err.Error())
				}
			}
			if locID == 0 {
				return nil, "", fail("add a location first, or include a Location column")
			}
			if !c.actor.CanLocation(locID) {
				return nil, "", fail("you don't have access to that location")
			}
			cur := c.qtyAt(itemID, locID)
			if delta := qty - cur; delta != 0 {
				if _, err := c.tx.Exec(`INSERT INTO stock(item_id,location_id,qty) VALUES(?,?,?) ON CONFLICT(item_id,location_id) DO UPDATE SET qty=excluded.qty`, itemID, locID, qty); err != nil {
					return nil, "", err
				}
				note := "Imported from spreadsheet"
				if in.FileName != "" {
					note = "Imported from " + in.FileName
				}
				if err := c.movement(itemID, "import", 0, locID, delta, note, ""); err != nil {
					return nil, "", err
				}
			}
			stockSet++
		}
	}
	src := "a spreadsheet"
	if in.FileName != "" {
		src = in.FileName
	}
	summary := fmt.Sprintf("Import %d rows from %s: %d new items, %d updated, %d skipped, stock set on %d", len(in.Rows), src, created, updated, skipped, stockSet)
	return map[string]int{"created": created, "updated": updated, "skipped": skipped, "stock_set": stockSet}, summary, nil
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
}

func (s *Server) handleExportItems(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "data.export"); err != nil {
		return err
	}
	costs := u.Can("costs.view")
	locs, err := s.listLocations(false)
	if err != nil {
		return err
	}
	visible := []locationRow{}
	for _, l := range locs {
		if u.CanLocation(l.ID) {
			visible = append(visible, l)
		}
	}
	// Collect every custom field key in use, so each gets a column.
	cats, _ := s.listCategories()
	labels := map[string]string{}
	var customKeys []string
	for _, c := range cats {
		for _, f := range c.Fields {
			if _, ok := labels[f.Key]; !ok {
				labels[f.Key] = f.Label
				customKeys = append(customKeys, f.Key)
			}
		}
	}
	rows, err := s.DB.Query(`SELECT ` + itemCols + ` FROM items i LEFT JOIN categories c ON c.id=i.category_id WHERE i.archived=0 ORDER BY i.name COLLATE NOCASE`)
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
		for k := range it.Custom {
			if _, ok := labels[k]; !ok {
				labels[k] = k
				customKeys = append(customKeys, k)
			}
		}
	}
	rows.Close()
	stock := map[[2]int64]float64{}
	srows, err := s.DB.Query(`SELECT item_id, location_id, qty FROM stock`)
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

	headers := []string{"SKU", "Name", "Category", "Unit", "Barcode"}
	if costs {
		headers = append(headers, "Cost")
	}
	headers = append(headers, "Price", "Reorder level", "Total qty")
	for _, l := range visible {
		headers = append(headers, "Qty: "+l.Name)
	}
	if costs {
		headers = append(headers, "Stock value")
	}
	for _, k := range customKeys {
		headers = append(headers, labels[k])
	}
	headers = append(headers, "Description")
	var data [][]any
	for _, it := range items {
		var total float64
		per := make([]any, len(visible))
		for i, l := range visible {
			q := stock[[2]int64{it.ID, l.ID}]
			per[i] = q
			total += q
		}
		row := []any{it.SKU, it.Name, it.Category, it.Unit, it.Barcode}
		if costs {
			row = append(row, it.Cost)
		}
		row = append(row, it.Price, it.ReorderLevel, total)
		row = append(row, per...)
		if costs {
			row = append(row, total*it.Cost)
		}
		for _, k := range customKeys {
			row = append(row, it.Custom[k])
		}
		row = append(row, it.Description)
		data = append(data, row)
	}
	f := excelize.NewFile()
	defer f.Close()
	f.SetSheetName("Sheet1", "Inventory")
	writeSheet(f, "Inventory", headers, data)
	audit(s.DB, u.ID, "export", "", 0, fmt.Sprintf("Exported %d items to Excel", len(items)))
	return sendXLSX(w, f, "inventory-"+time.Now().Format("2006-01-02")+".xlsx")
}

func (s *Server) handleExportMovements(w http.ResponseWriter, r *http.Request, u *User) error {
	if err := requirePerm(u, "data.export"); err != nil {
		return err
	}
	moves, err := s.movements(u, "1=1", nil, 100000)
	if err != nil {
		return err
	}
	headers := []string{"Date", "Type", "SKU", "Item", "Quantity", "Unit", "From", "To", "By", "Approved by", "Reference", "Note"}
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
	f.SetSheetName("Sheet1", "Stock history")
	writeSheet(f, "Stock history", headers, data)
	audit(s.DB, u.ID, "export", "", 0, fmt.Sprintf("Exported %d stock movements to Excel", len(moves)))
	return sendXLSX(w, f, "stock-history-"+time.Now().Format("2006-01-02")+".xlsx")
}

func (s *Server) handleImportTemplate(w http.ResponseWriter, r *http.Request, u *User) error {
	f := excelize.NewFile()
	defer f.Close()
	f.SetSheetName("Sheet1", "Items")
	writeSheet(f, "Items", []string{"SKU", "Name", "Category", "Location", "Quantity", "Unit", "Cost", "Price", "Reorder level", "Barcode", "Description"}, [][]any{
		{"GLV-M", "Nitrile gloves, medium", "Safety", "Main", 120, "box", 4.5, 9.99, 20, "8901234567890", "Box of 100"},
		{"BLT-10", "Hex bolt M10 x 50", "Hardware", "Main", 850, "pcs", 0.12, 0.35, 200, "", ""},
	})
	return sendXLSX(w, f, "stockroom-import-template.xlsx")
}
