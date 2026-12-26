package reports

import (
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// Today in the tests is 5 دی 1405 (2026-12-26). آذر 1405 = 2026-11-22 … 2026-12-21, دی starts on 2026-12-22.
const (
	azar1, azar10, azar30 = "2026-11-22", "2026-12-01", "2026-12-21"
	dey1, dey5            = "2026-12-22", "2026-12-26"
	aban5                 = "2026-10-27"
	azar1404              = "2025-12-01"
	opened                = "2025-04-01"
)

type item struct {
	product, qty, price, discount int64 // qty in pieces
}

type sale struct {
	date, method         string // method "" = on credit
	customer, seller     int64
	branch               int64
	items                []item
	invoiceDiscount, tax int64
	extra, fee           int64
}

// shop is a small set of helpers that post documents by the ledger rules the sales and expense modules follow.
type shop struct {
	t testing.TB
	*core.Ctx
}

func (s shop) must(id int64, err error) int64 {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func (s shop) ok(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

// sale writes stock, ledger and rows of an invoice. id 0 = new.
func (s shop) sale(id int64, d sale) int64 {
	s.t.Helper()
	branch := max(d.branch, 1)
	var gross, itemDiscount, cost int64
	head := core.M{"doc_date": d.date, "branch_id": branch, "warehouse_id": branch, "invoice_discount": d.invoiceDiscount, "tax": d.tax, "extra": d.extra, "installment_fee": d.fee, "status": "posted", "updated_at": s.Stamp()}
	if d.customer != 0 {
		head["customer_id"] = d.customer
	}
	if d.seller != 0 {
		head["seller_id"] = d.seller
	}
	weights := make([]int64, len(d.items))
	for n, i := range d.items {
		weights[n] = i.qty * i.price
		gross += weights[n]
		itemDiscount += i.discount
	}
	total := gross - itemDiscount - d.invoiceDiscount + d.tax + d.extra + d.fee
	head["gross"], head["item_discount"], head["total"] = gross, itemDiscount, total
	if id == 0 {
		head["created_at"], head["number"] = s.Stamp(), fmt.Sprint(s.must(s.Next("sale")))
		id = s.must(s.Tx.Insert("sales", head))
	} else {
		s.ok(s.Tx.Update("sales", id, head))
	}
	share := core.Distribute(d.invoiceDiscount, weights)
	for n, i := range d.items {
		line := s.must(s.Tx.Insert("sale_items", core.M{"sale_id": id, "line_no": n + 1, "product_id": i.product, "unit_id": 1, "unit_qty": i.qty * 1000, "qty": i.qty * 1000, "price": i.price, "gross": weights[n], "discount": i.discount, "invoice_discount": share[n], "net": weights[n] - i.discount - share[n]}))
		_, c, err := s.StockOut(core.StockMove{Date: d.date, Kind: "sale", ProductID: i.product, WarehouseID: branch, Qty: i.qty * 1000, SourceType: "sale", SourceID: id, LineID: line})
		s.ok(err)
		s.ok(s.Tx.Update("sale_items", line, core.M{"cost": c}))
		cost += c
	}
	s.ok(s.Tx.Update("sales", id, core.M{"cost": cost}))
	s.must(s.Post(core.Entry{Date: d.date, Desc: "فاکتور فروش", SourceType: "sale", SourceID: id, BranchID: branch, Lines: []core.Line{
		core.Dr("ar", total, core.Party{Type: "customer", ID: d.customer}), core.Dr("sales_discount", itemDiscount+d.invoiceDiscount), core.Cr("sales", gross), core.Cr("vat_out", d.tax), core.Cr("sales_extra", d.extra), core.Cr("installment_income", d.fee),
		core.Dr("cogs", cost), core.Cr("inventory", cost)}}))
	if d.method != "" {
		m := core.MoneyDoc{Date: d.date, AllocType: "sale", AllocID: id, SourceType: "sale", SourceID: id,
			Part: core.PayPart{Method: d.method, FundType: "cashbox", FundID: 1, Amount: total, Check: &core.CheckInput{Number: "77", DueDate: "2026-12-30"}}}
		if d.customer != 0 {
			m.Party = core.Party{Type: "customer", ID: d.customer}
		}
		s.must(s.CreateReceipt(m))
	}
	return id
}

func (s shop) edit(id int64, d sale) {
	s.t.Helper()
	s.ok(s.ReverseDoc("sale", id, "آزمون", core.ReverseOpts{}))
	if _, err := s.Tx.Exec("DELETE FROM sale_items WHERE sale_id=?", id); err != nil {
		s.t.Fatal(err)
	}
	s.sale(id, d)
}

func (s shop) void(id int64) {
	s.t.Helper()
	s.ok(s.ReverseDoc("sale", id, "آزمون", core.ReverseOpts{}))
	s.ok(s.Tx.Update("sales", id, core.M{"status": "void"}))
}

// giveBack returns some pieces of the first line of a sale.
func (s shop) giveBack(saleID, pieces int64, date string) {
	s.t.Helper()
	l, err := s.Tx.Row("SELECT i.*,x.customer_id,x.branch_id,x.warehouse_id FROM sale_items i JOIN sales x ON x.id=i.sale_id WHERE i.sale_id=? ORDER BY i.id LIMIT 1", saleID)
	s.ok(err)
	q := pieces * 1000
	net, cost := core.MulDiv(core.I(l, "net"), q, core.I(l, "qty")), core.MulDiv(core.I(l, "cost"), q, core.I(l, "qty"))
	id := s.must(s.Tx.Insert("sales_returns", core.M{"number": s.must(s.Next("sale_return")), "sale_id": saleID, "doc_date": date, "customer_id": l["customer_id"], "branch_id": l["branch_id"], "warehouse_id": l["warehouse_id"], "net": net, "total": net, "cost": cost, "created_at": s.Stamp()}))
	s.must(s.Tx.Insert("sales_return_items", core.M{"return_id": id, "sale_item_id": l["id"], "product_id": l["product_id"], "qty": q, "net": net, "cost": cost}))
	s.must(s.StockIn(core.StockMove{Date: date, Kind: "sale_return", ProductID: core.I(l, "product_id"), WarehouseID: core.I(l, "warehouse_id"), Qty: q, Value: cost, SourceType: "sale_return", SourceID: id}))
	s.must(s.Post(core.Entry{Date: date, Desc: "مرجوعی", SourceType: "sale_return", SourceID: id, BranchID: core.I(l, "branch_id"), Lines: []core.Line{
		core.Dr("sales_return", net), core.Cr("ar", net, core.Party{Type: "customer", ID: core.I(l, "customer_id")}), core.Dr("inventory", cost), core.Cr("cogs", cost)}}))
}

func (s shop) expense(date, account string, amount int64) int64 {
	s.t.Helper()
	category := s.must(s.Tx.Int("SELECT id FROM expense_categories WHERE account_id=(SELECT id FROM accounts WHERE sys_key=?)", account))
	id := s.must(s.Tx.Insert("expenses", core.M{"number": s.must(s.Next("expense")), "doc_date": date, "category_id": category, "amount": amount, "fund_type": "cashbox", "fund_id": 1, "branch_id": 1, "created_at": s.Stamp()}))
	l, err := s.MoveCash("cashbox", 1, -amount, date, "cash", "", "هزینه", "expense", id)
	s.ok(err)
	s.must(s.Post(core.Entry{Date: date, Desc: "هزینه", SourceType: "expense", SourceID: id, BranchID: 1, Lines: []core.Line{core.Dr(account, amount), l}}))
	return id
}

type fixture struct {
	app      *core.App
	web      *coretest.Client
	products []int64
	ali      int64
}

// newShop has two products (cost 1000 and 5000), 100 pieces each, 1,000,000 rials of opening cash, and:
//
//	آذر 1405: sale A 10×2000 − 1000 discount + 500 carriage (cash); sale B 2×9000 on credit, edited to 3×9000; sale C voided;
//	          2 pieces of A returned; rent 4000; bank fee 300 cancelled; waste 1000; other income 700.
//	آبان 1405: one sale 1×2000 cash. آذر 1404: one sale 1×9000 cash. دی 1405: sale 1×2000 on credit.
func newShop(t *testing.T) fixture {
	a := coretest.New(t)
	Register(a)
	f := fixture{app: a}
	coretest.Must(t, a, func(c *core.Ctx) error {
		s := shop{t, c}
		cat := s.must(c.Tx.Insert("product_categories", core.M{"name": "تجهیزات"}))
		sub := s.must(c.Tx.Insert("product_categories", core.M{"name": "فشارسنج", "parent_id": cat}))
		p1 := s.must(c.AddProduct("1", "نوار تست", 1000, 2000, core.M{"min_stock": 90_000, "category_id": cat}))
		p2 := s.must(c.AddProduct("2", "فشارسنج", 5000, 9000, core.M{"category_id": sub}))
		f.products = []int64{p1, p2}
		s.ok(c.OpeningStock(p1, 1, 100_000, 100_000, opened))
		s.ok(c.OpeningStock(p2, 1, 100_000, 500_000, opened))
		l, err := c.MoveCash("cashbox", 1, 1_000_000, opened, "cash", "", "موجودی اول", "opening", 1)
		s.ok(err)
		s.must(c.Post(core.Entry{Date: opened, Desc: "موجودی اول", SourceType: "opening", SourceID: 1, Lines: []core.Line{l, core.Cr("capital", 1_000_000)}}))
		f.ali = s.must(c.AddParty("customer", "علی"))

		s.sale(0, sale{date: azar1404, method: "cash", items: []item{{p2, 1, 9000, 0}}})
		s.sale(0, sale{date: aban5, method: "cash", items: []item{{p1, 1, 2000, 0}}})
		first := s.sale(0, sale{date: azar10, method: "cash", seller: 1, items: []item{{p1, 10, 2000, 400}}, invoiceDiscount: 600, extra: 500, customer: f.ali})
		second := s.sale(0, sale{date: azar10, customer: f.ali, items: []item{{p2, 2, 9000, 0}}})
		s.edit(second, sale{date: azar30, customer: f.ali, items: []item{{p2, 3, 9000, 0}}})
		s.void(s.sale(0, sale{date: azar1, customer: f.ali, items: []item{{p2, 5, 9000, 0}}}))
		s.giveBack(first, 2, azar30)
		s.expense(azar1, "exp_rent", 4000)
		s.ok(c.ReverseDoc("expense", s.expense(azar1, "exp_bank_fee", 300), "اشتباه", core.ReverseOpts{}))
		_, cost, err := c.StockOut(core.StockMove{Date: azar10, Kind: "waste", ProductID: p1, WarehouseID: 1, Qty: 1000, SourceType: "stock_document", SourceID: 99})
		s.ok(err)
		s.must(c.Post(core.Entry{Date: azar10, Desc: "ضایعات", SourceType: "stock_document", SourceID: 99, BranchID: 1, Lines: []core.Line{core.Dr("waste", cost), core.Cr("inventory", cost)}}))
		in, err := c.MoveCash("cashbox", 1, 700, azar10, "cash", "", "درآمد", "income", 1)
		s.ok(err)
		s.must(c.Post(core.Entry{Date: azar10, Desc: "درآمد", SourceType: "income", SourceID: 1, BranchID: 1, Lines: []core.Line{in, core.Cr("other_income", 700)}}))
		s.sale(0, sale{date: dey1, customer: f.ali, items: []item{{p1, 1, 2000, 0}}})
		return c.CheckBooks()
	})
	f.web = coretest.Login(t, a, "admin", "secret1")
	return f
}

type table struct {
	Title   string
	Rows    []map[string]any
	Sums    map[string]int64
	Columns []struct{ Key string }
	Summary []struct {
		Label string
		Value int64
	}
}

func (f fixture) report(path string) table {
	var out table
	f.web.Do("GET", "/api/reports/"+path, nil, 200, &out)
	return out
}

type monthJSON struct {
	Label    string
	From, To string
	Running  bool
	Offer    *yearMonth
	Steps    []struct {
		Key, Label       string
		Amount, Previous int64
		Total            bool
		LastYear         int64 `json:"last_year"`
		AccountID        int64 `json:"account_id"`
	}
	Figures  map[string]*int64
	Previous struct{ From, To string }
	Daily    struct {
		Labels        []string
		Sales, Profit []int64
	}
	Products, Customers []map[string]any
	Cash                struct {
		In, Out, Change int64
		Factors         map[string]int64
	}
	Balances, Counts map[string]int64
}

func num(v any) int64 { f, _ := v.(float64); return int64(f) }

const azar = "?from=" + azar1 + "&to=" + azar30

func TestMonthReport(t *testing.T) {
	f := newShop(t)
	var m monthJSON
	f.web.Do("GET", "/api/reports/month?year=1405&month=9", nil, 200, &m)

	// A 20000−1000+500, B after the edit 27000, return 2×(19000/10)=3800, cost 10×1000+3×5000−2×1000=23000
	want := map[string]int64{"gross": 47000, "discount": -1000, "returns": -3800, "extra": 500, "net": 42700, "cogs": -23000, "gross_profit": 19700, "expense": -4000, "loss": -1000, "income": 700, "profit": 15400}
	got, plain := map[string]int64{}, int64(0)
	for _, s := range m.Steps {
		got[s.Key] += s.Amount
		if !s.Total {
			plain += s.Amount
		}
		if s.Key == "net" && (s.Previous != 2000 || s.LastYear != 9000) {
			t.Errorf("comparison %+v", s)
		}
		if strings.Contains(s.Label, "کارمزد بانکی") {
			t.Error("a cancelled expense must leave no line")
		}
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s = %d, want %d", k, got[k], n)
		}
	}
	if plain != want["profit"] {
		t.Errorf("lines add up to %d, want %d", plain, want["profit"])
	}
	if *m.Figures["profit"] != 15400 || *m.Figures["spent"] != 5000 || *m.Figures["margin"] != core.MulDiv(15400, 10000, 42700) {
		t.Errorf("figures %v", m.Figures)
	}

	// Σ = journal: the ledger itself, read without any of the module's code.
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		n, err := c.Tx.Int("SELECT SUM(l.credit-l.debit) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id WHERE a.type IN('revenue','expense') AND e.entry_date BETWEEN '2026-11-22' AND '2026-12-21'")
		if n != 15400 {
			t.Errorf("journal says %d", n)
		}
		return err
	})

	var sales, gross int64
	for i := range m.Daily.Sales {
		sales, gross = sales+m.Daily.Sales[i], gross+m.Daily.Profit[i]
	}
	if sales != 42700 || gross != 19700 || len(m.Daily.Labels) != 30 {
		t.Errorf("daily %d %d %d", sales, gross, len(m.Daily.Labels))
	}
	// products: net without carriage; best profit first
	if len(m.Products) != 2 || m.Products[0]["label"] != "فشارسنج" || num(m.Products[0]["profit"]) != 12000 || num(m.Products[1]["net"]) != 15200 || num(m.Products[1]["qty"]) != 8000 {
		t.Errorf("products %v", m.Products)
	}
	if len(m.Customers) != 1 || num(m.Customers[0]["net"]) != 42700 {
		t.Errorf("customers %v", m.Customers)
	}
	// cash: 19500 from A, 700 income, 4000 rent. The cancelled fee and the opening cash are not movements.
	if m.Cash.In != 20200 || m.Cash.Out != 4000 {
		t.Errorf("cash %+v", m.Cash)
	}
	sum := *m.Figures["profit"]
	for _, n := range m.Cash.Factors {
		sum += n
	}
	if sum != m.Cash.Change {
		t.Errorf("profit and factors give %d, cash changed by %d", sum, m.Cash.Change)
	}
	// end of آذر: علی owes 27000 − 3800; stock 600000 − 5000 − 1000 − 23000 − 1000
	if m.Balances["customers_owe"] != 23200 || m.Balances["stock"] != 570000 || m.Balances["cash"] != 1_000_000+9000+2000+20200-4000 {
		t.Errorf("balances %v", m.Balances)
	}
	if m.Counts["sales"] != 2 || m.Counts["returns"] != 1 {
		t.Errorf("counts %v", m.Counts)
	}
	coretest.Must(t, f.app, func(c *core.Ctx) error { return c.CheckBooks() })
}

