package reports

import (
	"fmt"

	"tebyar/internal/core"
)

// longList: more periods than this are shown without the empty ones.
const longList = 400

// byTime builds one row per span; row also says whether nothing happened in it.
func byTime(row func(i int, sp span) (core.M, bool), list []span) []core.M {
	rows := []core.M{}
	for i, sp := range list {
		r, empty := row(i, sp)
		if empty && len(list) > longList {
			continue
		}
		r["label"], r["short"], r["from"], r["to"] = sp.label, sp.short, sp.from, sp.to
		rows = append(rows, r)
	}
	return rows
}

var periodTitles = map[string]string{"day": "روز", "week": "هفته", "month": "ماه", "season": "فصل", "year": "سال"}

func entriesLink(section, from, to string) string {
	return "#/reports/entries?section=" + section + "&from=" + from + "&to=" + to
}

func salesByTime(by string) func(scope) (*result, error) {
	return func(s scope) (*result, error) {
		list := spans(s.from, s.to, by)
		figs, err := s.figuresBy(list)
		if err != nil {
			return nil, err
		}
		docs, err := s.docsPerDay("sales")
		if err != nil {
			return nil, err
		}
		n := make([]int64, len(list))
		for _, d := range docs {
			n[spanIndex(list, core.S(d, "doc_date"))] += core.I(d, "n")
		}
		rows := byTime(func(i int, sp span) (core.M, bool) {
			f := figs[i]
			return core.M{"count": n[i], "gross": f[secGross], "discount": -f[secDiscount], "returns": -f[secReturns], "extra": f[secExtra], "net": f.net(), "profit": f.gross(), "margin": margin(f.gross(), f.net()),
				"link": entriesLink("net", sp.from, sp.to)}, len(f) == 0 && n[i] == 0
		}, list)
		return &result{Rows: rows, Chart: bars(0, "net"), Columns: []column{text("label", periodTitles[by]), count("count", "تعداد فاکتور"), money("gross", "فروش"), money("discount", "تخفیف"), money("returns", "مرجوعی"), money("extra", "حمل و خدمات"),
			money("net", "فروش خالص"), money("profit", "سود ناخالص").only(profitPerm), percent("margin", "درصد سود").only(profitPerm)}}, nil
	}
}

// docsPerDay counts posted documents of a table per date.
func (s scope) docsPerDay(table string) ([]core.M, error) {
	w, args := s.branchSQL("branch_id")
	return s.Tx.Rows("SELECT doc_date,COUNT(*) AS n FROM "+table+" WHERE status='posted' AND doc_date BETWEEN ? AND ?"+w+" GROUP BY 1", append([]any{s.from, s.to}, args...)...)
}

// grouping says how invoice lines are grouped: SQL for the key, the label and a second text column, and the page behind a row.
type grouping struct {
	id, label, sub, join string
	title, subTitle      string
	link                 string
	items                bool // per product: charges on the whole invoice (carriage) do not belong here
}

var (
	byProduct = grouping{id: "p.id", label: "p.name", sub: "p.code", join: " JOIN products p ON p.id=f.product_id", title: "کالا", subTitle: "کد", link: "#/products/", items: true}
	// exact=1: the row counts the category itself, without the ones below it
	byCategory = grouping{id: "COALESCE(g.id,0)", label: "COALESCE(g.name,'بدون دسته')", sub: "''", join: " JOIN products p ON p.id=f.product_id LEFT JOIN product_categories g ON g.id=p.category_id", title: "دسته", link: "category", items: true}
	byCustomer = grouping{id: "COALESCE(g.id,0)", label: "COALESCE(g.name,'مشتری متفرقه')", sub: "COALESCE(g.phone,'')", join: " LEFT JOIN customers g ON g.id=f.customer_id", title: "مشتری", subTitle: "تلفن", link: "#/customers/"}
	bySeller   = grouping{id: "COALESCE(g.id,0)", label: "COALESCE(g.full_name,'نامشخص')", sub: "''", join: " LEFT JOIN users g ON g.id=f.seller_id", title: "فروشنده"}
	byBranch   = grouping{id: "COALESCE(g.id,0)", label: "COALESCE(g.name,'')", sub: "''", join: " LEFT JOIN branches g ON g.id=f.branch_id", title: "شعبه"}
)

