package modules

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/xuri/excelize/v2"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/xlsx"
)

// One workbook with a sheet for goods, customers and suppliers fills an empty shop, and the books balance.
func TestStartFromWorkbook(t *testing.T) {
	a := coretest.New(t)
	RegisterAll(a)
	coretest.Must(t, a, func(c *core.Ctx) error { return c.SetSetting("setup_done", "1") })
	tc := coretest.Login(t, a, "admin", "secret1")
	f := excelize.NewFile()
	put := func(sheet string, rows ...[]any) {
		f.NewSheet(sheet)
		for i, r := range rows {
			f.SetSheetRow(sheet, fmt.Sprint("A", i+1), &r)
		}
	}
	put("Sheet2", []any{"فروشگاه طب یار"}, []any{"ردیف", "شرح کالا", "قیمت خرید", "قیمت فروش", "تعداد"}, []any{1, "دستکش", 1000, 1500, 10})
	put("مشتریان", []any{"فهرست بدهکاران تا پایان آذر"}, []any{"نام", "موبایل", "مانده"}, []any{"سارا", "09121111111", 500}, []any{"جمع کل", "", 500})
	put("Sheet4", []any{"نام تامین کننده", "تلفن", "مانده"}, []any{"پخش دارو", "02122223333", 2000})
	put("فاکتورها", []any{"شماره فاکتور", "شرح کالا", "تعداد", "قیمت"}, []any{1, "دستکش", 1, 1500})
	if err := f.AddChartSheet("نمودار", &excelize.Chart{Type: excelize.Col, Series: []excelize.ChartSeries{{Values: "Sheet2!$C$3:$C$3"}}}); err != nil {
		t.Fatal(err)
	}
	var file bytes.Buffer
	if err := f.Write(&file); err != nil {
		t.Fatal(err)
	}
	send := func(path string, out any) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://127.0.0.1"+path, io.Reader(bytes.NewReader(file.Bytes())))
		r.Header.Set("X-Token", tc.Token)
		w := httptest.NewRecorder()
		a.Server(http.NotFoundHandler()).ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(path, w.Body.String())
		}
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
	var list []struct {
		Name, Kind string
		Rows       int
	}
	send("/api/import/sheets", &list)
	if got := fmt.Sprint(list); got != "[{Sheet2 products 3} {مشتریان customer 4} {Sheet4 supplier 2} {فاکتورها  2}]" {
		t.Fatal(got)
	}

	var goods core.M
	send("/api/products/import/read?sheet=Sheet2", &goods)
	tc.Do("POST", "/api/products/import", core.M{"rows": goods["rows"], "header_row": goods["header_row"], "mapping": goods["mapping"], "amount_unit": "toman", "warehouse_id": 1}, 200, nil)
	for kind, sheet := range map[string]string{"customer": "%D9%85%D8%B4%D8%AA%D8%B1%DB%8C%D8%A7%D9%86", "supplier": "Sheet4"} {
		var read, out core.M
		send("/api/party-import/"+kind+"/read?sheet="+sheet, &read)
		in := core.M{"map": read["guess"], "rows": read["rows"], "first_row": read["first_row"], "unit": "toman"}
		tc.Do("POST", "/api/party-import/"+kind, in, 200, &out)
		if n := out["counts"].(core.M)["ok"]; n != 1.0 {
			t.Errorf("%s: %v", kind, out)
		}
	}
	coretest.Must(t, a, func(c *core.Ctx) error {
		for sql, want := range map[string]int64{"SELECT SUM(sale_price) FROM products": 15000, "SELECT COUNT(*) FROM customers WHERE name='سارا'": 1, "SELECT COUNT(*) FROM suppliers WHERE name='پخش دارو'": 1, "SELECT SUM(value) FROM stock_document_items": 100000} {
			if n, err := c.Tx.Int(sql); err != nil || n != want {
				t.Errorf("%s = %d, want %d (%v)", sql, n, want, err)
			}
		}
		return c.CheckBooks()
	})
}

func TestGuessKind(t *testing.T) {
	for _, x := range []struct {
		sheet  string
		titles []string
		want   string
	}{
		{"لیست قیمت", nil, "products"},
		{"تأمین‌کنندگان", nil, "supplier"},
		{"مشتری‌ها", nil, "customer"},
		{"فروش آذر", []string{"نام کالا", "تعداد", "قیمت"}, ""},
		{"Sheet1", []string{"نام", "تلفن", "آدرس"}, "customer"},
		{"Sheet1", []string{"نام کالا", "تعداد", "فی", "شماره فاکتور"}, ""},
		{"Sheet1", []string{"یادداشت"}, ""},
	} {
		if got := guessKind(xlsx.Sheet{Name: x.sheet, Rows: [][]string{x.titles}}); got != x.want {
			t.Errorf("%s %v: %q, want %q", x.sheet, x.titles, got, x.want)
		}
	}
}