func TestMonthChoice(t *testing.T) {
	f := newShop(t)
	var m monthJSON
	f.web.Do("GET", "/api/reports/month", nil, 200, &m)
	if m.Label != "دی 1405" || !m.Running || m.To != dey5 || m.Offer == nil || m.Offer.Month != 9 || m.Previous.From != azar1 || m.Previous.To != "2026-11-26" {
		t.Errorf("current month %+v", m)
	}
	for _, q := range []string{"year=1405&month=13", "year=1405&month=11", "year=0&month=1"} {
		f.web.Do("GET", "/api/reports/month?"+q, nil, 400, nil)
	}
	f.app.Now = func() time.Time { return time.Date(2027, 1, 5, 10, 0, 0, 0, time.Local) } // 15 دی
	f.web = coretest.Login(t, f.app, "admin", "secret1")
	m = monthJSON{}
	f.web.Do("GET", "/api/reports/month", nil, 200, &m)
	if m.Offer != nil {
		t.Error("no offer in the middle of a month")
	}
}

// Every figure must open a list whose sum is that figure.
func TestDrillDown(t *testing.T) {
	f := newShop(t)
	var m monthJSON
	f.web.Do("GET", "/api/reports/month?year=1405&month=9", nil, 200, &m)
	for _, s := range m.Steps {
		q := "entries" + azar + "&section=" + s.Key
		if s.AccountID != 0 {
			q = fmt.Sprintf("entries%s&account_id=%d", azar, s.AccountID)
		}
		if got := f.report(q).Sums["amount"]; got != max(s.Amount, -s.Amount) {
			t.Errorf("%s: list adds up to %d, figure is %d", s.Label, got, s.Amount)
		}
	}
	if docs := f.report("entries" + azar + "&section=net"); len(docs.Rows) != 3 { // A, B (once, on its new date) and the return
		t.Errorf("documents %v", docs.Rows)
	}
	in, out := f.report("cash-docs"+azar+"&direction=in"), f.report("cash-docs"+azar+"&direction=out")
	if in.Sums["money_in"] != 20200 || out.Sums["money_out"] != 4000 {
		t.Errorf("cash docs %v %v", in.Sums, out.Sums)
	}
	f.web.Do("GET", "/api/reports/entries?section=x", nil, 404, nil)
	f.web.Do("GET", "/api/reports/nothing", nil, 404, nil)
}

