package parties

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/xlsx"
)

const today = "2026-12-26"

func setup(t *testing.T) (*core.App, *coretest.Client) {
	a := coretest.New(t)
	Register(a)
	t.Cleanup(func() { coretest.Must(t, a, func(c *Ctx) error { return c.CheckBooks() }) })
	return a, coretest.Login(t, a, "admin", "secret1")
}

// invoice books a sale or purchase the way those modules do, without goods.
func invoice(t *testing.T, a *core.App, k kind, id int64, date, due string, total int64) (doc int64) {
	t.Helper()
	coretest.Must(t, a, func(c *Ctx) (err error) {
		n, _ := c.Next("test_" + k.doc())
		doc, err = c.Tx.Insert(k.doc()+"s", M{"number": fmt.Sprint(n), "doc_date": date, "due_date": due, string(k) + "_id": id, "branch_id": 1, "warehouse_id": 1, "gross": total, "total": total, "created_at": c.Stamp(), "updated_at": c.Stamp()})
		if err != nil {
			return err
		}
		p := core.Party{Type: string(k), ID: id}
		lines := []core.Line{core.Dr("ar", total, p), core.Cr("sales", total)}
		if k == "supplier" {
			lines = []core.Line{core.Dr("exp_misc", total), core.Cr("ap", total, p)}
		}
		_, err = c.Post(core.Entry{Date: date, Desc: "فاکتور", SourceType: k.doc(), SourceID: doc, BranchID: 1, Lines: lines})
		return err
	})
	return doc
}

func receipt(t *testing.T, a *core.App, customer, sale int64, date string, amount int64) (id int64) {
	t.Helper()
	coretest.Must(t, a, func(c *Ctx) (err error) {
		d := core.MoneyDoc{Date: date, Party: core.Party{Type: "customer", ID: customer}, Part: core.PayPart{Method: "cash", FundID: 1, Amount: amount}}
		if sale != 0 {
			d.AllocType, d.AllocID = "sale", sale
		}
		id, err = c.CreateReceipt(d)
		return err
	})
	return id
}

type obj = map[string]any

