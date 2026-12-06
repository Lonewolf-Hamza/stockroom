package app

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/xuri/excelize/v2"
)

// The import template: a workbook that shows how to lay out a sheet for import, with instructions,
// examples, notes on every heading, drop-down lists and a guide to every column name Stockroom knows.

const (
	helpSheet  = "How to fill this in"
	guideSheet = "Column guide"
)

// isTemplateHelpSheet reports whether a sheet is one of the template's help sheets, which are never imported.
func isTemplateHelpSheet(name string) bool {
	n := strings.ToLower(strings.TrimSpace(name))
	return n == strings.ToLower(helpSheet) || n == strings.ToLower(guideSheet)
}

// What each field means, for the notes on the headings and the column guide.
var importFieldHelp = map[string]string{
	"name":            "What the item is called, e.g. Nitrile gloves, medium. Needed unless there's a code, model or serial.",
	"sku":             "Your code for the item or asset tag, e.g. GLV-M or LT-001. Re-importing matches on this, so keep it unique.",
	"barcode":         "The number printed under the barcode. Scanners find the item by it.",
	"category":        "Group the item belongs to. Leave it out to use the sheet's name as the category.",
	"site":            "Office, branch or warehouse. New sites are created for you.",
	"location":        "Room, store or department inside the site. New ones are created for you.",
	"qty":             "How many you have now (stock only). Numbers only.",
	"unit":            "How you count it: pcs, box, kg, m…",
	"cost":            "What you pay for one. Numbers only, no currency sign needed.",
	"price":           "What you sell one for. Numbers only.",
	"reorder_level":   "Warn me when stock falls to this number.",
	"description":     "Any notes or remarks.",
	"brand":           "Maker, e.g. Dell, HP, Cisco.",
	"model":           "Model name or number, e.g. Latitude 5440.",
	"serial":          "The serial number on the device. Re-importing also matches on this.",
	"status":          "Pick from the list: In stock, Deployed, Under repair, Reserved, Disposed.",
	"condition":       "Pick from the list: Working, Partially working, Not working, Not tested.",
	"fault":           "What's wrong with it, if anything.",
	"fault_date":      "When the fault started. Date, e.g. 2026-03-01.",
	"assigned_to":     "Who has it. If it matches a team member's name, it's linked to them.",
	"purchase_date":   "When it was bought. Date, e.g. 2026-03-01.",
	"warranty_expiry": "When the warranty ends. Date, e.g. 2029-03-01.",
}

var statusLabels = []string{"In stock", "Deployed", "Under repair", "Reserved", "Disposed"}
var conditionLabels = []string{"Working", "Partially working", "Not working", "Not tested"}

// templateColumn is one column of an example sheet: its heading, the field it's read as
// ("" for an extra column of your own), and what to check when someone types in it.
type templateColumn struct {
	Header, Field string
	Required      bool
	Width         float64
}

func (s *Server) handleImportTemplate(w http.ResponseWriter, r *http.Request, a *Access) error {
	f := excelize.NewFile()
	defer f.Close()
	st := newTemplateStyles(f)

	// 1. Instructions, shown first.
	f.SetSheetName("Sheet1", helpSheet)
	writeHelpSheet(f, st)

	// 2. Stock: things counted in quantities.
	f.NewSheet("Stock items")
	writeExampleSheet(f, st, "Stock items", []templateColumn{
		{"Code", "sku", false, 12}, {"Name", "name", true, 30}, {"Site", "site", false, 16}, {"Location", "location", false, 16},
		{"Quantity", "qty", false, 11}, {"Unit", "unit", false, 9}, {"Cost", "cost", false, 10}, {"Price", "price", false, 10},
		{"Reorder level", "reorder_level", false, 14}, {"Barcode", "barcode", false, 17}, {"Description", "description", false, 28},
	}, [][]any{
		{"GLV-M", "Nitrile gloves, medium", "Head Office", "Store room", 120, "box", 4.5, 9.99, 20, "8901234567890", "Box of 100"},
		{"BLT-10", "Hex bolt M10 x 50", "Head Office", "Store room", 850, "pcs", 0.12, 0.35, 200, "", ""},
		{"TNR-05A", "Printer toner 05A", "North Branch", "IT store", 6, "pcs", 38, 0, 2, "", "For LaserJet P2035"},
	})

	// 3. Equipment: things tracked one by one. Processor, RAM and Storage show extra columns of your own.
	f.NewSheet("Laptops")
	writeExampleSheet(f, st, "Laptops", []templateColumn{
		{"Asset ID", "sku", true, 11}, {"Site", "site", false, 14}, {"Location / Department", "location", false, 21},
		{"Brand", "brand", false, 10}, {"Model", "model", true, 18}, {"Serial No.", "serial", false, 14},
		{"Stock Status", "status", false, 14}, {"Working Condition", "condition", false, 18}, {"Fault Description", "fault", false, 20},
		{"Processor", "", false, 17}, {"RAM", "", false, 8}, {"Storage", "", false, 12},
		{"Purchase Date", "purchase_date", false, 14}, {"Warranty Expiry", "warranty_expiry", false, 15},
		{"Assigned To / Used By", "assigned_to", false, 21}, {"Remarks", "description", false, 20},
	}, [][]any{
		{"LT-001", "Head Office", "Accounts", "Dell", "Latitude 5440", "8L7LZ93", "Deployed", "Working", "", "Core i5 13th Gen", "16 GB", "512 GB SSD", "2026-03-01", "2029-03-01", "Ayesha Khan", ""},
		{"LT-002", "Head Office", "IT Office", "HP", "ProBook 450 G9", "5CD2391XQV", "In stock", "Not working", "Screen flickers", "Core i5 12th Gen", "8 GB", "256 GB SSD", "2025-08-15", "", "", "Spare"},
	})

	// 4. Every column name Stockroom recognises.
	f.NewSheet(guideSheet)
	writeGuideSheet(f, st)

	f.SetActiveSheet(0)
	return sendXLSX(w, f, "stockroom-import-template.xlsx")
}

