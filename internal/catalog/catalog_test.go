package catalog_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tebyar/internal/catalog"
	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/xlsx"
)

type M = core.M

func setup(t *testing.T) (*core.App, *coretest.Client) {
	t.Helper()
	a := coretest.New(t)
	catalog.Register(a)
	coretest.Must(t, a, func(c *core.Ctx) error {
		if _, err := c.AddUser("store", "storekeeper", nil); err != nil {
			return err
		}
		_, err := c.AddUser("seller", "seller", nil)
		return err
	})
	return a, coretest.Login(t, a, "admin", "secret1")
}

func books(t *testing.T, a *core.App) {
	t.Helper()
	coretest.Must(t, a, func(c *core.Ctx) error { return c.CheckBooks() })
}

func add(t *testing.T, tc *coretest.Client, body M) int64 {
	t.Helper()
	var out struct{ ID int64 }
	tc.Do("POST", "/api/products", body, 200, &out)
	return out.ID
}

func get(t *testing.T, tc *coretest.Client, id int64) M {
	t.Helper()
	var p M
	tc.Do("GET", fmt.Sprintf("/api/products/%d", id), nil, 200, &p)
	return p
}

func list(t *testing.T, tc *coretest.Client, query string) (names []string, out M) {
	t.Helper()
	tc.Do("GET", "/api/products?"+query, nil, 200, &out)
	for _, r := range out["rows"].([]any) {
		names = append(names, r.(M)["name"].(string))
	}
	return
}

func wantError(t *testing.T, tc *coretest.Client, method, path string, body any, text string) {
	t.Helper()
	if s := tc.Do(method, path, body, 400, nil); !strings.Contains(s, text) {
		t.Fatalf("%s %s: %s, want %q", method, path, s, text)
	}
}