func TestReportsAgree(t *testing.T) {
	f := newShop(t)
	for _, k := range []string{"sales-day", "sales-week", "sales-month", "sales-year", "sales-customer", "sales-seller", "sales-branch"} {
		if r := f.report(k + azar); r.Sums["net"] != 42700 || r.Sums["profit"] != 19700 || r.Sums["count"] != 2 {
			t.Errorf("%s: %v", k, r.Sums)
		}
	}
	for _, k := range []string{"sales-product", "sales-category", "profit-product", "profit-category", "best-products"} {
		if r := f.report(k + azar); r.Sums["net"] != 42200 || r.Sums["profit"] != 19200 { // without carriage
			t.Errorf("%s: %v", k, r.Sums)
		}
	}
	for _, by := range []string{"day", "week", "month", "season", "year"} {
		if r := f.report("profit" + azar + "&by=" + by); r.Sums["profit"] != 15400 || r.Sums["spent"] != 5000 {
			t.Errorf("profit by %s: %v", by, r.Sums)
		}
	}
	if r := f.report("sales-method" + azar); r.Sums["amount"] != 46500 || num(r.Rows[0]["amount"]) != 27000 || r.Rows[0]["label"] != "نسیه (هنوز تسویه نشده)" {
		t.Errorf("methods %v", r.Rows)
	}
	if r := f.report("expenses" + azar); r.Sums["amount"] != 5000 || len(r.Rows) != 2 {
		t.Errorf("expenses %v", r.Rows)
	}
	if r := f.report("incomes" + azar); r.Sums["amount"] != 700 {
		t.Errorf("incomes %v", r.Rows)
	}
	if r := f.report("cash-flow" + azar); r.Sums["money_in"] != 20200 || r.Sums["money_out"] != 4000 || len(r.Summary) != 3 || r.Summary[0].Value+r.Summary[1].Value != r.Summary[2].Value {
		t.Errorf("cash flow %v %v", r.Rows, r.Summary)
	}
	if r := f.report("funds" + azar); r.Sums["opening"] != 1_011_000 || r.Sums["money_in"] != 20200 || r.Sums["money_out"] != 4000 || r.Sums["closing"] != 1_027_200 {
		t.Errorf("funds %v", r.Sums)
	}
	if r := f.report("stock-value?to=" + azar30); r.Sums["value"] != 570000 {
		t.Errorf("stock value %v", r.Sums)
	}
	if r := f.report("debtors?to=" + azar30); r.Sums["debt"] != 23200 || len(r.Rows) != 1 {
		t.Errorf("debtors %v", r.Rows)
	}
	if r := f.report("creditors"); len(r.Rows) != 0 {
		t.Errorf("creditors %v", r.Rows)
	}
	// a parent category covers its children; a row of the category report counts itself only
	if r := f.report("sales-product" + azar + "&category_id=1"); len(r.Rows) != 2 {
		t.Errorf("category with children %v", r.Rows)
	}
	for _, row := range f.report("sales-category" + azar).Rows {
		if r := f.report(strings.TrimPrefix(row["link"].(string), "#/reports/")); r.Sums["net"] != num(row["net"]) {
			t.Errorf("category %v opens %d", row, r.Sums["net"])
		}
	}
	if r := f.report("sales-returns" + azar); r.Sums["total"] != 3800 {
		t.Errorf("returns %v", r.Rows)
	}
}

