package reports

import (
	"tebyar/internal/core"
)

// report is one entry of the report centre. perms: any of them, on top of reports.view.
type report struct {
	Key     string   `json:"key"`
	Title   string   `json:"title"`
	Group   string   `json:"group"`
	Hint    string   `json:"hint"`
	Filters []string `json:"filters"`
	Dates   string   `json:"dates"`  // range, to (state at one day) or none
	Period  string   `json:"period"` // first choice of the date range: month, year or all
	perms   []string
	hidden  bool // opened from a figure, not listed
	due     bool // the period is about due dates, which may lie in the future
	run     func(scope) (*result, error)
}

type column struct {
	Key   string            `json:"key"`
	Label string            `json:"label"`
	Type  string            `json:"type,omitempty"`
	Sum   bool              `json:"sum,omitempty"`
	Tones map[string]string `json:"tones,omitempty"` // for type badge: value → tone
	need  string            // permission to see this column
}

type tile struct {
	Label string `json:"label"`
	Value any    `json:"value"`
	Type  string `json:"type"`
	Tone  string `json:"tone,omitempty"`
	need  string
}

// chart is drawn from columns of the rows, so it can never show other figures than the table.
type chart struct {
	Type   string   `json:"type"` // bar or line
	Labels []string `json:"labels"`
	Series []core.M `json:"series"`
	Format string   `json:"format"`
	keys   []string
	top    int
}

type result struct {
	Title   string           `json:"title"`
	From    string           `json:"from,omitempty"`
	To      string           `json:"to,omitempty"`
	Note    string           `json:"note,omitempty"`
	Columns []column         `json:"columns"`
	Rows    []core.M         `json:"rows"`
	Sums    map[string]int64 `json:"sums"`
	Summary []tile           `json:"summary,omitempty"`
	Chart   *chart           `json:"chart,omitempty"`
}

func text(key, label string) column    { return column{Key: key, Label: label, Type: "text"} }
func date(key, label string) column    { return column{Key: key, Label: label, Type: "date"} }
func money(key, label string) column   { return column{Key: key, Label: label, Type: "money", Sum: true} }
func price(key, label string) column   { return column{Key: key, Label: label, Type: "money"} }
func qty(key, label string) column     { return column{Key: key, Label: label, Type: "qty", Sum: true} }
func count(key, label string) column   { return column{Key: key, Label: label, Type: "num", Sum: true} }
func percent(key, label string) column { return column{Key: key, Label: label, Type: "percent"} }
func (col column) only(permission string) column {
	col.need = permission
	return col
}

const profitPerm, costPerm = "reports.profit", "products.cost"

// allowed returns an error when the user may not open the report.
func allowed(c *core.Ctx, r report) error {
	if r.Group == gPurchases { // the purchase pages hide these amounts too
		if err := c.Need(costPerm); err != nil {
			return err
		}
	}
	if len(r.perms) == 0 {
		return nil
	}
	return c.Need(r.perms...)
}

func catalogue(c *core.Ctx) (any, error) {
	out := []report{}
	for _, r := range registry {
		if !r.hidden && allowed(c, r) == nil {
			if r.Filters == nil {
				r.Filters = []string{}
			}
			out = append(out, r)
		}
	}
	return core.M{"reports": out}, nil
}

func runReport(c *core.Ctx) (any, error) {
	for _, r := range registry {
		if r.Key != c.R.PathValue("key") {
			continue
		}
		if err := allowed(c, r); err != nil {
			return nil, err
		}
		first, err := firstDate(c)
		if err != nil {
			return nil, err
		}
		end := c.Today()
		if r.due {
			first, end = "1900-01-01", "9999-12-31"
		}
		s, err := newScope(c, first, end)
		if err != nil {
			return nil, err
		}
		if s.from <= c.Today() { // nothing is posted in the future; only due dates lie there
			s.to = min(s.to, end)
		}
		res, err := r.run(s)
		if err != nil {
			return nil, err
		}
		if res.Title == "" {
			res.Title = r.Title
		}
		switch r.Dates {
		case "range":
			if res.From, res.To = s.from, s.to; r.due && s.to == end { // open-ended
				res.From, res.To = "", ""
			}
		case "to":
			res.To = s.to
		}
		res.finish(c)
		return res, nil
	}
	return nil, core.ErrNotFound
}