func TestProductLifecycle(t *testing.T) {
	a, tc := setup(t)
	id := add(t, tc, M{"name": "فشارسنج  ديجيتال", "brand_name": "امرن", "category_name": "فشارسنج", "model": "M3", "purchase_price": 1000000, "sale_price": 1500000,
		"barcodes": []M{{"barcode": "۶۲۶۱۲۳۴"}, {"barcode": "BOX-1", "unit_id": 3}}, "units": []M{{"unit_id": 3, "factor": 12000}}, "prices": []M{{"level_id": 2, "price": 1400000}},
		"attrs": []M{{"name": "رنگ", "value": "سفید"}, {"name": "", "value": "x"}}, "tax_rate": 900, "track_expiry": true, "opening_date": "2026-12-20",
		"opening": []M{{"warehouse_id": 1, "qty": 5000, "lot_no": "A1", "expiry_date": "2027-05-01"}, {"warehouse_id": 1, "qty": 2500, "unit_cost": 900000, "lot_no": "A2", "expiry_date": "2027-03-01"}}})
	p := get(t, tc, id)
	if p["code"] != "1001" || p["name"] != "فشارسنج دیجیتال" || p["brand_name"] != "امرن" || p["stock_qty"] != 7500.0 || p["stock_value"] != 7250000.0 || p["moved"] != true {
		t.Fatalf("%v", p)
	}
	if b := p["batches"].([]any); len(b) != 2 || b[0].(M)["lot_no"] != "A2" {
		t.Fatalf("batches %v", b)
	}
	if b := p["barcodes"].([]any); b[0].(M)["barcode"] != "6261234" || b[1].(M)["barcode"] != "box-1" || len(p["attrs"].([]any)) != 1 {
		t.Fatalf("barcodes %v attrs %v", b, p["attrs"])
	}
	path := fmt.Sprintf("/api/products/%d", id)
	// partial edit keeps everything else; every price change is remembered with user and reason
	tc.Do("PUT", path, M{"sale_price": 1600000, "tax_rate": nil, "prices": []M{}, "reason": "گرانی", "updated_at": p["updated_at"]}, 200, nil)
	p = get(t, tc, id)
	if p["sale_price"] != 1600000.0 || p["purchase_price"] != 1000000.0 || p["tax_rate"] != nil || len(p["barcodes"].([]any)) != 2 || len(p["prices"].([]any)) != 0 {
		t.Fatalf("%v", p)
	}
	var h struct{ Rows []M }
	tc.Do("GET", path+"/prices", nil, 200, &h)
	if len(h.Rows) != 5 || h.Rows[1]["reason"] != "گرانی" || h.Rows[1]["old_price"] != 1500000.0 || h.Rows[1]["username"] != "مدیر آزمون" || h.Rows[0]["field_name"] != "قیمت عمده" || h.Rows[0]["new_price"] != 0.0 {
		t.Fatalf("history %v", h.Rows)
	}
	wantError(t, tc, "PUT", path, M{"track_expiry": false}, "دیگر عوض نمی‌شود")
	wantError(t, tc, "PUT", path, M{"unit_id": 2}, "واحد اصلی")
	wantError(t, tc, "PUT", path, M{"opening": []M{{"warehouse_id": 1, "qty": 1000}}}, "قبلاً موجودی ثبت شده")
	wantError(t, tc, "PUT", path, M{"updated_at": "2020-01-01 00:00:00"}, "تغییر کرده است")
	wantError(t, tc, "DELETE", path, nil, "غیرفعال کنید")
	tc.Do("POST", path+"/active", M{"active": false}, 200, nil)
	if n, _ := list(t, tc, "active=1"); len(n) != 0 {
		t.Fatal(n)
	}
	// the opening document is undone like any other stock document
	coretest.Must(t, a, func(c *core.Ctx) error { return c.ReverseDoc("stock_document", 1, "اشتباه", core.ReverseOpts{}) })
	if p = get(t, tc, id); p["stock_qty"] != 0.0 {
		t.Fatal(p["stock_qty"])
	}
	other := add(t, tc, M{"name": "باند"})
	tc.Do("DELETE", fmt.Sprintf("/api/products/%d", other), nil, 200, nil)
	tc.Do("GET", fmt.Sprintf("/api/products/%d", other), nil, 404, nil)
	books(t, a)
}

func TestProductRules(t *testing.T) {
	a, tc := setup(t)
	id := add(t, tc, M{"name": "ویلچر", "code": "W-۱", "track_serial": 1, "purchase_price": 100, "barcodes": []M{{"barcode": "111"}}, "opening": []M{{"warehouse_id": 1, "qty": 2000, "serials": []string{"s1", "s2"}}}})
	if s := get(t, tc, id)["serials"].([]any); len(s) != 2 {
		t.Fatal(s)
	}
	var found []M
	if body := tc.Do("GET", "/api/pick/products?q=W-1", nil, 200, &found); len(found) != 1 || found[0]["exact"] != true {
		t.Fatalf("scanned code with a capital letter: %s", body)
	}
	for _, x := range []struct {
		body M
		text string
	}{
		{M{"name": " "}, "نام کالا"},
		{M{"name": "الف", "code": "w-1"}, "کد w-1 برای «ویلچر»"},
		{M{"name": "الف", "code": "111"}, "کد 111 برای «ویلچر»"},
		{M{"name": "الف", "barcodes": []M{{"barcode": "111"}}}, "بارکد 111 برای «ویلچر»"},
		{M{"name": "الف", "barcodes": []M{{"barcode": "12"}, {"barcode": "۱۲"}}}, "دو بار"},
		{M{"name": "الف", "barcodes": []M{{"barcode": "کالا"}}}, "حرف انگلیسی"},
		{M{"name": "الف", "barcodes": []M{{"barcode": "12", "unit_id": 3}}, "units": []M{}}, "واحد بارکد"},
		{M{"name": "الف", "unit_id": 2, "units": []M{{"unit_id": 2, "factor": 1000}}}, "تکراری"},
		{M{"name": "الف", "sale_price": -1}, "منفی"},
		{M{"name": "الف", "discount_rate": 10001}, "تخفیف"},
		{M{"name": "الف", "is_service": 1, "opening": []M{{"warehouse_id": 1, "qty": 1000}}}, "خدمات"},
		{M{"name": "الف", "track_expiry": 1, "opening": []M{{"warehouse_id": 1, "qty": 1000}}}, "تاریخ انقضای"},
		{M{"name": "الف", "track_serial": 1, "opening": []M{{"warehouse_id": 1, "qty": 1000}}}, "سریال"},
		{M{"name": "الف", "image_id": 99}, "تصویر"},
	} {
		wantError(t, tc, "POST", "/api/products", x.body, x.text)
	}
	if _, out := list(t, tc, ""); out["total"] != 1.0 {
		t.Fatal("a refused product was stored")
	}
	books(t, a)
}