func TestTrend(t *testing.T) {
	for _, k := range []struct {
		net  []int64
		want int64
		n    int
	}{{nil, 0, 0}, {[]int64{600}, 600, 1}, {[]int64{100, 600}, 400, 2}, {[]int64{9, 300, 600, 900}, 700, 3}, {[]int64{-50}, 0, 1}} {
		if got, n := forecast(k.net); got != k.want || n != k.n {
			t.Errorf("forecast(%v) = %d, %d", k.net, got, n)
		}
	}
	r := newShop(t).report("sales-trend")
	last, running := r.Rows[len(r.Rows)-1], r.Rows[len(r.Rows)-2]
	// مهر 0, آبان 2000, آذر 42700
	if last["label"] != "بهمن 1405" || num(last["forecast"]) != core.MulDiv(42700*3+2000*2, 1, 6) || running["state"] != "تا امروز" || r.Rows[0]["label"] != "دی 1404" {
		t.Errorf("trend %v", r.Rows)
	}
}

func profitOf(c *core.Ctx) int64 {
	f, _ := scope{Ctx: c, from: azar1, to: azar30}.figures()
	return f.profit()
}

// Closing a year, and opening it again, must not change what the reports say.
func TestClosingEntriesAreIgnored(t *testing.T) {
	f := newShop(t)
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		id, err := c.Post(core.Entry{Date: azar30, Desc: "بستن حساب‌ها", Kind: "closing", SourceType: "journal", Lines: []core.Line{core.Dr("sales", 47000), core.Cr("retained", 47000)}})
		if err != nil {
			return err
		}
		if got := profitOf(c); got != 15400 {
			t.Errorf("after closing: %d", got)
		}
		_, err = c.ReverseEntry(id, "", "")
		return err
	})
	if r := f.report("profit" + azar); r.Sums["profit"] != 15400 {
		t.Errorf("after reopening: %v", r.Sums)
	}
	coretest.Must(t, f.app, func(c *core.Ctx) error { // an ordinary reversal does count
		id, err := c.Post(core.Entry{Date: azar30, Desc: "سند دستی", Kind: "manual", Lines: []core.Line{core.Dr("exp_misc", 50), core.Cr("salary_payable", 50)}})
		if err != nil {
			return err
		}
		if got := profitOf(c); got != 15350 {
			t.Errorf("manual entry: %d", got)
		}
		_, err = c.ReverseEntry(id, "", "")
		return err
	})
	if r := f.report("entries" + azar + "&section=expense"); r.Sums["amount"] != 4000 || len(r.Rows) != 1 {
		t.Errorf("reversed manual entry left a trace: %v", r.Rows)
	}
}