type templateStyles struct {
	title, heading, text, required, header, example, guideHead, wrap int
}

func newTemplateStyles(f *excelize.File) templateStyles {
	mk := func(s *excelize.Style) int { id, _ := f.NewStyle(s); return id }
	border := []excelize.Border{{Type: "bottom", Color: "B8C4D2", Style: 1}}
	return templateStyles{
		title:     mk(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 18, Color: "1F3A5F"}}),
		heading:   mk(&excelize.Style{Font: &excelize.Font{Bold: true, Size: 12, Color: "1F3A5F"}}),
		text:      mk(&excelize.Style{Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"}}),
		wrap:      mk(&excelize.Style{Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"}, Border: []excelize.Border{{Type: "bottom", Color: "E3E8EE", Style: 1}}}),
		header:    mk(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"E8EEF5"}, Pattern: 1}, Border: border}),
		required:  mk(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"2F6FB2"}, Pattern: 1}, Border: border}),
		example:   mk(&excelize.Style{Font: &excelize.Font{Italic: true, Color: "6B7785"}}),
		guideHead: mk(&excelize.Style{Font: &excelize.Font{Bold: true, Color: "FFFFFF"}, Fill: excelize.Fill{Type: "pattern", Color: []string{"1F3A5F"}, Pattern: 1}, Alignment: &excelize.Alignment{Vertical: "center"}}),
	}
}

func writeHelpSheet(f *excelize.File, st templateStyles) {
	sh := helpSheet
	f.SetColWidth(sh, "A", "A", 4)
	f.SetColWidth(sh, "B", "B", 100)
	lines := []struct {
		text  string
		style int
	}{
		{"Importing your inventory into Stockroom", st.title},
		{"", 0},
		{"How it works", st.heading},
		{"Each sheet in your workbook becomes a category in Stockroom (for example Laptops, Printers, Stationery). The sheet's name is the category's name.", st.text},
		{"Row 1 of each sheet holds the column headings. Every row under it is one item.", st.text},
		{"You don't have to use this template. Stockroom reads your own workbook too: on the Import page you can choose which row has the headings and what each column means.", st.text},
		{"", 0},
		{"Step by step", st.heading},
		{"1.  Pick the example sheet that's closest to what you track: \"Stock items\" for things you count (gloves, bolts, toner), \"Laptops\" for things you track one by one (laptops, printers, tools).", st.text},
		{"2.  Rename the sheet to your category, e.g. right-click \"Laptops\" > Rename > \"Printers\". Copy a sheet for each category you have.", st.text},
		{"3.  Delete the grey example rows and type or paste your own items, one per row.", st.text},
		{"4.  Blue headings need something in them (an item name, or an Asset ID / model). The others are optional: delete columns you don't need.", st.text},
		{"5.  Add your own columns if you need them (e.g. RAM, IP address, Colour). They become extra fields of that category.", st.text},
		{"6.  Save the file as Excel Workbook (.xlsx). In Stockroom, open Import from Excel, drop the file in, check the preview, and press Import.", st.text},
		{"", 0},
		{"Good to know", st.heading},
		{"Click a heading to read what goes in it. Status and Condition have drop-down lists. Quantity, Cost and Price only accept numbers.", st.text},
		{"Dates can be typed as 2026-03-01, 01/03/2026 or 1-Mar-2026.", st.text},
		{"Importing the same file again updates the items that are already there (matched by Code / Asset ID or serial number) instead of adding them twice.", st.text},
		{"Sites and locations that don't exist yet are created for you.", st.text},
		{"Your own heading names work too: Qty, On hand, S/N, Make… The \"Column guide\" sheet lists every name Stockroom recognises.", st.text},
		{"This sheet and the Column guide are never imported.", st.text},
	}
	for i, l := range lines {
		cell := fmt.Sprintf("B%d", i+1)
		f.SetCellValue(sh, cell, l.text)
		if l.style != 0 {
			f.SetCellStyle(sh, cell, cell, l.style)
		}
	}
	f.SetRowHeight(sh, 1, 30)
}

