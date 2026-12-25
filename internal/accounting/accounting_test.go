package accounting

import (
	"fmt"
	"strings"
	"testing"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

type fixture struct {
	t        *testing.T
	a        *core.App
	admin    *coretest.Client
	acc      map[string]int64
	customer int64
	supplier int64
	branch2  int64
}

var lastYear, thisYear = core.JalaliToISO(1404, 8, 10), core.JalaliToISO(1405, 5, 10)

const lastEnd, thisStart = "2026-03-20", "2026-03-21"

func setup(t *testing.T) *fixture {
	f := &fixture{t: t, a: coretest.New(t), acc: map[string]int64{}}
	Register(f.a)
	coretest.Must(t, f.a, func(c *core.Ctx) error {
		rows, err := c.Tx.Rows("SELECT id,sys_key,code FROM accounts")
		if err != nil {
			return err
		}
		for _, r := range rows {
			f.acc[core.S(r, "sys_key")], f.acc[core.S(r, "code")] = core.I(r, "id"), core.I(r, "id")
		}
		if f.customer, err = c.AddParty("customer", "درمانگاه آزمون"); err != nil {
			return err
		}
		if f.supplier, err = c.AddParty("supplier", "پخش آزمون"); err != nil {
			return err
		}
		if f.branch2, err = c.Tx.Insert("branches", core.M{"name": "شعبهٔ دو"}); err != nil {
			return err
		}
		for _, u := range []struct {
			name, role string
			branch     *int64
		}{{"seller", "seller", nil}, {"manager", "manager", nil}, {"acc2", "accountant", &f.branch2}} {
			if _, err := c.AddUser(u.name, u.role, u.branch); err != nil {
				return err
			}
		}
		return nil
	})
	f.admin = coretest.Login(t, f.a, "admin", "secret1")
	return f
}

func (f *fixture) books() {
	f.t.Helper()
	coretest.Must(f.t, f.a, func(c *core.Ctx) error { return c.CheckBooks() })
}

// cash posts one cash movement against an account.
func (f *fixture) cash(date string, amount int64, src string, branch int64, counter ...core.Line) {
	f.t.Helper()
	coretest.Must(f.t, f.a, func(c *core.Ctx) error {
		n, err := c.Next("test")
		if err != nil {
			return err
		}
		l, err := c.MoveCash("cashbox", 1, amount, date, "cash", "", "آزمون", src, n)
		if err != nil {
			return err
		}
		_, err = c.Post(core.Entry{Date: date, Desc: "گردش آزمون", SourceType: src, SourceID: n, BranchID: branch, Lines: append(counter, l)})
		return err
	})
}

func (f *fixture) post(date, src string, branch int64, lines ...core.Line) (id int64) {
	f.t.Helper()
	coretest.Must(f.t, f.a, func(c *core.Ctx) (err error) {
		id, err = c.Post(core.Entry{Date: date, Desc: "سند خودکار آزمون", SourceType: src, SourceID: 1, BranchID: branch, Lines: lines})
		return
	})
	return
}

// year writes the same business into one year: 1000 sales on credit, 100 returned, 50 discount, 30 carriage, COGS 400,
// 800 collected, 200 rent, 60 other income, 70 drawings. Net sales 880, gross 480, net profit 340.
func (f *fixture) year(date string, branch int64) {
	cu := core.Party{Type: "customer", ID: f.customer}
	coretest.Must(f.t, f.a, func(c *core.Ctx) error {
		p, err := c.AddProduct(fmt.Sprintf("%s-%d", date, branch), "کالا", 400, 1000, nil)
		if err != nil {
			return err
		}
		wh, _ := c.Tx.Int("SELECT id FROM warehouses WHERE branch_id=?", branch)
		if wh == 0 {
			if wh, err = c.Tx.Insert("warehouses", core.M{"name": fmt.Sprint("انبار شعبهٔ ", branch), "branch_id": branch}); err != nil {
				return err
			}
		}
		if err := c.OpeningStock(p, wh, 1000, 400, date); err != nil {
			return err
		}
		_, cost, err := c.StockOut(core.StockMove{Date: date, Kind: "sale", ProductID: p, WarehouseID: wh, Qty: 1000, SourceType: "sale", SourceID: 1})
		if err != nil {
			return err
		}
		_, err = c.Post(core.Entry{Date: date, Desc: "بهای فروش", SourceType: "sale", SourceID: 1, BranchID: branch, Lines: []core.Line{core.Dr("cogs", cost), core.Cr("inventory", cost)}})
		return err
	})
	f.post(date, "sale", branch, core.Dr("ar", 980, cu), core.Dr("sales_discount", 50), core.Cr("sales", 1000), core.Cr("sales_extra", 30))
	f.post(date, "sale_return", branch, core.Dr("sales_return", 100), core.Cr("ar", 100, cu))
	f.cash(date, 800, "receipt", branch, core.Cr("ar", 800, cu))
	f.cash(date, -200, "expense", branch, core.Dr("exp_rent", 200))
	f.cash(date, 60, "income", branch, core.Cr("other_income", 60))
	f.cash(date, -70, "payment", branch, core.Dr("drawings", 70))
}

func (f *fixture) get(path string) core.M {
	f.t.Helper()
	out := core.M{}
	f.admin.Do("GET", path, nil, 200, &out)
	return out
}

func (f *fixture) refuse(method, path string, body any, want string) {
	f.t.Helper()
	if got := f.admin.Do(method, path, body, 400, nil); !strings.Contains(got, want) {
		f.t.Errorf("%s %s: %s, want %q", method, path, got, want)
	}
}

func num(m core.M, k string) int64 { return core.I(m, k) }

func TestAccounts(t *testing.T) {
	f := setup(t)
	f.year(thisYear, 1)
	rows := f.get("/api/accounts")["rows"].([]any)
	byCode := map[string]core.M{}
	for _, r := range rows {
		m := core.M(r.(map[string]any))
		byCode[core.S(m, "code")] = m
	}
	if num(byCode["1"], "balance") != 670 || num(byCode["11"], "balance") != 590 || num(byCode["1201"], "balance") != 80 {
		t.Errorf("tree balances: %v %v %v", byCode["1"], byCode["11"], byCode["1201"])
	}
	add := func(code string, parent int64) core.M {
		return core.M{"code": code, "name": "حساب آزمون", "parent_id": parent}
	}
	var out struct{ ID int64 }
	f.admin.Do("POST", "/api/accounts", add("۷۳", f.acc["7"]), 200, &out)
	total := out.ID
	f.refuse("POST", "/api/accounts", add("7201", f.acc["72"]), "استفاده شده")
	f.refuse("POST", "/api/accounts", add("8101", f.acc["72"]), "شروع شود")
	f.refuse("POST", "/api/accounts", add("7201x", f.acc["72"]), "رقم")
	f.refuse("POST", "/api/accounts", add("720101", f.acc["waste"]), "معین")
	f.refuse("POST", "/api/accounts", core.M{"code": "8", "name": "گروه"}, "نوع گروه")
	f.admin.Do("POST", "/api/accounts", core.M{"code": "8", "name": "گروه", "type": "asset"}, 200, nil)
	f.admin.Do("POST", "/api/accounts", add("7301", total), 200, &out)
	leaf := fmt.Sprintf("/api/accounts/%d", out.ID)
	f.admin.Do("PUT", leaf, core.M{"code": "7250", "parent_id": f.acc["72"]}, 200, nil)
	f.refuse("PUT", leaf, core.M{"code": "1150", "parent_id": f.acc["11"]}, "همان نوع")
	f.admin.Do("DELETE", fmt.Sprintf("/api/accounts/%d", total), nil, 200, nil)

	cash := fmt.Sprintf("/api/accounts/%d", f.acc["cash"])
	f.admin.Do("PUT", cash, core.M{"name": "صندوق فروشگاه"}, 200, nil)
	f.refuse("PUT", cash, core.M{"code": "1199"}, "فقط نام")
	f.refuse("PUT", cash, core.M{"active": false}, "غیرفعال نمی‌شود")
	f.refuse("DELETE", cash, nil, "حذف نمی‌شود")
	f.refuse("DELETE", fmt.Sprintf("/api/accounts/%d", f.acc["12"]), nil, "زیرمجموعه")

	f.admin.Do("POST", "/api/journal", manual(line(out.ID, 500, 0), line(f.acc["capital"], 0, 500)), 200, nil)
	f.refuse("DELETE", leaf, nil, "استفاده شده")
	f.admin.Do("PUT", leaf, core.M{"active": false}, 200, nil)
	f.refuse("POST", "/api/journal", manual(line(out.ID, 500, 0), line(f.acc["capital"], 0, 500)), "غیرفعال")
	f.books()
}

func line(acc, d, c int64, party ...any) core.M {
	m := core.M{"account_id": acc, "debit": d, "credit": c}
	if len(party) == 2 {
		m["party_type"], m["party_id"] = party[0], party[1]
	}
	return m
}

func manual(lines ...core.M) core.M {
	return core.M{"entry_date": "2026-12-20", "description": "سند آزمون", "lines": lines}
}

func TestManualEntry(t *testing.T) {
	f := setup(t)
	good := manual(line(f.acc["ar"], 700, 0, "customer", f.customer), line(f.acc["exp_misc"], 300, 0), line(f.acc["capital"], 0, 1000))
	for _, k := range []struct {
		body core.M
		want string
	}{
		{manual(line(f.acc["exp_misc"], 10, 0), line(f.acc["capital"], 0, 9)), "متوازن نیست"},
		{manual(line(f.acc["exp_misc"], 10, 0)), "دو ردیف"},
		{manual(line(f.acc["exp_misc"], 10, 10), line(f.acc["capital"], 0, 9)), "ردیف 1"},
		{manual(line(f.acc["exp_misc"], -5, 0), line(f.acc["capital"], 0, -5)), "مبلغ درست"},
		{manual(line(f.acc["cash"], 10, 0), line(f.acc["capital"], 0, 10)), "دریافت و پرداخت"},
		{manual(line(f.acc["bank"], 10, 0), line(f.acc["capital"], 0, 10)), "دریافت و پرداخت"},
		{manual(line(f.acc["inventory"], 10, 0), line(f.acc["capital"], 0, 10)), "انبار"},
		{manual(line(f.acc["notes_pay"], 10, 0), line(f.acc["capital"], 0, 10)), "چک"},
		{manual(line(f.acc["ar"], 10, 0), line(f.acc["capital"], 0, 10)), "مشتری"},
		{manual(line(f.acc["ap"], 10, 0, "customer", f.customer), line(f.acc["capital"], 0, 10)), "تأمین‌کننده"},
		{manual(line(f.acc["ar"], 10, 0, "customer", 999), line(f.acc["capital"], 0, 10)), "پیدا نشد"},
		{manual(line(f.acc["exp_misc"], 10, 0, "bank", 1), line(f.acc["capital"], 0, 10)), "طرف حساب"},
		{manual(line(f.acc["11"], 10, 0), line(f.acc["capital"], 0, 10)), "معین"},
	} {
		f.refuse("POST", "/api/journal", k.body, k.want)
	}
	future := manual(line(f.acc["exp_misc"], 10, 0), line(f.acc["capital"], 0, 10))
	future["entry_date"] = "2027-02-01"
	f.refuse("POST", "/api/journal", future, "بعد از امروز")

	var e struct{ ID, Number int64 }
	f.admin.RequestID = "one"
	f.admin.Do("POST", "/api/journal", good, 200, &e)
	f.admin.Do("POST", "/api/journal", good, 200, nil) // double submit
	f.admin.RequestID = ""
	list := f.get("/api/journal?kind=manual")
	if num(list, "total") != 1 || core.I(list["sums"].(map[string]any), "amount") != 1000 {
		t.Errorf("list %v", list)
	}
	path := fmt.Sprintf("/api/journal/%d", e.ID)
	if d := f.get(path); d["editable"] != true || len(d["lines"].([]any)) != 3 || d["lines"].([]any)[0].(map[string]any)["party_name"] != "درمانگاه آزمون" {
		t.Errorf("detail %v", d)
	}
	f.refuse("PUT", path, good, "دلیل")
	good["reason"], good["kind"] = "مبلغ 10% اشتباه بود", "adjust"
	good["lines"] = []core.M{line(f.acc["ar"], 600, 0, "customer", f.customer), line(f.acc["capital"], 0, 600)}
	var n struct{ ID int64 }
	f.admin.Do("PUT", path, good, 200, &n)
	f.refuse("PUT", path, good, "برگشت خورده")
	old, now := f.get(path), f.get(fmt.Sprintf("/api/journal/%d", n.ID))
	if old["editable"] != false || len(old["replaced_by"].([]any)) != 1 || len(now["replaces"].([]any)) != 1 || now["kind"] != "adjust" {
		t.Errorf("links: old %v new %v", old, now)
	}
	bal := func(want int64) {
		t.Helper()
		if b := f.get(fmt.Sprintf("/api/books/ledger?party_type=customer&party_id=%d", f.customer)); num(b, "closing") != want {
			t.Errorf("customer balance %d, want %d", num(b, "closing"), want)
		}
	}
	bal(600)
	f.refuse("POST", fmt.Sprintf("/api/journal/%d/reverse", n.ID), core.M{}, "دلیل")
	var r struct{ ID int64 }
	f.admin.Do("POST", fmt.Sprintf("/api/journal/%d/reverse", n.ID), core.M{"reason": "اشتباه"}, 200, &r)
	bal(0)
	f.refuse("POST", fmt.Sprintf("/api/journal/%d/reverse", r.ID), core.M{"reason": "x"}, "برگشت سند دیگری")

	auto := f.post(thisYear, "sale", 1, core.Dr("exp_misc", 5), core.Cr("capital", 5))
	f.refuse("PUT", fmt.Sprintf("/api/journal/%d", auto), good, "خودکار")
	f.refuse("POST", fmt.Sprintf("/api/journal/%d/reverse", auto), core.M{"reason": "x"}, "خودکار")
	if l := f.get("/api/journal?q=" + "%D8%AE%D9%88%D8%AF%DA%A9%D8%A7%D8%B1&source_type=sale&min_amount=5&max_amount=5"); num(l, "total") != 1 {
		t.Errorf("search %v", l)
	}
	f.books()
}

func TestBooks(t *testing.T) {
	f := setup(t)
	f.year(lastYear, 1)
	f.year(thisYear, 1)
	q := fmt.Sprintf("/api/books/ledger?account_id=%d&from=%s&to=2026-12-26", f.acc["11"], thisStart)
	b := f.get(q)
	rows := b["rows"].([]any)
	if num(b, "opening") != 590 || num(b, "closing") != 1180 || len(rows) != 4 {
		t.Fatalf("cash book %v", b)
	}
	for i, want := range []int64{1390, 1190, 1250, 1180} {
		if got := core.I(rows[i].(map[string]any), "balance"); got != want {
			t.Errorf("row %d balance %d, want %d", i, got, want)
		}
	}
	page := f.get(q + "&limit=2&offset=2")["rows"].([]any)
	if len(page) != 2 || core.I(page[0].(map[string]any), "balance") != 1250 {
		t.Errorf("second page %v", page)
	}
	if d := f.get("/api/books/daily?from=" + thisStart); num(d["sums"].(map[string]any), "debit") != num(d["sums"].(map[string]any), "credit") || num(d, "total") != 18 {
		t.Errorf("daily %v %v", d["sums"], d["total"])
	}
	f.refuse("GET", "/api/books/ledger", nil, "انتخاب کنید")
	f.admin.Do("GET", "/api/books/parties?type=bank", nil, 200, nil)
	f.books()
}

func TestStatements(t *testing.T) {
	f := setup(t)
	f.year(lastYear, 1)
	f.year(thisYear, 1)
	f.year(thisYear, f.branch2)
	f.post(thisYear, "sale", 1, core.Dr("exp_bank_fee", 7), core.Cr("salary_payable", 7))

	check := func(closed bool) {
		t.Helper()
		for level := 1; level <= 4; level++ {
			for _, c := range []string{"0", "1"} {
				tb := f.get(fmt.Sprintf("/api/statements/trial?level=%d&from=%s&closing=%s", level, thisStart, c))
				s := core.M(tb["sums"].(map[string]any))
				if tb["balanced"] != true || num(s, "debit") == 0 || num(s, "opening_debit") == 0 {
					t.Errorf("trial level %d: %v", level, s)
				}
			}
		}
		for _, d := range []string{lastEnd, thisStart, thisYear, "2026-12-26"} {
			if b := f.get("/api/statements/balance?date=" + d); b["balanced"] != true || num(b, "total_assets") == 0 {
				t.Errorf("balance sheet %s: %v", d, b)
			}
		}
		i := f.get("/api/statements/income?from=" + thisStart + "&to=2027-03-20")
		cur, prev := core.M(i["current"].(map[string]any)), core.M(i["previous"].(map[string]any))
		for k, want := range map[string][2]int64{"sales": {2000, 1000}, "returns": {200, 100}, "discounts": {100, 50}, "sales_extra": {60, 30}, "net_sales": {1760, 880}, "cogs": {800, 400},
			"gross_profit": {960, 480}, "expenses": {407, 200}, "other_income": {120, 60}, "net_profit": {673, 340}} {
			if num(cur, k) != want[0] || num(prev, k) != want[1] {
				t.Errorf("closed=%v income %s: %d and %d, want %v", closed, k, num(cur, k), num(prev, k), want)
			}
		}
		cf := f.get("/api/statements/cashflow?from=" + thisStart)
		got := map[string]int64{}
		for _, g := range cf["groups"].([]any) {
			got[core.S(g.(map[string]any), "key")] = num(g.(map[string]any), "amount")
		}
		if cf["balanced"] != true || num(cf, "opening") != 590 || num(cf, "closing") != 1770 || got["customers"] != 1600 || got["expenses"] != -400 || got["income"] != 120 || got["owner"] != -140 {
			t.Errorf("cash flow %v", cf)
		}
	}
	check(false)

	b := f.get("/api/statements/balance")
	if num(b, "period_profit") != 673 || num(b, "earlier_profit") != 340 {
		t.Errorf("profit lines %v", b)
	}
	b = f.get(fmt.Sprintf("/api/statements/balance?branch_id=%d", f.branch2))
	if b["balanced"] != true || num(b, "period_profit") != 340 {
		t.Errorf("branch sheet %v", b)
	}

	// close last year, then everything above must still hold
	last := f.period(lastEnd)
	f.admin.Do("POST", last+"/close", core.M{}, 200, nil)
	check(true)
	b = f.get("/api/statements/balance")
	if num(b, "period_profit") != 673 || num(b, "earlier_profit") != 0 {
		t.Errorf("after closing %v", b)
	}
	f.admin.Do("POST", last+"/opening", nil, 200, nil)
	check(true)
	f.refuse("POST", last+"/opening", nil, "قبلاً")
	f.admin.Do("POST", last+"/reopen", core.M{"reason": "اصلاح"}, 200, nil)
	check(false)
	if b = f.get("/api/statements/balance"); num(b, "earlier_profit") != 340 {
		t.Errorf("after reopening %v", b)
	}
	f.books()
}

// period returns the API path of the period holding a date.
func (f *fixture) period(date string) (path string) {
	coretest.Must(f.t, f.a, func(c *core.Ctx) error {
		id, err := c.Tx.Int("SELECT id FROM fiscal_periods WHERE ? BETWEEN start_date AND end_date", date)
		path = fmt.Sprintf("/api/periods/%d", id)
		return err
	})
	return
}

func TestPeriods(t *testing.T) {
	f := setup(t)
	f.year(lastYear, 1)
	f.year(lastYear, f.branch2)
	f.year(thisYear, 1)
	last, this := f.period(lastEnd), f.period(thisYear)

	f.refuse("POST", "/api/periods", core.M{"name": "x", "start_date": "2026-03-01", "end_date": "2026-05-01"}, "هم‌پوشانی")
	f.refuse("PUT", last, core.M{"end_date": "2026-03-10"}, "سند ثبت شده")
	f.admin.Do("PUT", last, core.M{"name": "سال ۱۴۰۴"}, 200, nil)
	var out struct{ ID int64 }
	f.admin.Do("POST", "/api/periods", core.M{"name": "دور", "start_date": "2028-03-20", "end_date": "2029-03-19"}, 200, &out)
	if w := f.get("/api/periods")["warnings"].([]any); len(w) != 1 {
		t.Errorf("gap warnings %v", w)
	}
	f.admin.Do("DELETE", fmt.Sprintf("/api/periods/%d", out.ID), nil, 200, nil)
	f.refuse("DELETE", last, nil, "حذف نمی‌شود")

	f.refuse("POST", this+"/close", core.M{}, "بسته می‌شود")
	f.refuse("POST", last+"/opening", nil, "اول دوره را ببندید")
	draft := func(n int64) {
		coretest.Must(t, f.a, func(c *core.Ctx) error {
			if n == 0 {
				_, err := c.Tx.Exec("DELETE FROM stock_counts")
				return err
			}
			_, err := c.Tx.Insert("stock_counts", core.M{"number": n, "doc_date": lastYear, "warehouse_id": 1, "created_at": c.Stamp()})
			return err
		})
	}
	draft(1)
	f.refuse("POST", last+"/close", core.M{}, "انبارگردانی")
	if ch := f.get(last + "/checks"); num(ch, "net_profit") != 680 || num(ch, "drawings") != 140 || len(ch["checks"].([]any)) != 6 {
		t.Errorf("checks %v", ch)
	}
	var closed struct{ Entries int }
	f.admin.Do("POST", last+"/close", core.M{"accept_warnings": true}, 200, &closed)
	if closed.Entries != 2 {
		t.Errorf("%d closing entries, want one per branch", closed.Entries)
	}
	f.refuse("POST", last+"/close", core.M{}, "قبلاً")
	f.refuse("POST", "/api/journal", core.M{"entry_date": lastYear, "description": "x", "lines": []core.M{line(f.acc["exp_misc"], 1, 0), line(f.acc["capital"], 0, 1)}}, "بسته شده")
	for _, k := range []struct {
		key  string
		want int64
	}{{"retained", -540}, {"drawings", 0}, {"sales", 0}, {"exp_rent", 0}} {
		if b := f.get(fmt.Sprintf("/api/books/ledger?account_id=%d&to=%s", f.acc[k.key], lastEnd)); num(b, "closing") != k.want {
			t.Errorf("%s after closing: %d, want %d", k.key, num(b, "closing"), k.want)
		}
	}
	if b := f.get(fmt.Sprintf("/api/statements/balance?date=%s&branch_id=%d", lastEnd, f.branch2)); b["balanced"] != true || num(b, "total_equity") != 670 {
		t.Errorf("branch after closing %v", b)
	}
	entry := f.get("/api/journal?kind=closing")["rows"].([]any)[0].(map[string]any)
	f.refuse("POST", fmt.Sprintf("/api/journal/%d/reverse", core.I(entry, "id")), core.M{"reason": "x"}, "دوره‌های مالی")
	f.refuse("POST", last+"/reopen", core.M{}, "دلیل")
	f.admin.Do("POST", last+"/opening", nil, 200, nil)
	f.books()
	f.admin.Do("POST", last+"/reopen", core.M{"reason": "اصلاح"}, 200, nil)
	draft(0)
	f.admin.Do("POST", last+"/close", core.M{}, 200, &closed) // the undone entries must not count as live
	if closed.Entries != 2 {
		t.Errorf("second closing wrote %d entries", closed.Entries)
	}
	if b := f.get(fmt.Sprintf("/api/books/ledger?account_id=%d", f.acc["retained"])); num(b, "closing") != -540 {
		t.Errorf("retained after second closing %d", num(b, "closing"))
	}
	f.books()
}

func TestSourceLinks(t *testing.T) {
	f := setup(t)
	var receipt int64
	coretest.Must(t, f.a, func(c *core.Ctx) (err error) {
		if receipt, err = c.CreateReceipt(core.MoneyDoc{Date: thisYear, Party: core.Party{Type: "customer", ID: f.customer}, Part: core.PayPart{Method: "cash", FundID: 1, Amount: 100}}); err != nil {
			return err
		}
		id, err := c.Tx.Insert("checks", core.M{"direction": "in", "number": "7788", "amount": 1, "due_date": thisYear, "status": "void", "created_at": c.Stamp()})
		if err != nil {
			return err
		}
		if err := c.CheckEvent(id, "bounce", thisYear, "open", "void", ""); err != nil {
			return err
		}
		_, err = c.Post(core.Entry{Date: thisYear, Desc: "چک", SourceType: "check_event", SourceID: 1, Lines: []core.Line{core.Dr("exp_bank_fee", 1), core.Cr("capital", 1)}})
		return err
	})
	for typ, want := range map[string][2]string{"receipt": {"1", fmt.Sprintf("receipts/%d", receipt)}, "check_event": {"7788", "checks/1"}} {
		r := core.M(f.get("/api/journal?source_type=" + typ)["rows"].([]any)[0].(map[string]any))
		if core.S(r, "source_number") != want[0] || core.S(r, "source_path") != want[1] {
			t.Errorf("%s: %v %v, want %v", typ, r["source_number"], r["source_path"], want)
		}
	}
	f.books()
}

func TestComparisonRange(t *testing.T) {
	f := setup(t)
	d := core.JalaliToISO
	for _, k := range []struct{ query, from, to string }{
		{"from=" + d(1404, 1, 1) + "&to=" + d(1404, 12, 29), d(1403, 1, 1), d(1403, 12, 30)},
		{"from=" + d(1405, 1, 1) + "&to=" + d(1405, 1, 31), d(1404, 12, 1), d(1404, 12, 29)},
		{"from=" + d(1405, 4, 1) + "&to=" + d(1405, 6, 31), d(1405, 1, 1), d(1405, 3, 31)},
		{"from=" + d(1405, 4, 5) + "&to=" + d(1405, 4, 8), d(1405, 4, 1), d(1405, 4, 4)},
		{"from=" + d(1405, 1, 1) + "&to=" + d(1405, 12, 29), d(1404, 1, 1), d(1404, 10, 5)}, // still running: today is 1405/10/05
		{"compare=year&from=" + d(1405, 4, 5) + "&to=" + d(1405, 4, 8), d(1404, 4, 5), d(1404, 4, 8)},
	} {
		p := core.M(f.get("/api/statements/income?" + k.query)["previous"].(map[string]any))
		if core.S(p, "from") != k.from || core.S(p, "to") != k.to {
			t.Errorf("%s: compared with %v to %v, want %s to %s", k.query, p["from"], p["to"], k.from, k.to)
		}
	}
}

func TestPermissions(t *testing.T) {
	f := setup(t)
	f.year(lastYear, 1)
	f.year(thisYear, f.branch2)
	seller := coretest.Login(t, f.a, "seller", "secret1")
	for _, p := range []string{"/api/accounts", "/api/journal", "/api/books/daily", "/api/statements/trial", "/api/periods"} {
		seller.Do("GET", p, nil, 403, nil)
	}
	manager := coretest.Login(t, f.a, "manager", "secret1")
	manager.Do("POST", f.period(lastEnd)+"/close", core.M{}, 403, nil)

	branch := coretest.Login(t, f.a, "acc2", "secret1")
	branch.Do("GET", "/api/journal?branch_id=1", nil, 403, nil)
	branch.Do("GET", "/api/statements/balance?branch_id=1", nil, 403, nil)
	branch.Do("POST", f.period(lastEnd)+"/close", core.M{}, 400, nil)
	var list, pl core.M
	branch.Do("GET", "/api/journal", nil, 200, &list)
	for _, r := range list["rows"].([]any) {
		if m := r.(map[string]any); core.I(m, "branch_id") != f.branch2 {
			t.Errorf("entry of another branch: %v", m)
		}
	}
	branch.Do("GET", "/api/statements/income", nil, 200, &pl)
	if n := core.I(pl["current"].(map[string]any), "net_profit"); n != 340 {
		t.Errorf("branch profit %d", n)
	}
	var id int64
	coretest.Must(t, f.a, func(c *core.Ctx) (err error) {
		id, err = c.Tx.Int("SELECT id FROM journal_entries WHERE branch_id=1 LIMIT 1")
		return
	})
	branch.Do("GET", fmt.Sprintf("/api/journal/%d", id), nil, 403, nil)
	var out struct{ ID int64 }
	branch.Do("POST", "/api/journal", manual(line(f.acc["exp_misc"], 10, 0), line(f.acc["capital"], 0, 10)), 200, &out)
	branch.Do("GET", fmt.Sprintf("/api/journal/%d", out.ID), nil, 200, nil)
	f.books()
}