func TestPurchasesTaxAndLists(t *testing.T) {
	f := newShop(t)
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		s := shop{t, c}
		sup := s.must(c.AddParty("supplier", "پخش"))
		p := f.products[0]
		id := s.must(c.Tx.Insert("purchases", core.M{"number": "1", "doc_date": azar10, "supplier_id": sup, "branch_id": 1, "warehouse_id": 1, "gross": 10_000, "tax": 1000, "total": 11_000, "due_date": "2026-12-28", "created_at": c.Stamp(), "updated_at": c.Stamp()}))
		s.must(c.StockIn(core.StockMove{Date: azar10, Kind: "purchase", ProductID: p, WarehouseID: 1, Qty: 10_000, Value: 10_000, SourceType: "purchase", SourceID: id, Expiry: "2027-01-10", Lot: "A1"}))
		s.must(c.Post(core.Entry{Date: azar10, Desc: "خرید", SourceType: "purchase", SourceID: id, BranchID: 1, Lines: []core.Line{core.Dr("inventory", 10_000), core.Dr("vat_in", 1000), core.Cr("ap", 11_000, core.Party{Type: "supplier", ID: sup})}}))
		s.sale(0, sale{date: azar30, customer: f.ali, items: []item{{p, 1, 2000, 0}}, tax: 200})
		s.must(c.Post(core.Entry{Date: azar30, Desc: "پرداخت مالیات", Kind: "manual", SourceType: "journal", Lines: []core.Line{core.Dr("vat_out", 200), core.Cr("vat_in", 200)}}))
		sold := s.sale(0, sale{date: azar30, customer: f.ali, items: []item{{p, 1, 1200, 0}}})
		s.must(c.Tx.Insert("installments", core.M{"sale_id": sold, "customer_id": f.ali, "seq": 1, "due_date": "2026-12-20", "amount": 700, "paid": 200}))
		s.must(c.Tx.Insert("installments", core.M{"sale_id": sold, "customer_id": f.ali, "seq": 2, "due_date": "2027-01-20", "amount": 500}))
		s.must(c.AddProduct("3", "هرگز فروش نرفته", 1, 1, nil))
		return c.CheckBooks()
	})
	if r := f.report("tax" + azar); r.Sums["collected"] != 200 || r.Sums["paid"] != 1000 || r.Sums["net"] != -800 {
		t.Errorf("tax %v", r.Sums)
	}
	if r := f.report("purchases" + azar + "&by=day"); r.Sums["total"] != 11_000 || len(r.Rows) != 30 {
		t.Errorf("purchases %v", r.Sums)
	}
	var d dash
	f.web.Do("GET", "/api/dashboard"+azar, nil, 200, &d)
	if i := slices.IndexFunc(d.Tiles, func(t dashTile) bool { return t.Key == "purchases" }); i < 0 || d.Tiles[i].Value != 11_000 || d.Tiles[i].Sub != 1 {
		t.Errorf("purchase tile %+v", d.Tiles)
	}
	if r := f.report("purchases-supplier" + azar); r.Sums["net"] != 11_000 {
		t.Errorf("suppliers %v", r.Rows)
	}
	if r := f.report("creditors"); r.Sums["credit"] != 11_000 {
		t.Errorf("creditors %v", r.Rows)
	}
	if r := f.report("installments?installment_status=overdue"); r.Sums["remaining"] != 500 || len(r.Rows) != 1 {
		t.Errorf("overdue %v", r.Rows)
	}
	if r := f.report("installments"); len(r.Rows) != 2 { // without dates the list reaches future due dates
		t.Errorf("installments %v", r.Rows)
	}
	if r := f.report("unsold-products"); len(r.Rows) != 1 {
		t.Errorf("unsold %v", r.Rows)
	}
	if r := f.report("expiring"); len(r.Rows) != 1 || num(r.Rows[0]["days"]) != 15 {
		t.Errorf("expiring %v", r.Rows)
	}
	if got := notes(f.web); got["supplier_due"].Link != "#/purchases/1" || got["installment_overdue"].ID == 0 || got["installment_due"].ID != 0 || got["expiring"].ID == 0 {
		t.Errorf("notes %v", got)
	}
	if r := f.report("slow-products"); len(r.Rows) != 0 {
		t.Errorf("slow %v", r.Rows)
	}
	f.app.Now = func() time.Time { return time.Date(2027, 6, 1, 10, 0, 0, 0, time.Local) }
	f.web = coretest.Login(t, f.app, "admin", "secret1")
	if r := f.report("slow-products"); len(r.Rows) != 2 {
		t.Errorf("slow later %v", r.Rows)
	}
	coretest.Must(t, f.app, func(c *core.Ctx) error { return c.CheckBooks() })
}