func writeExampleSheet(f *excelize.File, st templateStyles, sh string, cols []templateColumn, rows [][]any) {
	const lastRow = 2000 // checks and drop-downs reach this far down
	for i, c := range cols {
		cell := mustCell(i+1, 1)
		f.SetCellValue(sh, cell, c.Header)
		style := st.header
		if c.Required {
			style = st.required
		}
		f.SetCellStyle(sh, cell, cell, style)
		col, _ := excelize.ColumnNumberToName(i + 1)
		f.SetColWidth(sh, col, col, c.Width)

		note := importFieldHelp[c.Field]
		if c.Field == "" {
			note = "An extra column of your own. It becomes a field of this category. Rename or delete it as you like."
		}
		if c.Required {
			note += " (Blue heading: fill this in.)"
		}
		f.AddComment(sh, excelize.Comment{Cell: cell, Author: "Stockroom", Paragraph: []excelize.RichTextRun{{Text: note}}})

		rng := fmt.Sprintf("%s2:%s%d", col, col, lastRow)
		switch c.Field {
		case "status", "condition":
			list := statusLabels
			if c.Field == "condition" {
				list = conditionLabels
			}
			dv := excelize.NewDataValidation(true)
			dv.Sqref = rng
			dv.SetDropList(list)
			dv.SetError(excelize.DataValidationErrorStyleWarning, c.Header, "Choose one of: "+strings.Join(list, ", ")+".")
			f.AddDataValidation(sh, dv)
		case "qty", "cost", "price", "reorder_level":
			dv := excelize.NewDataValidation(true)
			dv.Sqref = rng
			dv.SetRange(0, 1000000000, excelize.DataValidationTypeDecimal, excelize.DataValidationOperatorBetween)
			dv.SetError(excelize.DataValidationErrorStyleStop, c.Header, "Type a number, without a currency sign or units.")
			f.AddDataValidation(sh, dv)
		}
	}
	for i, r := range rows {
		cell := mustCell(1, i+2)
		f.SetSheetRow(sh, cell, &r)
		f.SetCellStyle(sh, cell, mustCell(len(cols), i+2), st.example)
	}
	f.SetPanes(sh, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
}

func writeGuideSheet(f *excelize.File, st templateStyles) {
	sh := guideSheet
	heads := []string{"Heading", "What goes in it", "Used for", "Also recognised as"}
	widths := []float64{22, 62, 16, 70}
	for i, hd := range heads {
		cell := mustCell(i+1, 1)
		f.SetCellValue(sh, cell, hd)
		f.SetCellStyle(sh, cell, cell, st.guideHead)
		col, _ := excelize.ColumnNumberToName(i + 1)
		f.SetColWidth(sh, col, col, widths[i])
	}
	f.SetRowHeight(sh, 1, 22)
	for i, fd := range importFields {
		row := i + 2
		usedFor := "Stock and equipment"
		if fd.Asset {
			usedFor = "Equipment"
		}
		if fd.Key == "qty" || fd.Key == "reorder_level" {
			usedFor = "Stock"
		}
		f.SetSheetRow(sh, mustCell(1, row), &[]any{fd.Label, importFieldHelp[fd.Key], usedFor, strings.Join(fd.Synonyms, ", ")})
		f.SetCellStyle(sh, mustCell(1, row), mustCell(4, row), st.wrap)
	}
	extra := len(importFields) + 3
	f.SetCellValue(sh, mustCell(1, extra), "Any other heading")
	f.SetCellValue(sh, mustCell(2, extra), "Becomes an extra field of the category (RAM, IP address, Colour…). Capital letters, extra spaces and a trailing : or * don't matter.")
	f.SetCellStyle(sh, mustCell(1, extra), mustCell(4, extra), st.wrap)
	f.SetPanes(sh, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
}
