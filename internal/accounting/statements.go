package accounting

import (
	"sort"

	"tebyar/internal/core"
)

// trialBalance is تراز آزمایشی. ?level=1|2|3|4 (4 = تفصیلی). The client shows 2, 4, 6 or 8 of the columns.
// Entries that close revenue and expense inside the range are left out unless ?closing=1, so a closed year keeps its turnover.
func trialBalance(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(c)
	if err != nil {
		return nil, err
	}
	level := c.QInt("level")
	if level == 0 {
		level = 2
	}
	if level < 1 || level > 4 {
		return nil, core.Errf("سطح تراز درست نیست.")
	}
	w, args := branchCond(branch)
	args = append([]any{from, to}, args...)
	if c.Q("closing") != "1" {
		w += " AND NOT (e.source_type='" + srcClosing + "' AND e.entry_date>=?1)"
	}
	party := "'' AS party_type,NULL AS party_id"
	if level == 4 {
		party = "l.party_type,l.party_id"
	}
	key := map[int64]string{1: "g.id", 2: "k.id"}[level]
	if key == "" {
		key = "a.id"
	}
	rows, err := c.Tx.Rows(`SELECT x.id AS account_id,x.code,x.name,l.party_type,l.party_id,`+partyName+`,l.opening,l.debit,l.credit FROM
		(SELECT `+key+` AS id,`+party+`,COALESCE(SUM(CASE WHEN e.entry_date<?1 THEN l.debit-l.credit END),0) AS opening,
			COALESCE(SUM(CASE WHEN e.entry_date>=?1 THEN l.debit END),0) AS debit,COALESCE(SUM(CASE WHEN e.entry_date>=?1 THEN l.credit END),0) AS credit
			FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id JOIN accounts k ON k.id=a.parent_id JOIN accounts g ON g.id=k.parent_id
			WHERE `+live+` AND e.entry_date<=?2`+w+` GROUP BY 1,2,3) l
		JOIN accounts x ON x.id=l.id WHERE l.opening<>0 OR l.debit<>0 OR l.credit<>0 ORDER BY x.code,l.party_type,party_name COLLATE FA`, args...)
	if err != nil {
		return nil, err
	}
	cols := []string{"opening_debit", "opening_credit", "debit", "credit", "total_debit", "total_credit", "closing_debit", "closing_credit"}
	sum := make([]int64, len(cols))
	for _, r := range rows {
		op := core.I(r, "opening")
		od, oc := max(op, 0), max(-op, 0)
		d, k := core.I(r, "debit"), core.I(r, "credit")
		cl := op + d - k
		for i, v := range []int64{od, oc, d, k, od + d, oc + k, max(cl, 0), max(-cl, 0)} {
			r[cols[i]] = v
			sum[i] += v
		}
	}
	sums := core.M{}
	balanced := true
	for i, k := range cols {
		sums[k] = sum[i]
		balanced = balanced && sum[i] == sum[i^1]
	}
	return core.M{"rows": rows, "sums": sums, "balanced": balanced, "from": from, "to": to}, nil
}