// finish removes what the user may not see, adds the columns up and fills the chart.
func (r *result) finish(c *core.Ctx) {
	keep := r.Columns[:0:0]
	for _, col := range r.Columns {
		if col.need != "" && !c.Can(col.need) {
			for _, row := range r.Rows {
				delete(row, col.Key)
			}
			continue
		}
		keep = append(keep, col)
	}
	r.Columns, r.Sums = keep, map[string]int64{}
	if r.Rows == nil {
		r.Rows = []core.M{}
	}
	for _, col := range keep {
		if col.Sum {
			for _, row := range r.Rows {
				r.Sums[col.Key] += core.I(row, col.Key)
			}
		}
	}
	tiles := r.Summary[:0:0]
	for _, t := range r.Summary {
		if t.need == "" || c.Can(t.need) {
			tiles = append(tiles, t)
		}
	}
	r.Summary = tiles
	if r.Chart == nil {
		return
	}
	rows := r.Rows
	if r.Chart.top > 0 && len(rows) > r.Chart.top {
		rows = rows[:r.Chart.top]
	}
	if len(rows) < 2 { // one bar says no more than the number itself
		r.Chart = nil
		return
	}
	for _, row := range rows {
		label := core.S(row, "short")
		if label == "" {
			label = core.S(row, r.Columns[0].Key)
		}
		r.Chart.Labels = append(r.Chart.Labels, label)
	}
	flat := true // nothing but zeros is not worth a chart
	for _, key := range r.Chart.keys {
		for _, col := range keep {
			if col.Key == key {
				values := make([]any, len(rows))
				for i, row := range rows {
					values[i] = row[key]
					flat = flat && core.I(row, key) == 0
				}
				r.Chart.Series, r.Chart.Format = append(r.Chart.Series, core.M{"name": col.Label, "values": values}), col.Type
			}
		}
	}
	if flat {
		r.Chart = nil
	}
}

func bars(top int, keys ...string) *chart { return &chart{Type: "bar", keys: keys, top: top} }
func line(keys ...string) *chart          { return &chart{Type: "line", keys: keys} }

const (
	gSales, gProfit, gGoods = "فروش", "سود", "کالا و موجودی"
	gPurchases, gMoney      = "خرید", "دریافت، پرداخت و هزینه"
	gParties, gTax          = "بدهکاران و بستانکاران", "مالیات"
)

func single(p string) []string { return []string{p} }

var registry []report