func TestListAndPermissions(t *testing.T) {
	a, tc := setup(t)
	var top, sub struct{ ID int64 }
	tc.Do("POST", "/api/categories", M{"name": "تجهیزات"}, 200, &top)
	tc.Do("POST", "/api/categories", M{"name": "فشارسنج", "parent_id": top.ID}, 200, &sub)
	first := add(t, tc, M{"name": "فشارسنج بازویی", "category_id": sub.ID, "brand_name": "امرن", "purchase_price": 100, "sale_price": 200, "min_stock": 5000, "opening": []M{{"warehouse_id": 1, "qty": 3000}}})
	add(t, tc, M{"name": "باند", "sale_price": 50, "barcodes": []M{{"barcode": "998877"}}})
	add(t, tc, M{"name": "تعمیر", "is_service": true})
	for q, want := range map[string]string{
		"q=998877": "باند", "q=%D8%A7%D9%85%D8%B1%D9%86": "فشارسنج بازویی", fmt.Sprintf("category_id=%d", top.ID): "فشارسنج بازویی", "stock=low": "فشارسنج بازویی",
		"stock=out": "باند", "stock=in": "فشارسنج بازویی", "brand_id=1": "فشارسنج بازویی", "sort=sale_price&dir=desc&limit=2": "فشارسنج بازویی,باند", fmt.Sprintf("ids=%d,xx", first): "فشارسنج بازویی", "sort=code;drop": "باند,تعمیر,فشارسنج بازویی",
	} {
		if got, _ := list(t, tc, q); strings.Join(got, ",") != want {
			t.Errorf("%s: %v, want %s", q, got, want)
		}
	}
	if _, out := list(t, tc, ""); out["sums"].(M)["stock_value"] != 300.0 {
		t.Error(out["sums"])
	}
	path := fmt.Sprintf("/api/products/%d", first)
	seller, store := coretest.Login(t, a, "seller", "secret1"), coretest.Login(t, a, "store", "secret1")
	for _, c := range []*coretest.Client{seller, store} {
		for _, p := range []string{"/api/products", path, path + "/prices"} {
			if s := c.Do("GET", p, nil, 200, nil); strings.Contains(s, "purchase_price") || strings.Contains(s, "stock_value") || strings.Contains(s, `"value":300`) {
				t.Errorf("%s shows the cost: %s", p, s)
			}
		}
	}
	seller.Do("PUT", path, M{"name": "x"}, 403, nil)
	seller.Do("DELETE", path, nil, 403, nil)
	store.Do("GET", path+"/sales", nil, 403, nil)
	store.Do("PUT", path, M{"name": "فشارسنج نو", "purchase_price": 1}, 200, nil)
	store.Do("POST", "/api/products/bulk-price", M{"field": "purchase_price", "mode": "amount", "value": 5}, 403, nil)
	if p := get(t, tc, first); p["purchase_price"] != 100.0 || p["name"] != "فشارسنج نو" {
		t.Error("purchase price changed blindly", p["purchase_price"])
	}
	books(t, a)
}