// Line is one account of a statement with its amount in the direction of the section.
type Line struct {
	AccountID int64  `json:"account_id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	SysKey    string `json:"sys_key"`
	Amount    int64  `json:"amount"`
}

// PL is an income statement in rial. Every amount is positive in its usual direction:
// a return, discount, cost or expense is a positive number that lowers the profit.
type PL struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Sales       int64  `json:"sales"`        // فروش کالا و خدمات, before returns and discounts, without VAT
	Returns     int64  `json:"returns"`      // برگشت از فروش
	Discounts   int64  `json:"discounts"`    // تخفیفات فروش
	SalesExtra  int64  `json:"sales_extra"`  // carriage and side services, plus any account the user added beside the sales accounts
	NetSales    int64  `json:"net_sales"`    // Sales - Returns - Discounts + SalesExtra
	COGS        int64  `json:"cogs"`         // cost of goods sold including the stock cost variance
	GrossProfit int64  `json:"gross_profit"` // NetSales - COGS
	Expenses    int64  `json:"expenses"`     // operating expenses, waste and shortages
	OtherIncome int64  `json:"other_income"` // installment fees, late fees, surpluses, other
	NetProfit   int64  `json:"net_profit"`   // GrossProfit - Expenses + OtherIncome

	SalesLines       []Line `json:"sales_lines"` // signed: returns and discounts are negative
	COGSLines        []Line `json:"cogs_lines"`
	ExpenseLines     []Line `json:"expense_lines"`
	OtherIncomeLines []Line `json:"other_income_lines"`
}

// ProfitLoss computes the income statement from the ledger for from..to (inclusive). branchID 0 means all branches.
// Entries of kind closing/opening are ignored, so a closed year still shows its profit. It checks no permission.
func ProfitLoss(c *core.Ctx, from, to string, branchID int64) (PL, error) {
	p := PL{From: from, To: to, SalesLines: []Line{}, COGSLines: []Line{}, ExpenseLines: []Line{}, OtherIncomeLines: []Line{}}
	w, args := branchCond(branchID)
	rows, err := c.Tx.Rows(`SELECT a.id,a.code,a.name,COALESCE(a.sys_key,'') AS sys_key,a.type,
		a.parent_id=(SELECT parent_id FROM accounts WHERE sys_key='sales') AS is_sales,a.parent_id=(SELECT parent_id FROM accounts WHERE sys_key='cogs') AS is_cogs,SUM(l.credit-l.debit) AS amount
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id
		WHERE e.status='posted' AND e.kind NOT IN('closing','opening') AND a.type IN('revenue','expense') AND e.entry_date BETWEEN ? AND ?`+w+` GROUP BY a.id HAVING amount<>0 ORDER BY a.code`,
		append([]any{from, to}, args...)...)
	if err != nil {
		return p, err
	}
	for _, r := range rows {
		l := Line{core.I(r, "id"), core.S(r, "code"), core.S(r, "name"), core.S(r, "sys_key"), core.I(r, "amount")}
		if core.S(r, "type") == "expense" {
			l.Amount = -l.Amount
		}
		switch {
		case core.I(r, "is_cogs") == 1:
			p.COGS += l.Amount
			p.COGSLines = append(p.COGSLines, l)
		case core.S(r, "type") == "expense":
			p.Expenses += l.Amount
			p.ExpenseLines = append(p.ExpenseLines, l)
		case core.I(r, "is_sales") == 1:
			p.NetSales += l.Amount
			p.SalesLines = append(p.SalesLines, l)
			switch l.SysKey {
			case "sales":
				p.Sales = l.Amount
			case "sales_return":
				p.Returns = -l.Amount
			case "sales_discount":
				p.Discounts = -l.Amount
			default:
				p.SalesExtra += l.Amount
			}
		default:
			p.OtherIncome += l.Amount
			p.OtherIncomeLines = append(p.OtherIncomeLines, l)
		}
	}
	p.GrossProfit = p.NetSales - p.COGS
	p.NetProfit = p.GrossProfit - p.Expenses + p.OtherIncome
	return p, nil
}

// incomeStatement compares with ?compare=prev (default), year or none. A period that is still running ends today,
// and the earlier one is cut at the same day, so that nine months are not compared with twelve.
func incomeStatement(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(c)
	if err != nil {
		return nil, err
	}
	until := max(from, min(to, c.Today()))
	cur, err := ProfitLoss(c, from, until, branch)
	if err != nil {
		return nil, err
	}
	out := core.M{"current": cur}
	if cmp := c.Q("compare"); cmp != "none" && c.Q("from") != "" {
		months := wholeMonths(from, to)
		if cmp == "year" {
			months = 12
		}
		if months > 0 {
			from, to = shiftMonths(from, -months), shiftMonths(until, -months)
		} else {
			from, to = previousDays(from, until)
		}
		out["previous"], err = ProfitLoss(c, from, to, branch)
	}
	return out, err
}

// shiftMonths moves a date by whole Jalali months; the last day of a month stays a last day.
func shiftMonths(iso string, n int) string {
	y, m, d := core.Jalali(iso)
	last := d == core.JalaliMonthDays(y, m)
	k := y*12 + m - 1 + n
	y, m = k/12, k%12+1
	if days := core.JalaliMonthDays(y, m); last || d > days {
		d = days
	}
	return core.JalaliToISO(y, m, d)
}

// wholeMonths is the number of Jalali months in from..to, or 0 when the range starts or ends inside a month.
func wholeMonths(from, to string) int {
	fy, fm, fd := core.Jalali(from)
	ty, tm, td := core.Jalali(to)
	if fd != 1 || td != core.JalaliMonthDays(ty, tm) {
		return 0
	}
	return (ty*12 + tm) - (fy*12 + fm) + 1
}

// previousDays is the span of the same length just before from..to.
func previousDays(from, to string) (string, string) {
	days := 1
	for d := from; d < to; d = core.AddDays(d, 1) {
		days++
	}
	return core.AddDays(from, -days), core.AddDays(from, -1)
}

type node struct {
	ID       int64   `json:"id"`
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Amount   int64   `json:"amount"`
	Children []*node `json:"children,omitempty"`
}

// balanceSheet is ترازنامه at ?date=. Profit that is not yet closed into equity is shown as its own lines.
func balanceSheet(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	date := c.Q("date")
	if date == "" {
		date = c.Today()
	}
	if !core.ValidDate(date) {
		return nil, core.Errf("تاریخ درست نیست.")
	}
	start, err := periodStart(c, date)
	if err != nil {
		return nil, err
	}
	w, args := branchCond(branch)
	rows, err := c.Tx.Rows(`SELECT a.id,a.code,a.name,a.type,k.id AS total_id,k.code AS total_code,k.name AS total_name,g.id AS group_id,g.code AS group_code,g.name AS group_name,
		SUM(l.debit-l.credit) AS balance,COALESCE(SUM(CASE WHEN e.entry_date>=? THEN l.debit-l.credit END),0) AS this_period
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id JOIN accounts k ON k.id=a.parent_id JOIN accounts g ON g.id=k.parent_id
		WHERE `+live+` AND e.entry_date<=?`+w+` GROUP BY a.id ORDER BY a.code`, append([]any{start, date}, args...)...)
	if err != nil {
		return nil, err
	}
	sections := map[string]*node{"asset": {Children: []*node{}}, "liability": {Children: []*node{}}, "equity": {Children: []*node{}}}
	var profit, earlier int64
	for _, r := range rows {
		typ, amount := core.S(r, "type"), -core.I(r, "balance")
		if typ == "revenue" || typ == "expense" {
			profit -= core.I(r, "this_period")
			earlier += amount + core.I(r, "this_period")
			continue
		}
		if typ == "asset" {
			amount = -amount
		}
		if amount == 0 {
			continue
		}
		n := sections[typ]
		n.Amount += amount
		for _, k := range []string{"group_", "total_", ""} {
			if i := len(n.Children); i == 0 || n.Children[i-1].ID != core.I(r, k+"id") {
				n.Children = append(n.Children, &node{ID: core.I(r, k+"id"), Code: core.S(r, k+"code"), Name: core.S(r, k+"name")})
			}
			n = n.Children[len(n.Children)-1]
			n.Amount += amount
		}
	}
	assets, liabilities, equity := sections["asset"], sections["liability"], sections["equity"]
	total := equity.Amount + profit + earlier
	return core.M{"date": date, "period_start": start, "assets": assets.Children, "liabilities": liabilities.Children, "equity": equity.Children,
		"total_assets": assets.Amount, "total_liabilities": liabilities.Amount, "period_profit": profit, "earlier_profit": earlier, "total_equity": total,
		"balanced": assets.Amount == liabilities.Amount+total}, nil
}

// periodStart is the first day of the fiscal period of a date, or of its Jalali year when no period exists yet.
func periodStart(c *core.Ctx, date string) (string, error) {
	s, err := c.Tx.Str("SELECT start_date FROM fiscal_periods WHERE ? BETWEEN start_date AND end_date", date)
	if err == nil && s == "" {
		y, _, _ := core.Jalali(date)
		s, _ = core.JalaliYearRange(y)
	}
	return s, err
}

var flowGroups = []struct{ key, title string }{
	{"customers", "دریافت از مشتریان"}, {"suppliers", "پرداخت به تأمین‌کنندگان"}, {"expenses", "پرداخت هزینه‌ها"}, {"income", "سایر درآمدها"},
	{"assets", "خرید و فروش دارایی ثابت"}, {"owner", "سرمایه و برداشت مالک"}, {"other", "سایر دریافت‌ها و پرداخت‌ها"},
}

var flowByAccount = map[string]string{"ar": "customers", "customer_deposit": "customers", "notes_rec": "customers", "notes_collect": "customers", "vat_out": "customers",
	"ap": "suppliers", "supplier_deposit": "suppliers", "notes_pay": "suppliers", "vat_in": "suppliers", "inventory": "suppliers",
	"installment_income": "customers", "late_fee_income": "customers", "fixed_assets": "assets"}

func flowGroup(r core.M) string {
	switch core.S(r, "source_type") {
	case "sale", "sale_return":
		return "customers"
	case "purchase", "purchase_return":
		return "suppliers"
	}
	switch core.S(r, "party_type") {
	case "customer":
		return "customers"
	case "supplier":
		return "suppliers"
	}
	if core.I(r, "is_sales") == 1 {
		return "customers"
	}
	if g := flowByAccount[core.S(r, "sys_key")]; g != "" {
		return g
	}
	if g := map[string]string{"expense": "expenses", "revenue": "income", "equity": "owner"}[core.S(r, "type")]; g != "" {
		return g
	}
	return "other"
}

// cashFlow is صورت جریان وجوه نقد, direct method. In a balanced entry the other lines add up to exactly the cash moved,
// so summing them by account splits every cash movement without estimates.
func cashFlow(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	from, to, err := dateRange(c)
	if err != nil {
		return nil, err
	}
	w, args := branchCond(branch)
	args = append([]any{from, to}, args...)
	const cash = "(SELECT id FROM accounts WHERE parent_id=(SELECT parent_id FROM accounts WHERE sys_key='cash'))"
	funds, err := c.Tx.Rows(`SELECT l.account_id,l.name AS account_name,l.party_type,l.party_id,`+partyName+`,l.opening,l.inflow,l.outflow,l.opening+l.inflow-l.outflow AS closing FROM
		(SELECT l.account_id,a.name,a.code,l.party_type,l.party_id,COALESCE(SUM(CASE WHEN e.entry_date<?1 THEN l.debit-l.credit END),0) AS opening,
		COALESCE(SUM(CASE WHEN e.entry_date>=?1 THEN l.debit END),0) AS inflow,COALESCE(SUM(CASE WHEN e.entry_date>=?1 THEN l.credit END),0) AS outflow
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id
		WHERE `+live+` AND e.entry_date<=?2 AND l.account_id IN `+cash+w+` GROUP BY 1,2,3,4,5) l ORDER BY l.code,l.party_id`, args...)
	if err != nil {
		return nil, err
	}
	rows, err := c.Tx.Rows(`SELECT a.id,a.code,a.name,COALESCE(a.sys_key,'') AS sys_key,a.type,a.parent_id=(SELECT parent_id FROM accounts WHERE sys_key='sales') AS is_sales,
		l.party_type,e.source_type,SUM(l.credit-l.debit) AS amount
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id
		WHERE `+live+` AND e.entry_date BETWEEN ?1 AND ?2 AND l.account_id NOT IN `+cash+w+`
		AND EXISTS(SELECT 1 FROM journal_lines x WHERE x.entry_id=e.id AND x.account_id IN `+cash+`) GROUP BY a.id,l.party_type,e.source_type`, args...)
	if err != nil {
		return nil, err
	}
	type group struct {
		Key    string  `json:"key"`
		Title  string  `json:"title"`
		Amount int64   `json:"amount"`
		Lines  []*Line `json:"lines"`
	}
	byKey := map[string]*group{}
	groups := []*group{}
	for _, g := range flowGroups {
		byKey[g.key] = &group{Key: g.key, Title: g.title}
	}
	var net int64
	for _, r := range rows {
		g, amount := byKey[flowGroup(r)], core.I(r, "amount")
		net += amount
		g.Amount += amount
		i := 0
		for i < len(g.Lines) && g.Lines[i].AccountID != core.I(r, "id") {
			i++
		}
		if i == len(g.Lines) {
			g.Lines = append(g.Lines, &Line{AccountID: core.I(r, "id"), Code: core.S(r, "code"), Name: core.S(r, "name"), SysKey: core.S(r, "sys_key")})
		}
		g.Lines[i].Amount += amount
	}
	for _, d := range flowGroups {
		g := byKey[d.key]
		if g.Lines == nil {
			continue
		}
		sort.Slice(g.Lines, func(i, j int) bool { return g.Lines[i].Code < g.Lines[j].Code })
		groups = append(groups, g)
	}
	var opening, closing int64
	for _, f := range funds {
		opening += core.I(f, "opening")
		closing += core.I(f, "closing")
	}
	return core.M{"from": from, "to": to, "opening": opening, "groups": groups, "net": net, "closing": closing, "funds": funds, "balanced": opening+net == closing}, nil
}