// salesFacts is every sold line (+), returned line and carriage charge in the scope.
// Its total net equals «فروش خالص» of the income statement.
func (s scope) salesFacts() (string, []any) {
	bs, ba := s.branchSQL("s.branch_id")
	br, _ := s.branchSQL("COALESCE(r.branch_id,s.branch_id)")
	args := append([]any{s.from, s.to}, ba...)
	args = append(append(args, args...), args...)
	return `(SELECT i.product_id,s.customer_id,s.seller_id,s.branch_id,s.id AS sale_id,i.qty,i.gross,i.gross-i.net AS discount,0 AS rqty,0 AS returned,0 AS extra,i.net,i.net-i.cost AS profit,i.cost
			FROM sale_items i JOIN sales s ON s.id=i.sale_id WHERE s.status='posted' AND s.doc_date BETWEEN ? AND ?` + bs + `
		UNION ALL SELECT i.product_id,s.customer_id,s.seller_id,COALESCE(r.branch_id,s.branch_id),NULL,0,0,0,i.qty,i.net,0,-i.net,i.cost-i.net,-i.cost
			FROM sales_return_items i JOIN sales_returns r ON r.id=i.return_id JOIN sales s ON s.id=r.sale_id WHERE r.status='posted' AND r.doc_date BETWEEN ? AND ?` + br + `
		UNION ALL SELECT NULL,s.customer_id,s.seller_id,s.branch_id,NULL,0,0,0,0,0,s.extra,s.extra,s.extra,0
			FROM sales s WHERE s.status='posted' AND s.extra<>0 AND s.doc_date BETWEEN ? AND ?` + bs + ")", args
}

// categorySQL limits products (alias p) to the chosen category and everything below it.
func categorySQL(c *core.Ctx) (string, []any) {
	if c.R == nil || c.Q("category_id") == "" { // no request: the notifications are being refreshed
		return "", nil
	}
	id := c.QInt("category_id")
	switch {
	case id == 0:
		return " AND p.category_id IS NULL", nil
	case c.Q("exact") != "":
		return " AND p.category_id=?", []any{id}
	}
	return " AND p.category_id IN(WITH RECURSIVE t(id) AS (SELECT ? UNION SELECT c.id FROM product_categories c JOIN t ON c.parent_id=t.id) SELECT id FROM t)", []any{id}
}

// salesBy sums the facts per group. having, order and limit come from code only.
func (s scope) salesBy(g grouping, having, order string, limit int) ([]core.M, error) {
	facts, args := s.salesFacts()
	where := ""
	if g.items {
		w, a := categorySQL(s.Ctx)
		where, args = w, append(args, a...)
	}
	for _, col := range []string{"customer_id", "seller_id"} {
		if n := s.QInt(col); n != 0 {
			where += " AND f." + col + "=?"
			args = append(args, n)
		}
	}
	extra := "f.extra"
	if g.items {
		extra = "0"
	}
	rows, err := s.Tx.Rows("SELECT "+g.id+" AS id,"+g.label+" AS label,"+g.sub+` AS sub,COUNT(DISTINCT f.sale_id) AS count,SUM(f.qty) AS sold,SUM(f.rqty) AS returned_qty,SUM(f.qty-f.rqty) AS qty,
		SUM(f.gross) AS gross,SUM(f.discount) AS discount,SUM(f.returned) AS returned,SUM(`+extra+`) AS extra,SUM(f.net) AS net,SUM(f.cost) AS cost,SUM(f.profit) AS profit
		FROM `+facts+" f"+g.join+" WHERE 1"+where+" GROUP BY 1 HAVING "+having+" ORDER BY "+order+",1 LIMIT ?", append(args, limit)...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		r["margin"] = margin(core.I(r, "profit"), core.I(r, "net"))
		if id := core.I(r, "id"); g.link == "category" {
			r["link"] = fmt.Sprintf("#/reports/sales-product?exact=1&category_id=%d&from=%s&to=%s", id, s.from, s.to)
		} else if g.link != "" && id != 0 {
			r["link"] = g.link + fmt.Sprint(id)
		}
	}
	return rows, nil
}

