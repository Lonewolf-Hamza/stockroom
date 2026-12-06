package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/xuri/excelize/v2"
)

// previewFile uploads a file to the import preview, with optional header rows per sheet.
func previewFile(t *testing.T, c *client, name string, data []byte, headerRows map[string]int) []sheetPreview {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	if headerRows != nil {
		b, _ := json.Marshal(headerRows)
		mw.WriteField("header_rows", string(b))
	}
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+c.p("/import/preview"), &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Stockroom", "1")
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("preview: %d %s", res.StatusCode, b)
	}
	var out struct{ Sheets []sheetPreview }
	json.NewDecoder(res.Body).Decode(&out)
	return out.Sheets
}

func TestImportTemplateRoundTrip(t *testing.T) {
	_, _, admin, _ := setup(t)
	req, _ := http.NewRequest("GET", admin.base+admin.p("/import/template.xlsx"), nil)
	res, err := admin.hc.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("template: %v %v", err, res.StatusCode)
	}
	data, _ := io.ReadAll(res.Body)
	res.Body.Close()

	// The workbook opens on the instructions and has drop-downs and notes.
	xf, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got := xf.GetSheetList(); fmt.Sprint(got) != "[How to fill this in Stock items Laptops Column guide]" {
		t.Fatalf("sheets: %v", got)
	}
	if xf.GetActiveSheetIndex() != 0 {
		t.Fatal("should open on the instructions")
	}
	dvs, _ := xf.GetDataValidations("Laptops")
	if len(dvs) < 2 {
		t.Fatalf("Laptops should have drop-downs, got %d", len(dvs))
	}
	comments, _ := xf.GetComments("Stock items")
	if len(comments) < 5 {
		t.Fatalf("headings should have notes, got %d", len(comments))
	}
	xf.Close()

	// Uploaded as it is, only the example sheets are read, with every heading recognised.
	sheets := previewFile(t, admin, "stockroom-import-template.xlsx", data, nil)
	if len(sheets) != 2 || sheets[0].Name != "Stock items" || sheets[1].Name != "Laptops" {
		t.Fatalf("preview sheets: %+v", sheets)
	}
	if sheets[0].Kind != "stock" || sheets[1].Kind != "asset" || len(sheets[0].Rows) != 3 || len(sheets[1].Rows) != 2 {
		t.Fatalf("kinds/rows: %s %d, %s %d", sheets[0].Kind, len(sheets[0].Rows), sheets[1].Kind, len(sheets[1].Rows))
	}
	for _, s := range sheets {
		for i, h := range s.Headers {
			custom := h == "Processor" || h == "RAM" || h == "Storage"
			if custom && s.Mapping[i] != "custom" || !custom && (s.Mapping[i] == "" || s.Mapping[i] == "custom") {
				t.Errorf("%s: %q read as %q", s.Name, h, s.Mapping[i])
			}
		}
	}

	// And it imports, with the drop-down values understood.
	toRows := func(p sheetPreview) []map[string]any {
		var out []map[string]any
		for _, r := range p.Rows {
			o := map[string]any{}
			custom := map[string]string{}
			for i, m := range p.Mapping {
				if m == "custom" {
					custom[p.Headers[i]] = r[i]
				} else if m != "" {
					o[m] = r[i]
				}
			}
			o["custom"] = custom
			out = append(out, o)
		}
		return out
	}
	body := map[string]any{"update_existing": true, "sheets": []map[string]any{
		{"category": "Stock items", "kind": "stock", "rows": toRows(sheets[0])},
		{"category": "Laptops", "kind": "asset", "fields": []string{"Processor", "RAM", "Storage"}, "rows": toRows(sheets[1])},
	}}
	r := admin.must("POST", admin.p("/import"), body, 200)["result"].(map[string]any)
	if r["created"].(float64) != 5 || r["skipped"].(float64) != 0 {
		t.Fatalf("import: %v", r)
	}
	items := admin.must("GET", admin.p("/items?q=LT-002"), nil, 200)["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("LT-002 not found: %v", items)
	}
	it := items[0].(map[string]any)
	if it["status"] != "in_stock" || it["condition"] != "not_working" {
		t.Fatalf("drop-down values not understood: status=%v condition=%v", it["status"], it["condition"])
	}
}

func TestImportChooseHeaderRow(t *testing.T) {
	_, _, admin, _ := setup(t)
	// The guess picks the fullest row near the top, which here is a row of totals, not the headings.
	f := excelize.NewFile()
	grid := [][]any{
		{"Stationery", "", "", "", "", ""},
		{"Totals", 10, 20, 30, 40, 50},
		{"Item", "Qty", "Unit"},
		{"Pens", 10, "box"},
		{"Paper A4", 20, "ream"},
	}
	for i, r := range grid {
		f.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+1), &r)
	}
	var xb bytes.Buffer
	f.Write(&xb)

	s := previewFile(t, admin, "stationery.xlsx", xb.Bytes(), nil)[0]
	if s.HeaderRow != 1 || s.Headers[0] != "Totals" {
		t.Fatalf("expected the wrong guess first: row %d %v", s.HeaderRow, s.Headers)
	}
	if len(s.Top) != 5 || s.Top[2][0] != "Item" {
		t.Fatalf("top rows for choosing: %v", s.Top)
	}

	// Choosing row 3 (index 2) reads the right headings and rows.
	s = previewFile(t, admin, "stationery.xlsx", xb.Bytes(), map[string]int{"Sheet1": 2})[0]
	if s.HeaderRow != 2 || fmt.Sprint(s.Headers) != "[Item Qty Unit]" || fmt.Sprint(s.Mapping) != "[name qty unit]" || len(s.Rows) != 2 {
		t.Fatalf("chosen header row: row %d headers %v mapping %v rows %v", s.HeaderRow, s.Headers, s.Mapping, s.Rows)
	}

	// A chosen row with nothing under it still shows the sheet, so another row can be picked.
	s = previewFile(t, admin, "stationery.xlsx", xb.Bytes(), map[string]int{"Sheet1": 4})[0]
	if s.HeaderRow != 4 || len(s.Rows) != 0 {
		t.Fatalf("last row as headings: row %d rows %d", s.HeaderRow, len(s.Rows))
	}
	// An empty or out-of-range choice falls back to the guess.
	s = previewFile(t, admin, "stationery.xlsx", xb.Bytes(), map[string]int{"Sheet1": 99})[0]
	if s.HeaderRow != 1 {
		t.Fatalf("out of range should fall back: %d", s.HeaderRow)
	}
}