func decodeJSON(t *testing.T, b []byte, v any) {
	t.Helper()
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func num(t *testing.T, o obj, path ...string) int64 {
	t.Helper()
	for _, p := range path[:len(path)-1] {
		o = o[p].(obj)
	}
	n, ok := o[path[len(path)-1]].(float64)
	if !ok {
		t.Fatalf("%v is %v", path, o[path[len(path)-1]])
	}
	return int64(n)
}

func add(t *testing.T, tc *coretest.Client, table string, body obj) int64 {
	t.Helper()
	var out obj
	tc.Do("POST", "/api/"+table, body, 200, &out)
	return num(t, out, "id")
}

func TestNationalID(t *testing.T) {
	for id, ok := range map[string]bool{"": true, "0084575948": true, "0084575949": false, "1111111111": false, "10380284790": true, "10380284791": false, "123": false, "00845759a8": false} {
		if (nationalIDProblem(id) == "") != ok {
			t.Errorf("%s: want ok=%v", id, ok)
		}
	}
}

func TestTexts(t *testing.T) {
	for in, want := range map[string]string{"۰۹۱۲ ۳۴۵-۶۷۸۹": "09123456789", "+989123456789": "09123456789", "00989123456789": "09123456789", "9123456789": "09123456789", "(021) 8877 6655": "02188776655", "02188 داخلی 12": "02188 داخلی 12", "": ""} {
		if got := tidyPhone(in); got != want {
			t.Errorf("phone %q = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]int64{"1,250,000": 12_500_000, "(500)": -5000, "500-": -5000, "-500": -5000, "12.55": 126, "": 0, "۲۵۰ تومان": 2500} {
		if got, err := parseAmount(in, 10); err != nil || got != want {
			t.Errorf("amount %q = %d %v, want %d", in, got, err, want)
		}
	}
	if _, err := parseAmount("12a", 10); err == nil {
		t.Error("12a must fail")
	}
	for in, want := range map[string]string{"1360/05/02": "1981-07-24", "60/5/2": "1981-07-24", "13600502": "1981-07-24", "1981-07-24": "1981-07-24", "29791": "1981-07-24", "1360/13/02": "", "abc": "", "1360/12/30": ""} {
		if got := parseDate(in); got != want {
			t.Errorf("date %q = %q, want %q", in, got, want)
		}
	}
}

func TestCustomerRecord(t *testing.T) {
	a, tc := setup(t)
	var out obj
	tc.Do("POST", "/api/customers", obj{"name": " علي كريمي ", "phone": "۰۹۱۲۳۴۵۶۷۸۹"}, 200, &out) // quick create
	id := num(t, out, "id")
	if out["name"] != "علی کریمی" || out["phone"] != "09123456789" || out["code"] != "1" || len(out["warnings"].([]any)) != 0 {
		t.Fatalf("%v", out)
	}
	tc.Do("POST", "/api/customers", obj{"name": ""}, 400, nil)
	tc.Do("POST", "/api/customers", obj{"name": "x", "code": "1"}, 400, nil)
	tc.Do("POST", "/api/customers", obj{"name": "x", "discount_rate": 10001}, 400, nil)
	tc.Do("POST", "/api/customers", obj{"name": "x", "credit_limit": 1.5}, 400, nil)
	tc.Do("POST", "/api/customers", obj{"name": "علی  کریمی", "phone": "+98 912 345 6789", "national_id": "123", "code": "2"}, 200, &out)
	if w := out["warnings"].([]any); len(w) != 3 {
		t.Errorf("want national id, phone and name warnings: %v", w)
	}
	if third := add(t, tc, "customers", obj{"name": "سوم"}); third == 0 { // code 2 is taken: the next free one is used
		t.Fatal()
	}
	tc.Do("GET", "/api/customers/check?name=x&phone=09123456789&id="+fmt.Sprint(id), nil, 200, &out)
	if len(out["warnings"].([]any)) != 1 {
		t.Errorf("%v", out)
	}
	path := fmt.Sprintf("/api/customers/%d", id)
	var saved obj
	tc.Do("PUT", path, obj{"birth_date": "1981-07-24", "credit_limit": 5000, "is_vip": true, "group_id": 2, "address": "تهران"}, 200, &saved)
	if saved["name"] != "علی کریمی" || num(t, saved, "credit_limit") != 5000 || num(t, saved, "is_vip") != 1 || saved["group_name"] != "درمانگاه و بیمارستان" {
		t.Errorf("partial update: %v", saved)
	}
	tc.Do("PUT", path, obj{"birth_date": nil, "credit_limit": nil, "group_id": nil}, 200, &saved)
	if saved["birth_date"] != "" || num(t, saved, "credit_limit") != 0 || saved["group_id"] != nil || saved["address"] != "تهران" {
		t.Errorf("null must empty a field: %v", saved)
	}
	tc.Do("PUT", path, obj{"name": "x", "updated_at": "2020-01-01 00:00:00"}, 400, nil)
	tc.Do("PUT", path, obj{"active": false}, 200, nil)
	tc.Do("GET", "/api/customers", nil, 200, &out)
	if num(t, out, "total") != 2 {
		t.Errorf("inactive customers are hidden: %v", out)
	}
	tc.Do("POST", path+"/notes", obj{"note": "یادداشت"}, 200, &out)
	tc.Do("DELETE", fmt.Sprintf("/api/party-notes/%d", num(t, out, "id")), nil, 200, nil)
	tc.Do("POST", path+"/notes", obj{"note": "دوم"}, 200, nil)
	tc.Do("DELETE", path, nil, 200, nil)
	tc.Do("GET", path, nil, 404, nil)
	debtor := add(t, tc, "customers", obj{"name": "بدهکار", "opening": 1000})
	tc.Do("DELETE", fmt.Sprintf("/api/customers/%d", debtor), nil, 400, nil)
	_ = a
}

func TestListAndSums(t *testing.T) {
	_, tc := setup(t)
	for i, open := range []int64{5000, -2000, 0, 700} {
		add(t, tc, "customers", obj{"name": fmt.Sprintf("مشتری %d", i), "opening": open, "is_vip": i == 0, "group_id": 1 + i%2, "phone": fmt.Sprintf("0912000000%d", i)})
	}
	for q, want := range map[string]int64{"": 4, "?status=debtor": 2, "?status=creditor": 1, "?status=settled": 1, "?vip=1": 1, "?group_id=2": 2, "?q=%DB%B0%DB%B9%DB%B1%DB%B2%DB%B0%DB%B0%DB%B0%DB%B0%DB%B0%DB%B0%DB%B3": 1, "?active=0": 0, "?active=all&sort=code&dir=desc&limit=2": 4} {
		var out obj
		tc.Do("GET", "/api/customers"+q, nil, 200, &out)
		if num(t, out, "total") != want {
			t.Errorf("%q: %v", q, out)
		}
		if q == "" && (num(t, out, "sums", "balance") != 3700 || num(t, out, "sums", "debtor") != 5700 || num(t, out, "sums", "creditor") != 2000) {
			t.Errorf("sums %v", out["sums"])
		}
		if strings.Contains(q, "limit") {
			rows := out["rows"].([]any)
			if len(rows) != 2 || rows[0].(obj)["code"] != "4" {
				t.Errorf("order %v", rows)
			}
		}
	}
	for _, s := range strings.Fields("name phone balance debtor creditor last_date created_at code credit_limit points payment_days ;drop") {
		tc.Do("GET", "/api/customers?dir=desc&sort="+strings.ReplaceAll(s, ";", "%3B"), nil, 200, nil)
		tc.Do("GET", "/api/suppliers?sort="+strings.ReplaceAll(s, ";", "%3B"), nil, 200, nil)
	}
}

func TestAdjustments(t *testing.T) {
	a, tc := setup(t)
	id := add(t, tc, "suppliers", obj{"name": "پخش", "opening": -9000, "opening_date": "2026-12-01", "bank_info": "IR12", "payment_days": 30})
	bal := func(want int64) {
		t.Helper()
		var out obj
		tc.Do("GET", fmt.Sprintf("/api/suppliers/%d/statement", id), nil, 200, &out)
		if num(t, out, "closing") != want || num(t, out, "party", "balance") != want {
			t.Errorf("closing %v, balance %v, want %d", out["closing"], out["party"].(obj)["balance"], want)
		}
	}
	bal(-9000)
	base := obj{"party_type": "supplier", "party_id": id, "doc_date": today}
	with := func(m obj) obj {
		for k, v := range base {
			if _, ok := m[k]; !ok {
				m[k] = v
			}
		}
		return m
	}
	tc.Do("POST", "/api/party-adjustments", with(obj{"kind": "opening", "amount": 5}), 400, nil) // only one opening
	tc.Do("POST", "/api/party-adjustments", with(obj{"kind": "debit", "amount": -5}), 400, nil)
	tc.Do("POST", "/api/party-adjustments", with(obj{"kind": "debit", "amount": 5, "doc_date": "2027-01-01"}), 400, nil)
	var out obj
	var cash, capital int64
	coretest.Must(t, a, func(c *Ctx) (err error) {
		cash, _ = c.AccountID("cash")
		capital, err = c.AccountID("capital")
		return err
	})
	tc.Do("POST", "/api/party-adjustments", with(obj{"kind": "debit", "amount": 5, "account_id": cash}), 400, nil)
	tc.Do("POST", "/api/party-adjustments", with(obj{"kind": "debit", "amount": 4000, "note": "تخفیف پایان سال"}), 200, &out)
	doc := fmt.Sprintf("/api/party-adjustments/%d", num(t, out, "id"))
	bal(-5000)
	tc.Do("PUT", doc, obj{"doc_date": today, "amount": 3000, "account_id": capital, "version": 1, "reason": "اصلاح"}, 200, &out)
	if num(t, out, "version") != 2 || num(t, out, "account_id") != capital || out["kind"] != "debit" {
		t.Errorf("%v", out)
	}
	bal(-6000)
	tc.Do("PUT", doc, obj{"doc_date": today, "amount": 1, "version": 1}, 400, nil) // stale copy
	bal(-6000)
	tc.Do("GET", fmt.Sprintf("/api/suppliers/%d/statement", id), nil, 200, &out)
	hidden := 0
	for _, r := range out["rows"].([]any) {
		if r.(obj)["reversed"] == true {
			hidden++
		}
	}
	if hidden != 2 || len(out["rows"].([]any)) != 4 {
		t.Errorf("an edit leaves one reversed pair: %v", out["rows"])
	}
	tc.Do("POST", doc+"/void", obj{}, 400, nil)
	tc.Do("POST", doc+"/void", obj{"reason": "اشتباه"}, 200, nil)
	tc.Do("POST", doc+"/void", obj{"reason": "اشتباه"}, 400, nil)
	bal(-9000)
	var list []obj
	tc.Do("GET", fmt.Sprintf("/api/party-adjustments?party_type=supplier&party_id=%d", id), nil, 200, &list)
	if len(list) != 2 || list[0]["status"] != "void" || list[0]["account_name"] != "سرمایه" {
		t.Errorf("%v", list)
	}
}

func TestStatementAndDetail(t *testing.T) {
	a, tc := setup(t)
	id := add(t, tc, "customers", obj{"name": "درمانگاه", "opening": 1000, "opening_date": "2026-10-01"})
	s1 := invoice(t, a, "customer", id, "2026-11-01", "2026-11-10", 10_000)
	r1 := receipt(t, a, id, s1, "2026-11-05", 4000)
	invoice(t, a, "customer", id, "2026-12-20", "2027-01-20", 5000)
	coretest.Must(t, a, func(c *Ctx) error { // a cheque, and a receipt that is voided
		_, err := c.CreateReceipt(core.MoneyDoc{Date: today, Party: core.Party{Type: "customer", ID: id}, Part: core.PayPart{Method: "check", Amount: 2000, Check: &core.CheckInput{Number: "77", DueDate: "2027-02-01"}}})
		return err
	})
	r2 := receipt(t, a, id, 0, "2026-12-01", 500)
	coretest.Must(t, a, func(c *Ctx) error { return c.VoidMoney("receipt", r2, "x") })

	var out obj
	path := fmt.Sprintf("/api/customers/%d", id)
	tc.Do("GET", path+"/statement?from=2026-11-02&to=2026-12-10", nil, 200, &out)
	rows := out["rows"].([]any)
	if num(t, out, "opening") != 11_000 || num(t, out, "closing") != 7000 || len(rows) != 3 || num(t, out, "credit") != 4000 || num(t, out, "debit") != 0 {
		t.Errorf("%v", out)
	}
	first := rows[0].(obj)
	if first["doc_title"] != "دریافت" || first["link"] != fmt.Sprintf("#/receipts/%d", r1) || num(t, first, "balance") != 7000 {
		t.Errorf("%v", first)
	}
	if rows[1].(obj)["reversed"] != true || num(t, rows[1].(obj), "balance_all") != 6500 {
		t.Errorf("%v", rows[1])
	}
	if len(out["checks"].([]any)) != 1 {
		t.Errorf("checks %v", out["checks"])
	}
	tc.Do("GET", path+"/statement", nil, 200, &out)
	if num(t, out, "closing") != 10_000 || num(t, out, "party", "balance") != 10_000 {
		t.Errorf("closing %v", out["closing"])
	}
	tc.Do("GET", path+"/statement?from=2026-12-02&to=2026-12-01", nil, 400, nil)
	coretest.Must(t, a, func(c *Ctx) error { // the cheque bounces: its amount is owed again
		p := core.Party{Type: "customer", ID: id}
		if err := c.CheckEvent(1, "bounce", today, "open", "bounced", ""); err != nil {
			return err
		}
		ev, _ := c.Tx.Int("SELECT MAX(id) FROM check_events")
		if err := c.Tx.Update("checks", 1, M{"status": "bounced"}); err != nil {
			return err
		}
		_, err := c.Post(core.Entry{Date: today, Desc: "برگشت چک", SourceType: "check_event", SourceID: ev, BranchID: 1, Lines: []core.Line{core.Dr("ar", 2000, p), core.Cr("notes_rec", 2000, p)}})
		return err
	})
	tc.Do("GET", path+"/statement?from="+today, nil, 200, &out)
	rows = out["rows"].([]any)
	if last := rows[len(rows)-1].(obj); last["link"] != "#/checks/1" || last["doc_number"] != "77" || num(t, out, "closing") != 12_000 || len(out["checks"].([]any)) != 0 {
		t.Errorf("%v", out)
	}

	tc.Do("GET", path, nil, 200, &out)
	totals := out["totals"].(obj)
	for key, want := range map[string]int64{"total": 15_000, "paid": 4000, "open": 11_000, "overdue": 6000, "count": 2, "net": 15_000} {
		if num(t, totals, key) != want {
			t.Errorf("%s = %v, want %d", key, totals[key], want)
		}
	}
	if len(out["open_invoices"].([]any)) != 2 || len(out["money"].([]any)) != 3 || len(out["checks"].([]any)) != 1 || num(t, out, "last_invoice", "total") != 5000 {
		t.Errorf("%v", out)
	}
}

func TestReports(t *testing.T) {
	a, tc := setup(t)
	good := add(t, tc, "customers", obj{"name": "خوش‌حساب", "birth_date": "1990-12-26"}) // 5 دی
	bad := add(t, tc, "customers", obj{"name": "بدحساب", "opening": 100, "birth_date": "1990-06-01"})
	quiet := add(t, tc, "customers", obj{"name": "کم‌پیدا"})
	coretest.Must(t, a, func(c *Ctx) error { return c.Tx.Update("customers", quiet, M{"created_at": "2026-01-01 10:00:00"}) })
	receipt(t, a, good, invoice(t, a, "customer", good, "2026-11-01", "2026-11-10", 1000), "2026-11-10", 1000)
	receipt(t, a, bad, invoice(t, a, "customer", bad, "2026-06-01", "", 1000), "2026-06-02", 1000)
	for due, total := range map[string]int64{"2027-01-05": 1, "2026-12-26": 2, "2026-12-25": 4, "2026-11-26": 8, "2026-11-25": 16, "2026-10-27": 32, "2026-10-26": 64, "2026-09-27": 128, "2026-09-26": 256} {
		invoice(t, a, "customer", bad, "2026-06-01", due, total)
	}
	sup := add(t, tc, "suppliers", obj{"name": "پخش"})
	invoice(t, a, "supplier", sup, "2026-12-20", "", 700)

	get := func(name string) (rows []any, out obj) {
		t.Helper()
		tc.Do("GET", "/api/party-reports/"+name, nil, 200, &out)
		return out["rows"].([]any), out
	}
	rows, out := get("customer/aging")
	if len(rows) != 1 {
		t.Fatalf("%v", rows)
	}
	for key, want := range map[string]int64{"current": 3, "d30": 12, "d60": 48, "d90": 192, "d90p": 256, "other": 100, "balance": 611} {
		if num(t, rows[0].(obj), key) != want || num(t, out, "sums", key) != want {
			t.Errorf("aging %s = %v, want %d", key, rows[0].(obj)[key], want)
		}
	}
	rows, _ = get("supplier/aging")
	if num(t, rows[0].(obj), "d30") != 700 || num(t, rows[0].(obj), "balance") != 700 || num(t, rows[0].(obj), "other") != 0 {
		t.Errorf("%v", rows)
	}
	rows, _ = get("customer/debtors")
	if len(rows) != 1 || num(t, rows[0].(obj), "amount") != 611 || num(t, rows[0].(obj), "overdue") != 508 {
		t.Errorf("%v", rows)
	}
	if rows, _ = get("supplier/creditors"); len(rows) != 1 || num(t, rows[0].(obj), "amount") != 700 {
		t.Errorf("%v", rows)
	}
	if rows, _ = get("customer/creditors"); len(rows) != 0 {
		t.Errorf("%v", rows)
	}
	rows, _ = get("customer/payers")
	if len(rows) != 2 || num(t, rows[0].(obj), "id") != good || num(t, rows[0].(obj), "rate") != 10_000 || num(t, rows[1].(obj), "on_time") != 0 || num(t, rows[1].(obj), "late") != 8 {
		t.Errorf("%v", rows)
	}
	if rows, _ = get("customer/inactive?days=30"); len(rows) != 3 || num(t, rows[0].(obj), "id") != bad {
		t.Errorf("%v", rows)
	}
	if rows, _ = get("customer/inactive?days=100"); len(rows) != 2 || num(t, rows[1].(obj), "id") != quiet || num(t, rows[1].(obj), "days") != 359 {
		t.Errorf("%v", rows)
	}
	if rows, _ = get("customer/birthdays"); len(rows) != 1 || rows[0].(obj)["is_today"] != true || num(t, rows[0].(obj), "age") != 36 {
		t.Errorf("%v", rows)
	}
	if rows, _ = get("customer/birthdays?month=3"); len(rows) != 1 {
		t.Errorf("%v", rows)
	}
	tc.Do("GET", "/api/party-reports/supplier/birthdays", nil, 404, nil)
}

func TestInstallmentsInReports(t *testing.T) {
	a, tc := setup(t)
	id := add(t, tc, "customers", obj{"name": "قسطی"})
	sale := invoice(t, a, "customer", id, "2026-10-01", "", 3000)
	coretest.Must(t, a, func(c *Ctx) error {
		if err := c.Tx.Update("sales", sale, M{"is_installment": 1}); err != nil {
			return err
		}
		for i, due := range []string{"2026-11-01", "2026-12-01", "2027-01-01"} {
			if _, err := c.Tx.Insert("installments", M{"sale_id": sale, "customer_id": id, "seq": i + 1, "due_date": due, "amount": 1000}); err != nil {
				return err
			}
		}
		return nil
	})
	r := receipt(t, a, id, sale, "2026-11-01", 1000)
	coretest.Must(t, a, func(c *Ctx) error {
		c.Tx.Insert("installment_payments", M{"installment_id": 1, "receipt_id": r, "amount": 1000})
		return c.Tx.Update("installments", 1, M{"paid": 1000, "status": "paid"})
	})
	var out obj
	tc.Do("GET", "/api/party-reports/customer/aging", nil, 200, &out)
	if num(t, out, "sums", "current") != 1000 || num(t, out, "sums", "d30") != 1000 || num(t, out, "sums", "other") != 0 {
		t.Errorf("%v", out)
	}
	tc.Do("GET", "/api/party-reports/customer/payers", nil, 200, &out)
	if row := out["rows"].([]any)[0].(obj); num(t, row, "rate") != 5000 {
		t.Errorf("%v", row)
	}
	tc.Do("GET", fmt.Sprintf("/api/customers/%d/statement", id), nil, 200, &out)
	if len(out["installments"].([]any)) != 2 {
		t.Errorf("%v", out["installments"])
	}
	tc.Do("GET", fmt.Sprintf("/api/customers/%d", id), nil, 200, &out)
	if inv := out["open_invoices"].([]any)[0].(obj); num(t, out, "totals", "overdue") != 1000 || num(t, out, "totals", "open") != 2000 || inv["next_due"] != "2026-12-01" {
		t.Errorf("only the late instalment is overdue: %v", out["totals"])
	}
}

func TestLoyaltyAndGroups(t *testing.T) {
	_, tc := setup(t)
	id := add(t, tc, "customers", obj{"name": "عضو"})
	path := fmt.Sprintf("/api/customers/%d/points", id)
	tc.Do("POST", path, obj{"points": 20}, 400, nil)
	tc.Do("POST", path, obj{"points": 20, "reason": "هدیه"}, 200, nil)
	tc.Do("POST", path, obj{"points": -21, "reason": "x"}, 400, nil)
	tc.Do("POST", path, obj{"points": -5, "reason": "اصلاح"}, 200, nil)
	tc.Do("PUT", "/api/loyalty/settings", obj{"loyalty_enabled": true, "loyalty_rial_per_point": 0, "loyalty_point_value": 1}, 400, nil)
	tc.Do("PUT", "/api/loyalty/settings", obj{"loyalty_enabled": true, "loyalty_rial_per_point": 500000, "loyalty_point_value": 2000}, 200, nil)
	var out obj
	tc.Do("GET", "/api/loyalty", nil, 200, &out)
	if num(t, out, "sums", "points") != 15 || num(t, out, "sums", "value") != 30_000 || num(t, out, "settings", "loyalty_enabled") != 1 {
		t.Errorf("%v", out)
	}
	tc.Do("POST", "/api/customer-groups", obj{"name": "عادی"}, 400, nil)
	tc.Do("POST", "/api/customer-groups", obj{"name": "دانشجو", "discount_rate": 500, "price_level_id": 2}, 200, &out)
	g := num(t, out, "id")
	tc.Do("PUT", fmt.Sprintf("/api/customers/%d", id), obj{"group_id": g}, 200, nil)
	tc.Do("DELETE", fmt.Sprintf("/api/customer-groups/%d", g), nil, 400, nil)
	tc.Do("PUT", fmt.Sprintf("/api/customers/%d", id), obj{"group_id": nil}, 200, nil)
	tc.Do("PUT", fmt.Sprintf("/api/customer-groups/%d", g), obj{"name": "دانشجویان"}, 200, nil)
	tc.Do("DELETE", fmt.Sprintf("/api/customer-groups/%d", g), nil, 200, nil)
}

func TestImport(t *testing.T) {
	a, tc := setup(t)
	add(t, tc, "customers", obj{"name": "قدیمی", "phone": "09120000001"})
	var file bytes.Buffer
	cols := []xlsx.Column{}
	for _, l := range []string{"ردیف", "کد", "نام", "نام خانوادگی", "تلفن همراه", "کد ملی", "گروه مشتری", "تاریخ تولد", "مانده بدهکار", "مانده بستانکار"} {
		cols = append(cols, xlsx.Column{Label: l})
	}
	if err := xlsx.Write(&file, "x", cols, [][]any{
		{"1", "50", "سارا", "نوری", "9121111111", "84575948", "ویژه", "1360/05/02", "1,500", ""},
		{"2", "", "تکراری", "", "09120000001", "", "", "", "", ""},
		{"3", "", "بد", "", "", "", "", "", "abc", ""},
		{"4", "", "رضا", "", "", "", "ویژه", "", "", "200"},
	}, xlsx.Options{}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1/api/party-import/customer/read", &file)
	r.Header.Set("X-Token", tc.Token)
	w := httptest.NewRecorder()
	a.Server(http.NotFoundHandler()).ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var read obj
	tc.Do("GET", "/api/health", nil, 200, nil)
	decodeJSON(t, w.Body.Bytes(), &read)
	want := obj{"code": 1.0, "name": 2.0, "last_name": 3.0, "phone": 4.0, "national_id": 5.0, "group": 6.0, "birth_date": 7.0, "debit": 8.0, "credit": 9.0}
	if fmt.Sprint(read["guess"]) != fmt.Sprint(want) {
		t.Errorf("guess %v", read["guess"])
	}
	body := obj{"map": read["guess"], "rows": read["rows"], "first_row": read["first_row"], "unit": "toman", "dry": true}
	var out obj
	for _, dry := range []bool{true, false, false} {
		body["dry"] = dry
		tc.Do("POST", "/api/party-import/customer", body, 200, &out)
		t.Log(dry, out["counts"])
	}
	if num(t, out, "counts", "duplicate") != 3 || num(t, out, "counts", "ok") != 0 { // third run: nothing is added twice
		t.Errorf("%v", out)
	}
	var list obj
	tc.Do("GET", "/api/customers?q=50", nil, 200, &list)
	row := list["rows"].([]any)[0].(obj)
	if num(t, list, "total") != 1 || row["name"] != "سارا نوری" || row["phone"] != "09121111111" || row["national_id"] != "0084575948" || row["birth_date"] != "1981-07-24" || row["group_name"] != "ویژه" || num(t, row, "balance") != 15_000 {
		t.Errorf("%v", list)
	}
	tc.Do("GET", "/api/customers", nil, 200, &list)
	if num(t, list, "total") != 3 || num(t, list, "sums", "balance") != 13_000 {
		t.Errorf("%v", list)
	}
}

func TestPermissions(t *testing.T) {
	a, tc := setup(t)
	coretest.Must(t, a, func(c *Ctx) error {
		for _, r := range []string{"seller", "storekeeper"} {
			if _, err := c.AddUser(r, r, nil); err != nil {
				return err
			}
		}
		return nil
	})
	id := add(t, tc, "customers", obj{"name": "x", "opening": 5})
	sup := add(t, tc, "suppliers", obj{"name": "y"})
	seller, keeper := coretest.Login(t, a, "seller", "secret1"), coretest.Login(t, a, "storekeeper", "secret1")
	seller.Do("POST", "/api/customers", obj{"name": "تازه"}, 200, nil)
	seller.Do("POST", "/api/customers", obj{"name": "تازه", "opening": 5}, 403, nil)
	seller.Do("POST", "/api/party-adjustments", obj{"party_type": "customer", "party_id": id, "kind": "debit", "amount": 5, "doc_date": today}, 403, nil)
	seller.Do("GET", fmt.Sprintf("/api/suppliers/%d", sup), nil, 403, nil)
	seller.Do("GET", "/api/party-adjustments?party_type=supplier&party_id=1", nil, 403, nil)
	seller.Do("PUT", "/api/loyalty/settings", obj{}, 403, nil)
	seller.Do("GET", "/api/party-reports/supplier/aging", nil, 403, nil)
	var out obj
	seller.Do("GET", fmt.Sprintf("/api/customers/%d", id), nil, 200, &out)
	if out["money"] != nil || out["checks"] != nil || out["installments"] != nil || out["invoices"] == nil {
		t.Errorf("seller sees too much: %v", out)
	}
	keeper.Do("GET", "/api/customers", nil, 403, nil)
	keeper.Do("GET", fmt.Sprintf("/api/customers/%d/statement", id), nil, 403, nil)
}