func salesReport(g grouping, order string) func(scope) (*result, error) {
	return func(s scope) (*result, error) {
		rows, err := s.salesBy(g, "1", order, 100000)
		if err != nil {
			return nil, err
		}
		res := &result{Rows: rows, Columns: []column{text("label", g.title)}}
		if g.subTitle != "" {
			res.Columns = append(res.Columns, text("sub", g.subTitle))
		}
		if g.items {
			res.Columns = append(res.Columns, qty("sold", "تعداد فروش"), qty("returned_qty", "تعداد مرجوعی"))
			res.Note = "کرایهٔ حمل و خدمات جانبی فاکتور جزو فروش کالاها نیست."
		} else {
			res.Columns = append(res.Columns, count("count", "تعداد فاکتور"))
		}
		res.Columns = append(res.Columns, money("gross", "فروش"), money("discount", "تخفیف"), money("returned", "مرجوعی"))
		if !g.items {
			res.Columns = append(res.Columns, money("extra", "حمل و خدمات"))
		}
		res.Columns = append(res.Columns, money("net", "فروش خالص"), money("cost", "بهای تمام‌شده").only(profitPerm), money("profit", "سود ناخالص").only(profitPerm), percent("margin", "درصد سود").only(profitPerm))
		key := order[:len(order)-len(" DESC")]
		if order == "qty DESC,net DESC" {
			key = "sold"
		}
		res.Chart = bars(10, key)
		return res, nil
	}
}

func salesByMethod(s scope) (*result, error) {
	w, args := s.branchSQL("s.branch_id")
	args = append([]any{s.from, s.to}, args...)
	rows, err := s.Tx.Rows(`WITH d AS (SELECT s.id,s.total FROM sales s WHERE s.status='posted' AND s.doc_date BETWEEN ? AND ?`+w+`),
		a AS (SELECT d.id,CASE WHEN a.by_type='sale_return' THEN 'returned' ELSE COALESCE(r.method,'other') END AS method,a.amount FROM d JOIN allocations a ON a.doc_type='sale' AND a.doc_id=d.id LEFT JOIN receipts r ON a.by_type='receipt' AND r.id=a.by_id)
		SELECT x.method,COALESCE(m.name,CASE x.method WHEN 'returned' THEN 'تسویه با مرجوعی' WHEN 'credit' THEN 'نسیه (هنوز تسویه نشده)' ELSE 'سایر' END) AS label,COUNT(DISTINCT x.id) AS count,SUM(x.amount) AS amount FROM
			(SELECT * FROM a UNION ALL SELECT d.id,'credit',d.total-COALESCE((SELECT SUM(amount) FROM a WHERE a.id=d.id),0) FROM d) x
		LEFT JOIN payment_methods m ON m.key=x.method WHERE x.amount<>0 GROUP BY x.method ORDER BY amount DESC`, args...)
	if err != nil {
		return nil, err
	}
	var all int64
	for _, r := range rows {
		all += core.I(r, "amount")
	}
	for _, r := range rows {
		r["share"] = margin(core.I(r, "amount"), all)
	}
	return &result{Rows: rows, Chart: bars(0, "amount"), Note: "جمع این گزارش، مبلغ نهایی فاکتورهای این بازه همراه با مالیات و کارمزد اقساط است.",
		Columns: []column{text("label", "روش پرداخت"), {Key: "count", Label: "تعداد فاکتور", Type: "num"}, money("amount", "مبلغ"), percent("share", "سهم")}}, nil
}

func salesReturns(s scope) (*result, error) {
	w, args := s.branchSQL("r.branch_id")
	args = append([]any{s.from, s.to}, args...)
	if n := s.QInt("customer_id"); n != 0 {
		w, args = w+" AND r.customer_id=?", append(args, n)
	}
	rows, err := s.Tx.Rows(`SELECT r.id,r.number,r.doc_date,s.number AS sale_number,COALESCE(k.name,'مشتری متفرقه') AS customer,r.reason,r.net,r.tax,r.total,r.refund,'#/sales-returns/'||r.id AS link
		FROM sales_returns r JOIN sales s ON s.id=r.sale_id LEFT JOIN customers k ON k.id=r.customer_id WHERE r.status='posted' AND r.doc_date BETWEEN ? AND ?`+w+" ORDER BY r.doc_date DESC,r.id DESC", args...)
	return &result{Rows: rows, Columns: []column{{Key: "number", Label: "شماره", Type: "num"}, date("doc_date", "تاریخ"), text("sale_number", "فاکتور فروش"), text("customer", "مشتری"), text("reason", "دلیل"),
		money("net", "مبلغ کالا"), money("tax", "مالیات"), money("total", "جمع"), money("refund", "پول پس‌داده‌شده")}}, err
}

const trendMonths = 12