func init() {
	sales, itemFilters := single("sales.view"), []string{"category_id", "customer_id", "seller_id"}
	registry = []report{
		{Key: "sales-day", Title: "فروش روزانه", Group: gSales, Hint: "فروش هر روز، با تخفیف و مرجوعی", perms: sales, run: salesByTime("day")},
		{Key: "sales-week", Title: "فروش هفتگی", Group: gSales, Hint: "فروش هر هفته از شنبه تا جمعه", Period: "year", perms: sales, run: salesByTime("week")},
		{Key: "sales-month", Title: "فروش ماهانه", Group: gSales, Hint: "فروش هر ماه", Period: "year", perms: sales, run: salesByTime("month")},
		{Key: "sales-year", Title: "فروش سالانه", Group: gSales, Hint: "فروش هر سال از اول کار", Period: "all", perms: sales, run: salesByTime("year")},
		{Key: "sales-product", Title: "فروش هر کالا", Group: gSales, Hint: "تعداد و مبلغ فروش هر کالا", Filters: itemFilters, perms: sales, run: salesReport(byProduct, "net DESC")},
		{Key: "sales-category", Title: "فروش هر دسته", Group: gSales, Hint: "فروش به تفکیک دستهٔ کالا", Filters: itemFilters[1:], perms: sales, run: salesReport(byCategory, "net DESC")},
		{Key: "sales-customer", Title: "فروش به هر مشتری", Group: gSales, Hint: "بهترین مشتریان در این بازه", Filters: single("seller_id"), perms: sales, run: salesReport(byCustomer, "net DESC")},
		{Key: "sales-seller", Title: "فروش هر فروشنده", Group: gSales, Hint: "عملکرد فروشنده‌ها", perms: sales, run: salesReport(bySeller, "net DESC")},
		{Key: "sales-branch", Title: "فروش هر شعبه", Group: gSales, Hint: "مقایسهٔ شعبه‌ها", perms: sales, run: salesReport(byBranch, "net DESC")},
		{Key: "sales-method", Title: "فروش بر اساس روش پرداخت", Group: gSales, Hint: "نقد، کارت، چک و نسیه", perms: sales, run: salesByMethod},
		{Key: "sales-returns", Title: "مرجوعی فروش", Group: gSales, Hint: "کالاهایی که مشتری پس داده است", Filters: single("customer_id"), perms: sales, run: salesReturns},
		{Key: "sales-trend", Title: "روند فروش و پیش‌بینی ماه بعد", Group: gSales, Hint: "فروش ماه‌های اخیر و برآورد ماه آینده", Dates: "none", perms: sales, run: salesTrend},

		{Key: "profit", Title: "سود ناخالص و سود خالص", Group: gProfit, Hint: "سود هر روز، هفته، ماه یا سال", Filters: single("by"), Period: "year", perms: single(profitPerm), run: profitByTime},
		{Key: "profit-product", Title: "سود هر کالا", Group: gProfit, Hint: "هر کالا چقدر سود داده است", Filters: itemFilters, perms: single(profitPerm), run: salesReport(byProduct, "profit DESC")},
		{Key: "profit-category", Title: "سود هر دسته", Group: gProfit, Hint: "کدام دسته سودآورتر است", Filters: itemFilters[1:], perms: single(profitPerm), run: salesReport(byCategory, "profit DESC")},

		{Key: "best-products", Title: "کالاهای پرفروش", Group: gGoods, Hint: "بر اساس تعداد فروش", Filters: itemFilters, perms: sales, run: salesReport(byProduct, "qty DESC,net DESC")},
		{Key: "slow-products", Title: "کالاهای کم‌فروش و راکد", Group: gGoods, Hint: "موجود است ولی مدتی است فروش نرفته", Filters: single("category_id"), Dates: "none", perms: single("stock.view"), run: slowProducts},
		{Key: "unsold-products", Title: "کالاهای فروش‌نرفته", Group: gGoods, Hint: "کالاهایی که هنوز یک بار هم فروخته نشده‌اند", Filters: single("category_id"), Dates: "none", perms: single("stock.view"), run: unsoldProducts},
		{Key: "stock-value", Title: "ارزش موجودی انبار", Group: gGoods, Hint: "تعداد و ارزش کالا در یک تاریخ", Filters: []string{"category_id", "warehouse_id"}, Dates: "to", perms: single(costPerm), run: stockValue},
		{Key: "low-stock", Title: "کالاهای رو به اتمام", Group: gGoods, Hint: "موجودی به حداقل رسیده یا تمام شده", Filters: single("category_id"), Dates: "none", perms: single("stock.view"), run: lowStockReport},
		{Key: "expiring", Title: "تاریخ انقضای کالاها", Group: gGoods, Hint: "منقضی‌شده و نزدیک به انقضا", Filters: single("category_id"), Dates: "none", perms: single("stock.view"), run: expiringReport},

		{Key: "purchases", Title: "خرید در هر دوره", Group: gPurchases, Hint: "خرید هر روز، هفته، ماه یا سال", Filters: []string{"by", "supplier_id"}, Period: "year", perms: single("purchases.view"), run: purchasesByTime},
		{Key: "purchases-supplier", Title: "خرید از هر تأمین‌کننده", Group: gPurchases, Hint: "از چه کسی چقدر خریده‌اید", Period: "year", perms: single("purchases.view"), run: purchasesBySupplier},
		{Key: "purchase-returns", Title: "برگشت از خرید", Group: gPurchases, Hint: "کالاهای پس‌داده به تأمین‌کننده", Filters: single("supplier_id"), Period: "year", perms: single("purchases.view"), run: purchaseReturns},

		{Key: "receipts", Title: "دریافت‌ها", Group: gMoney, Hint: "پول و چک دریافت‌شده", Filters: []string{"method", "customer_id"}, perms: single("treasury.view"), run: moneyDocs("receipt")},
		{Key: "payments", Title: "پرداخت‌ها", Group: gMoney, Hint: "پول و چک پرداخت‌شده", Filters: []string{"method", "supplier_id"}, perms: single("treasury.view"), run: moneyDocs("payment")},
		{Key: "cash-flow", Title: "جریان نقدی", Group: gMoney, Hint: "پول از کجا آمد و کجا رفت", perms: single("treasury.view"), run: cashFlow},
		{Key: "funds", Title: "گردش صندوق و بانک", Group: gMoney, Hint: "مانده اول، ورود، خروج و مانده آخر", perms: single("treasury.view"), run: fundTurnover},
		{Key: "expenses", Title: "هزینه‌ها", Group: gMoney, Hint: "هزینه به تفکیک نوع", perms: single("expenses.view"), run: byAccount(secExpense, secLoss)},
		{Key: "incomes", Title: "سایر درآمدها", Group: gMoney, Hint: "درآمد غیر از فروش", perms: single("expenses.view"), run: byAccount(secIncome)},
		{Key: "checks", Title: "چک‌ها", Group: gMoney, Hint: "چک‌ها بر اساس سررسید", Filters: []string{"direction", "check_status"}, Period: "all", due: true, perms: single("checks.view"), run: checksReport},
		{Key: "installments", Title: "اقساط", Group: gMoney, Hint: "قسط‌ها بر اساس سررسید", Filters: []string{"installment_status", "customer_id"}, Period: "all", due: true, perms: single("installments.view"), run: installmentsReport},

		{Key: "debtors", Title: "بدهکاران", Group: gParties, Hint: "چه کسانی به شما بدهکارند", Dates: "to", perms: []string{"customers.view", "suppliers.view"}, run: parties(1)},
		{Key: "creditors", Title: "بستانکاران", Group: gParties, Hint: "به چه کسانی بدهکارید", Dates: "to", perms: []string{"customers.view", "suppliers.view"}, run: parties(-1)},
		{Key: "balances", Title: "ماندهٔ همهٔ طرف‌حساب‌ها", Group: gParties, Hint: "بدهکار و بستانکار در یک تاریخ", Dates: "to", perms: []string{"customers.view", "suppliers.view"}, run: parties(0)},

		{Key: "tax", Title: "مالیات بر ارزش افزوده", Group: gTax, Hint: "گرفته‌شده، پرداخت‌شده و خالص هر فصل", Period: "year", perms: []string{"accounting.reports", profitPerm}, run: taxBySeason},

		{Key: "entries", Title: "ریز محاسبه", hidden: true, run: entries},
		{Key: "cash-docs", Title: "ریز دریافت و پرداخت نقدی", hidden: true, perms: []string{"treasury.view", profitPerm}, run: cashDocsReport},
	}
	for i := range registry {
		r := &registry[i]
		if r.Dates == "" {
			r.Dates = "range"
		}
		if r.Dates == "range" && r.Period == "" {
			r.Period = "month"
		}
	}
}