func TestPermissionsAndBranches(t *testing.T) {
	f := newShop(t)
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		s := shop{t, c}
		two := s.must(c.Tx.Insert("branches", core.M{"name": "دوم"}))
		s.must(c.Tx.Insert("warehouses", core.M{"name": "انبار دوم", "branch_id": two}))
		s.ok(c.OpeningStock(f.products[0], two, 10_000, 10_000, opened))
		s.sale(0, sale{date: azar10, branch: two, customer: f.ali, items: []item{{f.products[0], 1, 7000, 0}}})
		role := s.must(c.Tx.Insert("roles", core.M{"key": "viewer", "name": "بیننده"}))
		for _, p := range []string{"dashboard.view", "reports.view", "sales.view", "expenses.view"} {
			s.must(c.Tx.Insert("role_permissions", core.M{"role_id": role, "permission": p}))
		}
		s.must(c.AddUser("viewer", "viewer", nil))
		s.must(c.AddUser("branch2", "manager", &two))
		s.must(c.AddUser("seller", "seller", nil))
		return c.CheckBooks()
	})
	viewer, seller, second := f, f, f
	viewer.web, seller.web, second.web = coretest.Login(t, f.app, "viewer", "secret1"), coretest.Login(t, f.app, "seller", "secret1"), coretest.Login(t, f.app, "branch2", "secret1")

	for _, p := range []string{"month", "profit-product", "entries?section=profit", "entries?section=cogs", "stock-value", "cash-docs"} {
		viewer.web.Do("GET", "/api/reports/"+p, nil, 403, nil)
	}
	for _, k := range []string{"sales-day", "sales-product", "sales-customer", "sales-trend"} {
		body := viewer.web.Do("GET", "/api/reports/"+k+azar, nil, 200, nil)
		for _, word := range []string{`"profit"`, `"cost"`, `"margin"`} {
			if strings.Contains(body, word) {
				t.Errorf("%s leaks %s", k, word)
			}
		}
	}
	if body := viewer.web.Do("GET", "/api/dashboard", nil, 200, nil); strings.Contains(body, "profit") || strings.Contains(body, `"cash"`) || strings.Contains(body, "customers_owe") || !strings.Contains(body, `"expenses"`) {
		t.Errorf("viewer dashboard: %s", body)
	}
	if body := viewer.web.Do("GET", "/api/dashboard/series?by=month", nil, 200, nil); strings.Contains(body, "cost") || !strings.Contains(body, "sales") {
		t.Errorf("viewer series: %s", body)
	}
	var list struct{ Reports []report }
	viewer.web.Do("GET", "/api/reports", nil, 200, &list)
	for _, r := range list.Reports {
		if r.Group == gProfit || r.Key == "debtors" || r.Key == "entries" {
			t.Errorf("viewer sees %s", r.Key)
		}
	}
	seller.web.Do("GET", "/api/dashboard", nil, 403, nil)
	seller.web.Do("GET", "/api/reports", nil, 403, nil)

	if r := second.report("sales-day" + azar); r.Sums["net"] != 7000 {
		t.Errorf("branch user sees %v", r.Sums)
	}
	second.web.Do("GET", "/api/reports/sales-day?branch_id=1", nil, 403, nil)
	var m monthJSON
	second.web.Do("GET", "/api/reports/month?year=1405&month=9", nil, 200, &m)
	if *m.Figures["sales"] != 7000 || m.Balances["customers_owe"] != 7000 {
		t.Errorf("branch month %v %v", m.Figures, m.Balances)
	}
	if r := f.report("sales-day" + azar + "&branch_id=2"); r.Sums["net"] != 7000 {
		t.Errorf("admin filtering a branch: %v", r.Sums)
	}
	if r := f.report("sales-branch" + azar); r.Sums["net"] != 49700 || len(r.Rows) != 2 {
		t.Errorf("branches %v", r.Rows)
	}
}