// forecast is the weighted average of the last three finished months; the latest counts three times, the one before twice.
func forecast(net []int64) (value int64, months int) {
	var sum, weights int64
	for i := 0; i < 3 && i < len(net); i++ {
		w := int64(3 - i)
		sum += net[len(net)-1-i] * w
		weights += w
		months++
	}
	return max(core.MulDiv(sum, 1, weights), 0), months
}

func salesTrend(s scope) (*result, error) {
	w, args := s.branchSQL("branch_id")
	to := s.Today()
	from, err := s.Tx.Str("SELECT COALESCE(MIN(doc_date),'"+to+"') FROM sales WHERE status='posted'"+w, args...) // months before the first sale say nothing
	if err != nil {
		return nil, err
	}
	y, m, _ := core.Jalali(to)
	ym := newYearMonth(y, m)
	next := newYearMonth(y, m+1)
	if m == 12 {
		next = newYearMonth(y+1, 1)
	}
	for range trendMonths {
		ym = ym.previous()
	}
	start, _ := core.JalaliMonthRange(ym.Year, ym.Month)
	list := spans(max(start, spanOf(from, "month").from), to, "month")
	figs, err := s.in(list[0].from, to).figuresBy(list)
	if err != nil {
		return nil, err
	}
	var done []int64
	rows := []core.M{}
	for i, sp := range list {
		net := figs[i].net()
		r := core.M{"label": sp.label, "short": sp.short, "net": net, "profit": figs[i].gross(), "state": "کامل", "link": entriesLink("net", sp.from, sp.to)}
		if i > 0 && figs[i-1].net() > 0 {
			r["change"] = core.MulDiv(net-figs[i-1].net(), 10000, figs[i-1].net())
		}
		if sp.to != spanOf(sp.to, "month").to {
			r["state"] = "تا امروز"
			delete(r, "change")
		} else {
			done = append(done, net)
		}
		rows = append(rows, r)
	}
	res := &result{Rows: rows, Chart: bars(0, "net", "forecast"), Columns: []column{text("label", "ماه"), price("net", "فروش خالص"), price("forecast", "پیش‌بینی"), percent("change", "تغییر نسبت به ماه قبل"), price("profit", "سود ناخالص").only(profitPerm), text("state", "وضعیت")}}
	guess, n := forecast(done)
	switch n {
	case 0:
		res.Note = "برای پیش‌بینی دست‌کم یک ماه کامل فروش لازم است."
		return res, nil
	case 1:
		res.Note = "پیش‌بینی فقط بر پایهٔ یک ماه کامل است و دقت کمی دارد."
	case 2:
		res.Note = "پیش‌بینی، میانگین وزنی دو ماه کامل اخیر است (وزن ماه آخر ۳ و ماه قبل ۲) و دقت کمی دارد."
	default:
		res.Note = "پیش‌بینی، میانگین وزنی سه ماه کامل اخیر است: وزن ماه آخر ۳، ماه قبل ۲ و ماه قبل‌تر ۱. مناسبت‌ها و فصل‌ها در آن حساب نشده است."
	}
	res.Rows = append(rows, core.M{"label": next.Label, "short": core.JalaliMonths[next.Month], "forecast": guess, "state": "پیش‌بینی"})
	res.Summary = []tile{{Label: "پیش‌بینی فروش " + next.Label, Value: guess, Type: "money"}}
	return res, nil
}

func periodOf(s scope, fallback string) string {
	if by := s.Q("by"); periodTitles[by] != "" {
		return by
	}
	return fallback
}

func profitByTime(s scope) (*result, error) {
	by := periodOf(s, "month")
	list := spans(s.from, s.to, by)
	figs, err := s.figuresBy(list)
	if err != nil {
		return nil, err
	}
	rows := byTime(func(i int, sp span) (core.M, bool) {
		f := figs[i]
		return core.M{"net": f.net(), "cost": f.cost(), "gross": f.gross(), "margin": margin(f.gross(), f.net()), "spent": f.spent(), "income": f[secIncome], "profit": f.profit(), "profit_margin": margin(f.profit(), f.net()),
			"link": entriesLink("profit", sp.from, sp.to)}, len(f) == 0
	}, list)
	return &result{Rows: rows, Chart: bars(0, "gross", "profit"), Columns: []column{text("label", periodTitles[by]), money("net", "فروش خالص"), money("cost", "بهای تمام‌شده"), money("gross", "سود ناخالص"), percent("margin", "درصد"),
		money("spent", "هزینه و ضایعات"), money("income", "سایر درآمدها"), money("profit", "سود خالص"), percent("profit_margin", "درصد")}}, nil
}
