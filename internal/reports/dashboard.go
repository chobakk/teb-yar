package reports

import (
	"fmt"
	"slices"

	"tebyar/internal/core"
)

type dashTile struct {
	Key    string `json:"key"`
	Group  string `json:"group"` // period: follows the chosen dates; today; now: the state at this moment
	Label  string `json:"label"`
	Value  int64  `json:"value"`
	Type   string `json:"type"`
	Tone   string `json:"tone,omitempty"`
	Sub    int64  `json:"sub,omitempty"`
	SubKey string `json:"sub_label,omitempty"`
	Link   string `json:"link,omitempty"`
}

func dashboard(c *core.Ctx) (any, error) {
	var err error
	from := spanOf(c.Today(), "month").from
	if c.Q("all") != "" {
		if from, err = firstDate(c); err != nil {
			return nil, err
		}
	}
	s, err := newScope(c, from, c.Today())
	if err != nil {
		return nil, err
	}
	if s.from <= c.Today() {
		s.to = min(s.to, c.Today())
	}
	out := core.M{"from": s.from, "to": s.to}
	tiles := []dashTile{}
	for _, build := range []func(scope) ([]dashTile, error){figureTiles, moneyTiles} {
		t, err := build(s)
		if err != nil {
			return nil, err
		}
		tiles = append(tiles, t...)
	}
	out["tiles"] = tiles
	parts := []struct {
		key, perm string
		fn        func(scope) (any, error)
	}{{"attention", "", attention}, {"best", "sales.view", bestSellers}, {"activities", "audit.view", activities}, {"steps", "", firstSteps}, {"offer", profitPerm, monthOffer}}
	for _, p := range parts {
		if p.perm != "" && !c.Can(p.perm) {
			continue
		}
		if out[p.key], err = p.fn(s); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// pick returns the report when the user may open it, else the page of the module.
func pick(c *core.Ctx, report, page string) string {
	if c.Can("reports.view") {
		return "#/reports/" + report
	}
	return page
}

func figureTiles(s scope) ([]dashTile, error) {
	c := s.Ctx
	var out []dashTile
	for _, g := range []struct {
		key string
		s   scope
	}{{"period", s}, {"today", s.in(s.Today(), s.Today())}} {
		f, err := g.s.figures()
		if err != nil {
			return nil, err
		}
		n, err := counts(g.s)
		if err != nil {
			return nil, err
		}
		dates := "?from=" + g.s.from + "&to=" + g.s.to
		invoices := core.I(n.(core.M), "sales")
		if c.Can("sales.view") {
			out = append(out, dashTile{Key: "sales", Group: g.key, Label: "فروش", Value: f.net(), Type: "money", Sub: invoices, SubKey: "فاکتور", Link: pick(c, "sales-day"+dates, "#/sales"+dates)})
		}
		if c.Can(profitPerm) {
			t := dashTile{Key: "profit", Group: g.key, Label: "سود خالص", Value: f.profit(), Type: "money", Sub: f.gross(), SubKey: "سود ناخالص", Link: pick(c, "profit"+dates+"&by=day", "")}
			if f.profit() < 0 {
				t.Tone = "bad"
			}
			out = append(out, t)
		}
		if g.key == "period" && c.Can("purchases.view") {
			w, args := g.s.branchSQL("branch_id")
			args = append([]any{g.s.from, g.s.to}, args...)
			p, err := s.Tx.Row(`SELECT (SELECT COUNT(*) FROM purchases WHERE status='posted' AND doc_date BETWEEN ? AND ?`+w+`) AS n,
				(SELECT COALESCE(SUM(total),0) FROM purchases WHERE status='posted' AND doc_date BETWEEN ? AND ?`+w+`)-(SELECT COALESCE(SUM(total),0) FROM purchase_returns WHERE status='posted' AND doc_date BETWEEN ? AND ?`+w+`) AS total`, slices.Concat(args, args, args)...)
			if err != nil {
				return nil, err
			}
			out = append(out, dashTile{Key: "purchases", Group: g.key, Label: "خرید", Value: core.I(p, "total"), Type: "money", Sub: core.I(p, "n"), SubKey: "فاکتور", Link: pick(c, "purchases"+dates+"&by=day", "#/purchases")})
		}
		if g.key == "period" && c.Can("expenses.view") {
			income := dashTile{Key: "income", Group: g.key, Label: "سایر درآمدها", Value: f[secIncome], Type: "money", Link: pick(c, "incomes"+dates, "#/expenses")}
			if c.Can("sales.view") {
				income.Sub, income.SubKey = f.net()+f[secIncome], "مجموع با فروش"
			}
			out = append(out, dashTile{Key: "expenses", Group: g.key, Label: "هزینه‌ها", Value: f.spent(), Type: "money", Link: pick(c, "expenses"+dates, "#/expenses")},
				income)
		}
	}
	return out, nil
}

func moneyTiles(s scope) ([]dashTile, error) {
	var out []dashTile
	c, now := s.Ctx, s.in(s.from, s.Today())
	if c.Can("treasury.view") {
		w, args := s.branchSQL("f.branch_id")
		cash, err := s.Tx.Int("SELECT SUM(t.amount) FROM cashbox_transactions t JOIN cashboxes f ON f.id=t.fund_id WHERE t.fund_type='cashbox'"+w, args...)
		if err != nil {
			return nil, err
		}
		bank, err := s.Tx.Int("SELECT SUM(amount) FROM cashbox_transactions WHERE fund_type='bank'")
		if err != nil {
			return nil, err
		}
		out = append(out, dashTile{Key: "cash", Label: "موجودی صندوق", Value: cash, Link: "#/funds"}, dashTile{Key: "bank", Label: "موجودی بانک", Value: bank, Link: "#/funds"})
	}
	p, err := now.partyTotals()
	if err != nil {
		return nil, err
	}
	if c.Can("customers.view") {
		out = append(out, dashTile{Key: "customers_owe", Label: "طلب از مشتریان", Value: p["customer_owes"], Link: pick(c, "debtors?party_type=customer", "#/customers")})
	}
	if c.Can("suppliers.view") {
		out = append(out, dashTile{Key: "suppliers_owed", Label: "بدهی به تأمین‌کنندگان", Value: p["supplier_owed"], Link: pick(c, "creditors?party_type=supplier", "#/suppliers")},
			dashTile{Key: "suppliers_owe", Label: "طلب از تأمین‌کنندگان", Value: p["supplier_owes"], Link: pick(c, "debtors?party_type=supplier", "#/suppliers")})
	}
	for i := range out {
		out[i].Group, out[i].Type = "now", "money"
	}
	return out, nil
}

// attention counts the things that need someone to act. Rows without a permission are absent.
func attention(s scope) (any, error) {
	out := []core.M{}
	for _, k := range alertKinds {
		if k.kind == "month" || k.kind == "backup" || k.kind == "update" || !s.Can(k.perm) {
			continue
		}
		list, err := k.find(s)
		if err != nil {
			return nil, err
		}
		if len(list) == 0 {
			continue
		}
		var sum int64
		for _, a := range list {
			sum += a.amount
		}
		link := k.page
		if s.Can("reports.view") {
			link = k.report
		}
		out = append(out, core.M{"key": k.kind, "label": k.many, "count": len(list), "amount": sum, "tone": k.tone, "link": link})
	}
	return out, nil
}

func bestSellers(s scope) (any, error) {
	rows, err := s.salesBy(byProduct, "SUM(f.qty-f.rqty)>0", "qty DESC,net DESC", 6)
	out := []core.M{}
	for _, r := range rows {
		out = append(out, core.M{"id": r["id"], "name": r["label"], "qty": r["qty"], "net": r["net"], "link": r["link"]})
	}
	return out, err
}

func activities(s scope) (any, error) {
	branch, args := s.BranchSQL("u.branch_id") // a user of one branch sees the work of that branch only
	return s.Tx.Rows("SELECT a.at,COALESCE(u.full_name,a.username) AS user,a.summary FROM audit_logs a LEFT JOIN users u ON u.id=a.user_id WHERE a.summary<>'' AND a.action NOT IN('login','logout','login_failed')"+branch+" ORDER BY a.id DESC LIMIT 8", args...)
}

// firstSteps guides a new shop until its first sale; nil afterwards.
func firstSteps(s scope) (any, error) {
	list, busy := []core.M{}, false
	for _, st := range []struct{ key, title, hint, perm, link, sql string }{
		{"products", "ثبت کالاها", "نام، قیمت خرید و قیمت فروش کالاها را وارد کنید یا از اکسل بیاورید.", "products.edit", "#/products", "SELECT EXISTS(SELECT 1 FROM products)"},
		{"stock", "موجودی اول انبار", "بنویسید الان از هر کالا چند عدد دارید.", "stock.docs", "#/stock-docs", "SELECT EXISTS(SELECT 1 FROM stock_movements)"},
		{"funds", "صندوق و بانک", "پول نقد و موجودی حساب‌های بانکی را ثبت کنید.", "treasury.funds", "#/funds", "SELECT EXISTS(SELECT 1 FROM cashbox_transactions)"},
		{"sale", "اولین فروش", "اولین فاکتور را در صندوق فروش بزنید.", "sales.create", "#/pos", "SELECT EXISTS(SELECT 1 FROM sales WHERE status<>'draft')"},
	} {
		n, err := s.Tx.Int(st.sql)
		if err != nil {
			return nil, err
		}
		if st.key == "sale" && n == 1 {
			return nil, nil
		}
		busy = busy || n == 1 && st.key != "products"
		if s.Can(st.perm) {
			list = append(list, core.M{"key": st.key, "title": st.title, "hint": st.hint, "done": n == 1, "link": st.link})
		}
	}
	if len(list) == 0 {
		return nil, nil
	}
	return core.M{"steps": list, "empty": !busy}, nil // empty: nothing to show in the tiles yet
}

// monthOffer is the finished month in the first days of a new one, until its notification is dismissed.
func monthOffer(s scope) (any, error) {
	y, m, day := core.Jalali(s.Today())
	last := newYearMonth(y, m).previous()
	if day > offerDays {
		return nil, nil
	}
	seen, err := s.Tx.Int("SELECT COUNT(*) FROM notifications WHERE ref_key=? AND dismissed_at<>''", monthKey(last))
	if err != nil || seen > 0 {
		return nil, err
	}
	if has, err := hasMonth(s.Ctx, last); err != nil || !has {
		return nil, err
	}
	return last, nil
}

// dashboardSeries feeds the two charts: ?by=day (30 days), week (12), month (12) or year (5).
func dashboardSeries(c *core.Ctx) (any, error) {
	by := c.Q("by")
	n := map[string]int{"day": 30, "week": 12, "month": 12, "year": 5}[by]
	if n == 0 {
		return nil, core.Errf("دورهٔ نمودار درست نیست.")
	}
	s, err := newScope(c, c.Today(), c.Today())
	if err != nil {
		return nil, err
	}
	start := spanOf(c.Today(), by)
	for range n - 1 {
		start = spanOf(core.AddDays(start.from, -1), by)
	}
	s = s.in(start.from, c.Today())
	list := spans(s.from, s.to, by)
	figs, err := s.figuresBy(list)
	if err != nil {
		return nil, err
	}
	labels, sales, income, cost := []string{}, []int64{}, []int64{}, []int64{}
	for i, f := range figs {
		labels = append(labels, list[i].short)
		sales = append(sales, f.net())
		income = append(income, f.net()+f[secIncome])
		cost = append(cost, f.cost()+f.spent())
	}
	out := core.M{"labels": labels, "title": fmt.Sprintf("%d %s اخیر", n, periodTitles[by])}
	if c.Can("sales.view") {
		out["sales"] = sales
	}
	if c.Can(profitPerm) {
		out["income"], out["cost"] = income, cost
	}
	return out, nil
}