// Every report must run on an empty shop and on a full one, with every filter it offers.
func TestAllReportsRun(t *testing.T) {
	values := map[string]string{"category_id": "1", "customer_id": "1", "supplier_id": "1", "seller_id": "1", "warehouse_id": "1", "method": "cash", "by": "week", "direction": "in", "check_status": "open", "installment_status": "open"}
	optional := map[string]bool{"forecast": true, "change": true, "net": true, "profit": true} // the forecast row of the trend
	run := func(f fixture) {
		var list struct{ Reports []report }
		f.web.Do("GET", "/api/reports", nil, 200, &list)
		if len(list.Reports) < 35 {
			t.Errorf("only %d reports", len(list.Reports))
		}
		for _, r := range list.Reports {
			f.report(r.Key)
			q := url.Values{"from": {azar1}, "to": {azar30}, "branch_id": {"1"}}
			for _, k := range r.Filters {
				if values[k] == "" {
					t.Errorf("%s: unknown filter %s", r.Key, k)
				}
				q.Set(k, values[k])
			}
			f.report(r.Key + "?" + q.Encode())
			res := f.report(r.Key)
			if res.Title == "" || len(res.Columns) < 2 {
				t.Errorf("%s: %+v", r.Key, res)
			}
			for _, c := range res.Columns {
				for _, row := range res.Rows {
					if _, ok := row[c.Key]; !ok && !(r.Key == "sales-trend" && optional[c.Key]) {
						t.Errorf("%s: no value for column %s", r.Key, c.Key)
					}
				}
			}
		}
	}
	empty := fixture{app: coretest.New(t)}
	Register(empty.app)
	empty.web = coretest.Login(t, empty.app, "admin", "secret1")
	run(empty)
	run(newShop(t))
	empty.web.Do("GET", "/api/reports/month", nil, 200, nil)
	empty.web.Do("GET", "/api/reports/sales-day?from=2026-12-02&to=2026-12-01", nil, 400, nil)
	empty.web.Do("GET", "/api/reports/sales-day?from=x", nil, 400, nil)
}

type dash struct {
	Tiles     []dashTile
	Attention []struct{ Key string }
	Best      []map[string]any
	Steps     *struct {
		Steps []struct {
			Key  string
			Done bool
		}
		Empty bool
	}
	Offer *yearMonth
}

func (d dash) tile(group, key string) int64 {
	for _, t := range d.Tiles {
		if t.Group == group && t.Key == key {
			return t.Value
		}
	}
	return -1
}

func TestDashboard(t *testing.T) {
	f := newShop(t)
	var d dash
	f.web.Do("GET", "/api/dashboard"+azar, nil, 200, &d)
	for _, k := range []struct {
		group, key string
		want       int64
	}{{"period", "sales", 42700}, {"period", "profit", 15400}, {"period", "expenses", 5000}, {"period", "income", 700}, {"today", "sales", 0}, {"now", "cash", 1_027_200}, {"now", "bank", 0}, {"now", "customers_owe", 25_200}, {"now", "suppliers_owed", 0}} {
		if got := d.tile(k.group, k.key); got != k.want {
			t.Errorf("%s %s = %d, want %d", k.group, k.key, got, k.want)
		}
	}
	if len(d.Best) != 2 || d.Best[0]["name"] != "نوار تست" || d.Steps != nil || d.Offer == nil {
		t.Errorf("%+v", d)
	}
	if len(d.Attention) != 1 || d.Attention[0].Key != "low_stock" {
		t.Errorf("attention %v", d.Attention)
	}
	for by, n := range map[string]int{"day": 30, "week": 12, "month": 12, "year": 5} {
		var s struct {
			Labels              []string
			Sales, Income, Cost []int64
		}
		f.web.Do("GET", "/api/dashboard/series?by="+by, nil, 200, &s)
		if len(s.Labels) != n || len(s.Sales) != n {
			t.Errorf("%s: %d labels", by, len(s.Labels))
		}
		if by == "month" && (s.Sales[10] != 42700 || s.Income[10]-s.Cost[10] != 15400) {
			t.Errorf("month series %+v", s)
		}
	}
	f.web.Do("GET", "/api/dashboard/series?by=x", nil, 400, nil)

	a := coretest.New(t)
	Register(a)
	d = dash{}
	coretest.Login(t, a, "admin", "secret1").Do("GET", "/api/dashboard", nil, 200, &d)
	if d.Steps == nil || !d.Steps.Empty || len(d.Steps.Steps) != 4 || d.Steps.Steps[0].Done || d.Offer != nil {
		t.Errorf("new shop %+v", d.Steps)
	}
}