func TestBranchUserSeesOwnStock(t *testing.T) {
	a, tc := setup(t)
	coretest.Must(t, a, func(c *core.Ctx) error {
		b, err := c.Tx.Insert("branches", M{"name": "دوم"})
		if err != nil {
			return err
		}
		if _, err = c.Tx.Insert("warehouses", M{"id": 2, "name": "انبار دوم", "branch_id": b}); err != nil {
			return err
		}
		_, err = c.AddUser("far", "manager", &b)
		return err
	})
	id := add(t, tc, M{"name": "باند", "purchase_price": 10, "opening": []M{{"warehouse_id": 1, "qty": 3000}, {"warehouse_id": 2, "qty": 1000}}})
	far := coretest.Login(t, a, "far", "secret1")
	if p := get(t, far, id); p["stock_qty"] != 1000.0 {
		t.Error(p["stock_qty"])
	}
	if _, out := list(t, far, ""); out["rows"].([]any)[0].(M)["stock"] != 1000.0 || out["sums"].(M)["stock_value"] != 10.0 {
		t.Error(out)
	}
	far.Do("POST", "/api/products", M{"name": "گاز", "opening": []M{{"warehouse_id": 1, "qty": 1000}}}, 403, nil)
	books(t, a)
}

func TestTradeHistory(t *testing.T) {
	a, tc := setup(t)
	id := add(t, tc, M{"name": "باند"})
	coretest.Must(t, a, func(c *core.Ctx) error {
		sup, err := c.AddParty("supplier", "پخش")
		if err != nil {
			return err
		}
		for i, status := range []string{"posted", "void"} {
			d, err := c.Tx.Insert("purchases", M{"number": fmt.Sprint(i), "doc_date": c.Today(), "supplier_id": sup, "branch_id": 1, "warehouse_id": 1, "gross": 0, "total": 0, "status": status, "created_at": "", "updated_at": ""})
			if err != nil {
				return err
			}
			if _, err := c.Tx.Insert("purchase_items", M{"purchase_id": d, "line_no": 1, "product_id": id, "unit_id": 1, "unit_qty": 2000, "qty": 2000, "price": 10, "gross": 20, "net": 20, "value": 25}); err != nil {
				return err
			}
			s, err := c.Tx.Insert("sales", M{"number": fmt.Sprint(i), "doc_date": c.Today(), "branch_id": 1, "warehouse_id": 1, "gross": 30, "total": 30, "status": status, "created_at": "", "updated_at": ""})
			if err != nil {
				return err
			}
			it, err := c.Tx.Insert("sale_items", M{"sale_id": s, "line_no": 1, "product_id": id, "unit_id": 1, "unit_qty": 2000, "qty": 2000, "price": 15, "gross": 30, "net": 30, "cost": 20})
			if err != nil {
				return err
			}
			r, err := c.Tx.Insert("sales_returns", M{"number": i + 1, "sale_id": s, "doc_date": c.Today(), "warehouse_id": 1, "net": 15, "total": 15, "created_at": ""})
			if err != nil {
				return err
			}
			if _, err := c.Tx.Insert("sales_return_items", M{"return_id": r, "sale_item_id": it, "product_id": id, "qty": 1000, "net": 15}); err != nil {
				return err
			}
		}
		return nil
	})
	var out struct {
		Rows  []M
		Total int
		Sums  M
	}
	tc.Do("GET", fmt.Sprintf("/api/products/%d/purchases", id), nil, 200, &out)
	if out.Total != 1 || out.Rows[0]["party_name"] != "پخش" || out.Sums["cost"] != 25.0 {
		t.Error(out)
	}
	tc.Do("GET", fmt.Sprintf("/api/products/%d/sales", id), nil, 200, &out)
	if out.Total != 1 || out.Rows[0]["party_name"] != "مشتری متفرقه" || out.Rows[0]["returned_qty"] != 1000.0 || out.Sums["net"] != 30.0 {
		t.Error(out)
	}
	seller := coretest.Login(t, a, "seller", "secret1")
	if s := seller.Do("GET", fmt.Sprintf("/api/products/%d/sales", id), nil, 200, nil); strings.Contains(s, "cost") {
		t.Error(s)
	}
}

