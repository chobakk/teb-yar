package xlsx

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestRoundTrip(t *testing.T) {
	cols := []Column{{"نام کالا", Text}, {"بارکد", "badge"}, {"قیمت", Money}, {"موجودی", Qty}, {"تخفیف", Percent}, {"ردیف", Num}}
	rows := [][]any{
		{"فشارسنج", "0626000000001", int64(125_000_000), 2500, json.Number("1000"), 1.0},
		{"=1+1", "1E5", int64(-15), 3000.0, 950, nil},
		{"کوتاه", 1e7},
	}
	var buf bytes.Buffer
	if err := Write(&buf, "کالاها [1/2]", cols, rows, Options{MoneyDivisor: 10}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	got, err := Read(bytes.NewReader(data), "")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"نام کالا", "بارکد", "قیمت", "موجودی", "تخفیف", "ردیف"},
		{"فشارسنج", "0626000000001", "12500000", "2.5", "0.1", "1"},
		{"=1+1", "1E5", "-1.5", "3", "0.095"},
		{"کوتاه", "10000000"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}

	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	if sheet != "کالاها -1-2-" {
		t.Errorf("sheet name %q", sheet)
	}
	shown, _ := f.GetRows(sheet)
	if s := strings.Join(shown[1][2:], "|"); s != "12,500,000|2.5|10%|1" {
		t.Errorf("formatted row: %s", s)
	}
	if v, err := f.GetSheetView(sheet, 0); err != nil || !*v.RightToLeft {
		t.Error("sheet is not right to left")
	}
	if p, err := f.GetPanes(sheet); err != nil || !p.Freeze || p.YSplit != 1 {
		t.Error("header is not frozen")
	}
	if formula, _ := f.GetCellFormula(sheet, "A3"); formula != "" {
		t.Error("text became a formula")
	}
}

func TestReadImport(t *testing.T) {
	f := excelize.NewFile()
	f.NewSheet("دوم")
	f.SetSheetRow("دوم", "A1", &[]any{"كيف پزشكي", "۱۲۵٬۰۰۰", "۱۲٫۵", "۱۴۰۳/۰۵/۰۱", "مدل ۳", "1,250,000", "1,5", 6260000000000.0, " ۰۲۱-۱۲۳ "})
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	got, err := Read(&buf, "")
	want := [][]string{{"کیف پزشکی", "125000", "12.5", "1403/05/01", "مدل ۳", "1250000", "1,5", "6260000000000", "021-123"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q %v\nwant %q", got, err, want)
	}
}

func TestReadRejects(t *testing.T) {
	if _, err := Read(strings.NewReader("not a workbook"), ""); err == nil {
		t.Error("accepted text")
	}
	var buf bytes.Buffer
	excelize.NewFile().Write(&buf)
	if _, err := Read(&buf, ""); err == nil {
		t.Error("accepted an empty workbook")
	}
}

func BenchmarkWrite20000Rows(b *testing.B) {
	cols := []Column{{"a", Text}, {"b", Text}, {"c", Money}, {"d", Qty}, {"e", Money}, {"f", Text}, {"g", Text}, {"h", Money}}
	rows := make([][]any, 20000)
	for i := range rows {
		rows[i] = []any{"نام کالا", "کد", int64(i) * 1000, int64(i), int64(i), "x", "y", int64(5)}
	}
	for b.Loop() {
		if err := Write(&bytes.Buffer{}, "x", cols, rows, Options{}); err != nil {
			b.Fatal(err)
		}
	}
}