type note struct {
	ID                      int64
	Kind, Title, Body, Link string
}

func notes(web *coretest.Client) map[string]note {
	var list []note
	web.Do("GET", "/api/notifications", nil, 200, &list)
	out := map[string]note{}
	for _, n := range list {
		out[n.Kind] = n
	}
	return out
}

func TestNotifications(t *testing.T) {
	f := newShop(t)
	now := f.app.Now()
	f.app.Now = func() time.Time { return now }
	later := func() { now = now.Add(refreshEvery) }
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		s := shop{t, c}
		s.sale(0, sale{date: dey1, customer: f.ali, method: "check", items: []item{{f.products[0], 1, 2000, 0}}}) // due 2026-12-30
		s.must(c.AddUser("seller", "seller", nil))
		return c.CheckBooks()
	})
	got := notes(f.web)
	if n := got["month"]; n.Title != "گزارش آذر 1405 آماده است" || n.Link != "#/month-report?year=1405&month=9" {
		t.Errorf("month %+v", n)
	}
	if n := got["check_due"]; !strings.Contains(n.Body, "200 تومان") || n.Link != "#/checks/1" {
		t.Errorf("cheque %+v", n)
	}
	if got["low_stock"].ID == 0 || len(got) != 3 {
		t.Errorf("notes %v", got)
	}

	seller := coretest.Login(t, f.app, "seller", "secret1")
	if n := notes(seller); len(n) != 1 || n["low_stock"].ID == 0 {
		t.Errorf("seller sees %v", n)
	}
	seller.Do("POST", fmt.Sprintf("/api/notifications/%d/dismiss", got["check_due"].ID), nil, 404, nil)

	f.web.Do("POST", fmt.Sprintf("/api/notifications/%d/dismiss", got["month"].ID), nil, 200, nil)
	later()
	if again := notes(f.web); again["month"].ID != 0 || again["check_due"].ID != got["check_due"].ID {
		t.Errorf("after dismissing %v", again)
	}
	var d dash
	f.web.Do("GET", "/api/dashboard", nil, 200, &d)
	if d.Offer != nil {
		t.Error("a dismissed offer must not come back")
	}
	// the cheque becomes overdue, then is settled; a week without a backup is reported
	now = now.AddDate(0, 0, 9)
	f.web = coretest.Login(t, f.app, "admin", "secret1")
	if got = notes(f.web); got["check_due"].ID != 0 || got["check_overdue"].ID == 0 || got["backup"].ID == 0 {
		t.Errorf("nine days later %v", got)
	}
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		if _, err := c.Tx.Insert("backup_log", core.M{"at": c.Stamp(), "kind": "manual", "path": "x", "ok": 1}); err != nil {
			return err
		}
		id, err := c.Tx.Int("SELECT id FROM receipts WHERE method='check'")
		if err != nil {
			return err
		}
		return c.VoidMoney("receipt", id, "آزمون")
	})
	if got = notes(f.web); got["check_overdue"].ID == 0 {
		t.Error("the table is refreshed at most once in a few minutes")
	}
	later()
	if got = notes(f.web); got["check_overdue"].ID != 0 || got["backup"].ID != 0 {
		t.Errorf("settled matters stay %v", got)
	}

	// a new version is told to those who may install it
	version := func(v string) {
		coretest.Must(t, f.app, func(c *core.Ctx) error { return c.SetSetting("update_available", v) })
		later()
	}
	version("9.8.7")
	if n := notes(f.web)["update"]; !strings.Contains(n.Body, "9.8.7") || n.Link != "#/backup?tab=update" {
		t.Errorf("update %+v", n)
	}
	if n := notes(coretest.Login(t, f.app, "seller", "secret1"))["update"]; n.ID != 0 {
		t.Errorf("seller sees the update %+v", n)
	}
	version("")
	if n := notes(f.web)["update"]; n.ID != 0 {
		t.Errorf("no update left, still %+v", n)
	}

	// many of a kind become one line
	coretest.Must(t, f.app, func(c *core.Ctx) error {
		for i := range 20 {
			if _, err := c.AddProduct(fmt.Sprint(100+i), fmt.Sprint("کالا ", i), 1, 1, core.M{"min_stock": 1000}); err != nil {
				return err
			}
		}
		return c.CheckBooks()
	})
	later()
	if n := notes(f.web)["out_of_stock"]; n.Title != "20 کالای تمام‌شده" || n.Link != "#/reports/low-stock" {
		t.Errorf("many %+v", n)
	}
}

func TestSpans(t *testing.T) {
	if s := spanOf(dey5, "week"); s.from != dey5 || s.to != "2027-01-01" { // a Saturday
		t.Errorf("week %+v", s)
	}
	if s := spanOf("2027-01-01", "week"); s.from != dey5 {
		t.Errorf("friday belongs to %+v", s)
	}
	if s := spanOf(dey5, "season"); s.label != "زمستان 1405" || s.from != dey1 || s.to != "2027-03-20" {
		t.Errorf("season %+v", s)
	}
	for _, by := range []string{"day", "week", "month", "season", "year"} {
		next := "2025-03-05"
		for _, s := range spans("2025-03-05", dey5, by) {
			if s.from != next || s.to < s.from {
				t.Fatalf("%s: gap before %+v", by, s)
			}
			next = core.AddDays(s.to, 1)
		}
		if next != core.AddDays(dey5, 1) {
			t.Errorf("%s ends before %s", by, next)
		}
	}
}