func TestBulkPrice(t *testing.T) {
	a, tc := setup(t)
	one := add(t, tc, M{"name": "الف", "brand_name": "ب۱", "purchase_price": 1000000, "sale_price": 1234000})
	two := add(t, tc, M{"name": "ب", "brand_name": "ب۱", "sale_price": 3000})
	add(t, tc, M{"name": "پ", "brand_name": "ب۲", "sale_price": 500000})
	var out struct {
		Rows    []M
		Skipped int
		Changed int
	}
	body := M{"field": "sale_price", "mode": "percent", "value": 1000, "round": 10000, "brand_id": 1}
	tc.Do("POST", "/api/products/bulk-price/preview", body, 200, &out)
	if len(out.Rows) != 2 || out.Rows[0]["new_price"] != 1360000.0 || out.Rows[1]["new_price"] != 3300.0 {
		t.Fatal(out)
	}
	if get(t, tc, one)["sale_price"] != 1234000.0 {
		t.Fatal("preview changed a price")
	}
	tc.Do("POST", "/api/products/bulk-price", body, 200, &out)
	if out.Changed != 2 || get(t, tc, one)["sale_price"] != 1360000.0 || get(t, tc, two)["sale_price"] != 3300.0 {
		t.Fatal(out)
	}
	// wholesale from the purchase price, for a selection; an item without purchase price is left out
	body = M{"field": "level:2", "from": "purchase_price", "mode": "percent", "value": 2000, "ids": []int64{one, two}, "reason": "عمده"}
	tc.Do("POST", "/api/products/bulk-price/preview", body, 200, &out)
	if len(out.Rows) != 1 || out.Skipped != 1 {
		t.Fatal(out)
	}
	tc.Do("POST", "/api/products/bulk-price", body, 200, nil)
	if p := get(t, tc, one)["prices"].([]any); p[0].(M)["price"] != 1200000.0 {
		t.Fatal(p)
	}
	wantError(t, tc, "POST", "/api/products/bulk-price", M{"field": "sale_price", "mode": "amount", "value": -400000}, "صفر یا منفی")
	wantError(t, tc, "POST", "/api/products/bulk-price", M{"field": "id", "mode": "amount", "value": 1}, "نوع قیمت")
	wantError(t, tc, "POST", "/api/products/bulk-price", M{"field": "sale_price", "mode": "amount", "value": 1, "ids": []int64{}}, "پیدا نشد")
	books(t, a)
}

func TestRefs(t *testing.T) {
	a, tc := setup(t)
	var x, y struct{ ID int64 }
	tc.Do("POST", "/api/categories", M{"name": "الف"}, 200, &x)
	tc.Do("POST", "/api/categories", M{"name": "ب", "parent_id": x.ID}, 200, &y)
	wantError(t, tc, "POST", "/api/categories", M{"name": "الف "}, "از قبل")
	wantError(t, tc, "PUT", fmt.Sprintf("/api/categories/%d", x.ID), M{"name": "الف", "parent_id": y.ID}, "زیرمجموعهٔ خودش")
	wantError(t, tc, "DELETE", fmt.Sprintf("/api/categories/%d", x.ID), nil, "زیردسته")
	id := add(t, tc, M{"name": "باند", "brand_name": "قدیم", "category_id": y.ID})
	wantError(t, tc, "DELETE", fmt.Sprintf("/api/categories/%d", y.ID), nil, "1 کالا")
	wantError(t, tc, "DELETE", "/api/units/1", nil, "پیش‌فرض")
	wantError(t, tc, "DELETE", "/api/price-levels/2", nil, "استفاده شده")
	tc.Do("DELETE", "/api/units/8", nil, 200, nil)
	tc.Do("PUT", "/api/brands/1", M{"name": "جدید"}, 200, nil)
	if n, _ := list(t, tc, "q=%D8%AC%D8%AF%DB%8C%D8%AF"); len(n) != 1 {
		t.Error("search does not know the new brand name")
	}
	tc.Do("POST", "/api/price-levels", M{"name": "همکار"}, 200, &y)
	tc.Do("PUT", fmt.Sprintf("/api/products/%d", id), M{"prices": []M{{"level_id": y.ID, "price": 5}}}, 200, nil)
	if s := tc.Do("GET", "/api/price-levels", nil, 200, nil); !strings.Contains(s, `"products":1`) {
		t.Error(s)
	}
	coretest.Login(t, a, "seller", "secret1").Do("POST", "/api/brands", M{"name": "x"}, 403, nil)
}

func TestInternalBarcode(t *testing.T) {
	a, tc := setup(t)
	one := add(t, tc, M{"name": "الف"})
	two := add(t, tc, M{"name": "ب", "barcodes": []M{{"barcode": "123"}}})
	var out struct{ Rows []M }
	tc.Do("POST", "/api/products/barcodes", M{"ids": []int64{one, two}}, 200, &out)
	if out.Rows[0]["barcode"] != "20000011" || out.Rows[1]["barcode"] != "123" { // check digit: 3*(1+0+0+2)+0 = 9 → 1
		t.Fatal(out)
	}
	tc.Do("POST", "/api/products/barcodes", M{"ids": []int64{one}}, 200, &out)
	if out.Rows[0]["barcode"] != "20000011" {
		t.Fatal("made a second barcode")
	}
	if n, _ := list(t, tc, "q=20000011"); len(n) != 1 {
		t.Fatal(n)
	}
	books(t, a)
}

// sheet is a price list as a shop keeps it: merged title, blank rows, Persian digits, separators, a total at the end.
var sheet = [][]any{
	{"", "", "", "", "", "", "", ""},
	{"ردیف", "کد", "شرح كالا", "گروه", "في خريد", "قيمت فروش (تومان)", "تعداد", "تاریخ انقضا", "بارکد", "ارزش موجودی"},
	{"۱", "A1", "دستکش لاتکس", "مصرفی", "۲۳۵٬۰۰۰", "320,000", "۱۰", "1406/05/31", "6260001", "1"},
	{},
	{"2", "A1", "دستکش لاتکس", "مصرفی", "230000", "320000", "5", "1406/08", "", ""},
	{"3", "A2", "تب سنج", "تجهیزات", "175000 تومان", "160.000.0", "12.5", "", "6260002", ""},
	{"4", "", "بی قیمت", "", "", "2 یا 3", "", "", "", ""},
	{"5", "A2", "تب سنج", "", "", "", "", "", "", ""},
	{"", "", "جمع کل", "", "", "480000", "", "", "", ""},
}

func upload(t *testing.T, a *core.App, tc *coretest.Client, rows [][]any) M {
	t.Helper()
	cols := make([]xlsx.Column, 10)
	cols[2] = xlsx.Column{Label: "فهرست قیمت کالاهای فروشگاه", Type: xlsx.Text}
	var b bytes.Buffer
	if err := xlsx.Write(&b, "x", cols, rows, xlsx.Options{}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1/api/products/import/read", &b)
	r.Header.Set("X-Token", tc.Token)
	w := httptest.NewRecorder()
	a.Server(http.NotFoundHandler()).ServeHTTP(w, r)
	var out M
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	return out
}

func TestImport(t *testing.T) {
	a, tc := setup(t)
	read := upload(t, a, tc, sheet)
	want := `{"barcode":8,"category":3,"code":1,"expiry":7,"name":2,"purchase_price":4,"sale_price":5,"stock":6}`
	if b, _ := json.Marshal(read["mapping"]); string(b) != want || read["header_row"] != 2.0 || read["amount_unit"] != "toman" {
		t.Fatalf("mapping %s header %v unit %v", b, read["header_row"], read["amount_unit"])
	}
	in := M{"rows": read["rows"], "header_row": read["header_row"], "mapping": read["mapping"], "amount_unit": "toman", "warehouse_id": 1, "update_existing": true}
	var pre struct {
		Rows []struct {
			Line     int
			Status   string
			Messages []struct{ Text string }
		}
		Counts  map[string]int
		Created map[string][]string
	}
	tc.Do("POST", "/api/products/import/preview", in, 200, &pre)
	got := ""
	for _, r := range pre.Rows {
		got += fmt.Sprintf("%d %s,", r.Line, r.Status)
	}
	if got != "4 new,6 batch,7 new,8 error,9 error,10 error," || pre.Counts["blank"] != 1 || len(pre.Created["categories"]) != 2 {
		t.Fatalf("%s %v %+v", got, pre.Counts, pre)
	}
	var done struct{ Counts map[string]int }
	tc.Do("POST", "/api/products/import", in, 200, &done)
	_, out := list(t, tc, "sort=code")
	rows := out["rows"].([]any)
	if len(rows) != 2 {
		t.Fatal(rows)
	}
	g, th := rows[0].(M), rows[1].(M)
	if g["code"] != "A1" || g["sale_price"] != 3200000.0 || g["stock"] != 15000.0 || g["stock_value"] != 35000000.0 || g["track_expiry"] != 1.0 || g["barcode"] != "6260001" || g["category_name"] != "مصرفی" {
		t.Errorf("%v", g)
	}
	if th["sale_price"] != 16000000.0 || th["purchase_price"] != 1750000.0 || th["stock"] != 12500.0 {
		t.Errorf("%v", th)
	}
	// the same file again only updates: stock is not added twice, empty cells keep what is there
	in["rows"].([]any)[6].([]any)[5] = "200000"
	tc.Do("POST", "/api/products/import", in, 200, &done)
	if done.Counts["update"] != 2 {
		t.Errorf("%v", done.Counts)
	}
	_, out = list(t, tc, "sort=code")
	if r := out["rows"].([]any)[1].(M); r["sale_price"] != 2000000.0 || r["stock"] != 12500.0 || out["total"] != 2.0 {
		t.Errorf("%v", r)
	}
	in["update_existing"] = false
	wantError(t, tc, "POST", "/api/products/import", in, "سطری برای ثبت")
	coretest.Must(t, a, func(c *core.Ctx) error {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM stock_documents WHERE kind='opening'")
		if n != 1 {
			t.Errorf("%d opening documents", n)
		}
		return err
	})
	books(t, a)
}

func TestImportTemplateRoundTrip(t *testing.T) {
	a, tc := setup(t)
	rows, err := xlsx.Read(strings.NewReader(tc.Do("GET", "/api/products/import/template", nil, 200, nil)), "")
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Mapping map[string]int }
	tc.Do("POST", "/api/products/import/guess", M{"titles": rows[0]}, 200, &out)
	if len(out.Mapping) != 15 || out.Mapping["name"] != 0 || out.Mapping["level:2"] != 9 {
		t.Fatalf("%v %v", rows[0], out.Mapping)
	}
	in := M{"rows": [][]string{rows[0], {"باند", "", "7", "", "", "", "بسته", "1000", "2000", "1800", "", "3"}}, "header_row": 0, "mapping": out.Mapping, "amount_unit": "rial", "warehouse_id": 1}
	tc.Do("POST", "/api/products/import", in, 200, nil)
	_, l := list(t, tc, "q=7")
	p := get(t, tc, int64(l["rows"].([]any)[0].(M)["id"].(float64)))
	if p["unit_name"] != "بسته" || p["sale_price"] != 2000.0 || p["min_stock"] != 3000.0 || p["prices"].([]any)[0].(M)["price"] != 1800.0 {
		t.Fatal(p)
	}
	books(t, a)
}
