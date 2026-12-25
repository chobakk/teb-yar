package reports

import (
	"fmt"
	"slices"
	"sort"
	"time"

	"tebyar/internal/core"
)

// scope is the period and branch a report covers. branch 0 = every branch.
type scope struct {
	*core.Ctx
	from, to string
	branch   int64
}

func (s scope) in(from, to string) scope { s.from, s.to = from, to; return s }

// branchSQL limits a query to the scope's branch; append it to WHERE.
func (s scope) branchSQL(col string) (string, []any) {
	if s.branch == 0 {
		return "", nil
	}
	return " AND " + col + "=?", []any{s.branch}
}

// newScope reads from, to and branch_id; from and to stand for a missing date. A user tied to a branch only ever gets that branch.
func newScope(c *core.Ctx, from, to string) (scope, error) {
	s := scope{Ctx: c, from: from, to: to, branch: c.QInt("branch_id")}
	if v := c.Q("from"); v != "" {
		s.from = v
	}
	if v := c.Q("to"); v != "" {
		s.to = v
	}
	if !core.ValidDate(s.from) || !core.ValidDate(s.to) {
		return s, core.Errf("تاریخ شروع یا پایان گزارش درست نیست.")
	}
	if s.from > s.to {
		return s, core.Errf("تاریخ شروع گزارش بعد از تاریخ پایان آن است.")
	}
	if c.User != nil && c.User.BranchID != nil {
		if s.branch != 0 {
			if err := c.CheckBranch(s.branch); err != nil {
				return s, err
			}
		}
		s.branch = *c.User.BranchID
	}
	return s, nil
}

// ---- profit and loss, always from the journal ----

// Sections of the income statement. Together they cover every revenue and expense account, also those the shop adds itself.
const (
	secGross    = "gross"    // فروش ناخالص
	secDiscount = "discount" // تخفیف
	secReturns  = "returns"  // مرجوعی
	secExtra    = "extra"    // حمل و خدمات جانبی و هر حساب دیگر گروه فروش
	secCogs     = "cogs"
	secVariance = "variance"
	secExpense  = "expense"
	secLoss     = "loss"   // ضایعات و کسری
	secIncome   = "income" // سایر درآمدها
)

var (
	netSections   = []string{secGross, secDiscount, secReturns, secExtra}
	grossSections = append(slices.Clone(netSections), secCogs, secVariance)
	allSections   = append(slices.Clone(grossSections), secExpense, secLoss, secIncome)
)

// inStatement leaves out opening and closing entries, and the reversal of such an entry (a reopened year).
const inStatement = ` AND e.status='posted' AND e.kind NOT IN('opening','closing')
	AND NOT (e.kind='reversal' AND EXISTS(SELECT 1 FROM journal_entries o WHERE o.id=e.reversal_of AND o.kind IN('opening','closing')))`

type account struct {
	id                          int64
	code, name, nature, section string
}

// statementAccounts returns every revenue and expense account with its section.
func statementAccounts(c *core.Ctx) (map[int64]account, error) {
	rows, err := c.Tx.Rows(`SELECT a.id,a.code,a.name,a.nature,a.type,COALESCE(a.sys_key,'') AS sys_key,
		COALESCE((SELECT x.sys_key FROM accounts x WHERE x.parent_id=a.parent_id AND x.sys_key IN('sales','cogs','waste')),'') AS family
		FROM accounts a WHERE a.level=3 AND a.type IN('revenue','expense')`)
	if err != nil {
		return nil, err
	}
	out := map[int64]account{}
	for _, r := range rows {
		sec := secIncome
		switch key, family := core.S(r, "sys_key"), core.S(r, "family"); {
		case key == "sales":
			sec = secGross
		case key == "sales_discount":
			sec = secDiscount
		case key == "sales_return":
			sec = secReturns
		case key == "inv_variance":
			sec = secVariance
		case family == "sales":
			sec = secExtra
		case family == "cogs":
			sec = secCogs
		case family == "waste":
			sec = secLoss
		case core.S(r, "type") == "expense":
			sec = secExpense
		}
		id := core.I(r, "id")
		out[id] = account{id, core.S(r, "code"), core.S(r, "name"), core.S(r, "nature"), sec}
	}
	return out, nil
}

// figures holds credit minus debit per section, so adding sections up gives profit.
type figures map[string]int64

func (f figures) sum(sections ...string) (n int64) {
	for _, s := range sections {
		n += f[s]
	}
	return
}
func (f figures) net() int64    { return f.sum(netSections...) }
func (f figures) gross() int64  { return f.sum(grossSections...) }
func (f figures) profit() int64 { return f.sum(allSections...) }
func (f figures) cost() int64   { return -f.sum(secCogs, secVariance) }
func (f figures) spent() int64  { return -f.sum(secExpense, secLoss) }

// margin is part of whole in basis points; nil when there is no whole.
func margin(part, whole int64) any {
	if whole <= 0 {
		return nil
	}
	return core.MulDiv(part, 10000, whole)
}

type posting struct {
	date   string
	acc    account
	amount int64 // credit minus debit
}

// postings sums the income statement accounts per day and account.
func (s scope) postings() ([]posting, error) {
	accs, err := statementAccounts(s.Ctx)
	if err != nil {
		return nil, err
	}
	w, args := s.branchSQL("e.branch_id")
	rows, err := s.Tx.Rows(`SELECT e.entry_date AS d,l.account_id AS a,SUM(l.credit-l.debit) AS n FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id
		JOIN accounts a ON a.id=l.account_id AND a.type IN('revenue','expense')
		WHERE e.entry_date BETWEEN ? AND ?`+inStatement+w+" GROUP BY 1,2 ORDER BY 1", append([]any{s.from, s.to}, args...)...)
	out := make([]posting, len(rows))
	for i, r := range rows {
		out[i] = posting{core.S(r, "d"), accs[core.I(r, "a")], core.I(r, "n")}
	}
	return out, err
}

func total(ps []posting) figures {
	f := figures{}
	for _, p := range ps {
		f[p.acc.section] += p.amount
	}
	return f
}

// figures reads the income statement of the scope.
func (s scope) figures() (figures, error) {
	ps, err := s.postings()
	return total(ps), err
}

// ---- calendar ----

type span struct{ label, short, from, to string }

var seasons = [4]string{"بهار", "تابستان", "پاییز", "زمستان"}

func daysBetween(from, to string) int {
	a, _ := time.Parse("2006-01-02", from)
	b, _ := time.Parse("2006-01-02", to)
	return int(b.Sub(a).Hours() / 24)
}

// spanOf returns the whole day, week (from Saturday), month, season or year around a date.
func spanOf(date, by string) span {
	y, m, d := core.Jalali(date)
	switch by {
	case "week":
		t, _ := time.Parse("2006-01-02", date)
		from := core.AddDays(date, -(int(t.Weekday())+1)%7)
		to := core.AddDays(from, 6)
		_, fm, fd := core.Jalali(from)
		return span{"هفتهٔ " + core.JalaliText(from), fmt.Sprintf("%d %s", fd, core.JalaliMonths[fm]), from, to}
	case "month":
		from, to := core.JalaliMonthRange(y, m)
		return span{fmt.Sprintf("%s %d", core.JalaliMonths[m], y), core.JalaliMonths[m], from, to}
	case "season":
		q := (m - 1) / 3
		from, _ := core.JalaliMonthRange(y, q*3+1)
		_, to := core.JalaliMonthRange(y, q*3+3)
		return span{fmt.Sprintf("%s %d", seasons[q], y), seasons[q], from, to}
	case "year":
		from, to := core.JalaliYearRange(y)
		return span{fmt.Sprint(y), fmt.Sprint(y), from, to}
	}
	return span{core.JalaliText(date), fmt.Sprintf("%d/%d", m, d), date, date}
}

// spans cuts a period into days, weeks… The first and last one are clipped to the period.
func spans(from, to, by string) []span {
	out := []span{}
	for d := from; d <= to; {
		s := spanOf(d, by)
		s.from, s.to = max(s.from, from), min(s.to, to)
		out = append(out, s)
		d = core.AddDays(s.to, 1)
	}
	return out
}

// spanIndex finds the span that holds date.
func spanIndex(list []span, date string) int {
	return sort.Search(len(list), func(i int) bool { return list[i].to >= date })
}

// figuresBy is the income statement of each span.
func (s scope) figuresBy(list []span) ([]figures, error) {
	out := make([]figures, len(list))
	for i := range out {
		out[i] = figures{}
	}
	ps, err := s.postings()
	for _, p := range ps {
		if i := spanIndex(list, p.date); i < len(list) {
			out[i][p.acc.section] += p.amount
		}
	}
	return out, err
}

// firstDate is the date of the first journal entry, or today in an empty shop.
func firstDate(c *core.Ctx) (string, error) {
	d, err := c.Tx.Str("SELECT MIN(entry_date) FROM journal_entries")
	if d == "" {
		d = c.Today()
	}
	return d, err
}

// ---- cash and balances ----

// realEntries leaves out opening balances: they are neither money that came in nor stock that was bought.
const realEntries = inStatement + ` AND e.source_type<>'opening'
	AND NOT EXISTS(SELECT 1 FROM journal_lines ol JOIN accounts oa ON oa.id=ol.account_id WHERE ol.entry_id=e.id AND oa.sys_key='opening')`

// cashDocs is one row per document that changed cash or bank: its net effect, so an edited or voided document and a
// transfer between two funds do not count twice. Give it from, to and the branch arguments.
func (s scope) cashDocs() (string, []any) {
	w, args := s.branchSQL("e.branch_id")
	return `(SELECT d.*,CASE d.source_type
			WHEN 'receipt' THEN CASE COALESCE(r.party_type,'') WHEN 'supplier' THEN 'from_supplier' WHEN 'customer' THEN 'from_customer' ELSE CASE WHEN r.source_type='sale' THEN 'from_customer' ELSE 'other_in' END END
			WHEN 'payment' THEN CASE COALESCE(p.party_type,'') WHEN 'supplier' THEN 'to_supplier' WHEN 'customer' THEN 'to_customer' ELSE CASE WHEN p.source_type IN('sale','sale_return') THEN 'to_customer' ELSE 'other_out' END END
			WHEN 'check_event' THEN CASE WHEN d.amount>0 THEN 'check_in' ELSE 'check_out' END
			WHEN 'expense' THEN 'expense' WHEN 'income' THEN 'income' WHEN 'fund_transfer' THEN 'fee'
			ELSE CASE WHEN d.amount>0 THEN 'other_in' ELSE 'other_out' END END AS flow
		FROM (SELECT e.source_type,e.source_id,e.entry_date,MAX(e.id) AS entry_id,e.description,SUM(l.debit-l.credit) AS amount
			FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id JOIN accounts a ON a.id=l.account_id AND a.sys_key IN('cash','bank')
			WHERE e.entry_date BETWEEN ? AND ?` + realEntries + w + `
			GROUP BY e.source_type,COALESCE(e.source_id,-COALESCE(e.reversal_of,e.id)),e.entry_date HAVING SUM(l.debit-l.credit)<>0) d
		LEFT JOIN receipts r ON d.source_type='receipt' AND r.id=d.source_id LEFT JOIN payments p ON d.source_type='payment' AND p.id=d.source_id)`,
		append([]any{s.from, s.to}, args...)
}

var flowTitles = map[string]string{
	"from_customer": "دریافت از مشتریان", "from_supplier": "دریافت از تأمین‌کنندگان", "check_in": "وصول چک‌های دریافتی", "income": "درآمدهای دیگر", "other_in": "سایر دریافت‌ها",
	"to_supplier": "پرداخت به تأمین‌کنندگان", "to_customer": "پرداخت به مشتریان", "check_out": "پاس شدن چک‌های پرداختی", "expense": "هزینه‌ها", "fee": "انتقال وجه و کارمزد آن", "other_out": "سایر پرداخت‌ها",
}

// flows sums cash in and out per kind, largest first.
func (s scope) flows() ([]core.M, error) {
	q, args := s.cashDocs()
	rows, err := s.Tx.Rows("SELECT flow,SUM(MAX(amount,0)) AS money_in,SUM(MAX(-amount,0)) AS money_out FROM "+q+" GROUP BY flow ORDER BY MAX(SUM(MAX(amount,0)),SUM(MAX(-amount,0))) DESC,flow", args...)
	for _, r := range rows {
		r["label"] = flowTitles[core.S(r, "flow")]
	}
	return rows, err
}

// factors explains why cash changed by another amount than profit: effect on cash of every other group of accounts.
// profit + the sum of all factors = change of cash and bank.
func (s scope) factors() (map[string]int64, error) {
	w, args := s.branchSQL("e.branch_id")
	rows, err := s.Tx.Rows(`SELECT CASE WHEN a.sys_key IN('ar','notes_rec','notes_collect','customer_deposit') THEN 'receivables' WHEN a.sys_key='inventory' THEN 'stock'
			WHEN a.sys_key IN('ap','notes_pay','supplier_deposit') THEN 'payables' WHEN a.sys_key IN('vat_in','vat_out') THEN 'tax' WHEN a.type='equity' THEN 'owner' ELSE 'other' END AS k,SUM(l.credit-l.debit) AS n
		FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id JOIN accounts a ON a.id=l.account_id
		WHERE e.entry_date BETWEEN ? AND ? AND a.type NOT IN('revenue','expense') AND COALESCE(a.sys_key,'') NOT IN('cash','bank')`+realEntries+w+" GROUP BY 1", append([]any{s.from, s.to}, args...)...)
	out := map[string]int64{}
	for _, r := range rows {
		out[core.S(r, "k")] = core.I(r, "n")
	}
	return out, err
}

// partySQL is the balance of every customer and supplier at the end of the scope: positive = owes the shop.
func (s scope) partySQL() (string, []any) {
	w, args := s.branchSQL("e.branch_id")
	return `(SELECT l.party_type,l.party_id,SUM(l.debit-l.credit) AS balance FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted'
		WHERE l.party_type IN('customer','supplier') AND l.account_id IN ` + core.PartyAccounts + " AND e.entry_date<=?" + w + " GROUP BY 1,2 HAVING SUM(l.debit-l.credit)<>0)", append([]any{s.to}, args...)
}

// partyTotals returns what each kind of party owes the shop and what the shop owes them.
func (s scope) partyTotals() (map[string]int64, error) {
	q, args := s.partySQL()
	rows, err := s.Tx.Rows("SELECT party_type,SUM(MAX(balance,0)) AS owes,SUM(MAX(-balance,0)) AS owed FROM "+q+" GROUP BY 1", args...)
	out := map[string]int64{}
	for _, r := range rows {
		out[core.S(r, "party_type")+"_owes"], out[core.S(r, "party_type")+"_owed"] = core.I(r, "owes"), core.I(r, "owed")
	}
	return out, err
}

// balance is debit minus credit of some accounts at the end of the scope.
func (s scope) balance(keys ...any) (int64, error) {
	w, args := s.branchSQL("e.branch_id")
	args = append(append([]any{s.to}, args...), keys...)
	return s.Tx.Int("SELECT SUM(l.debit-l.credit) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted' JOIN accounts a ON a.id=l.account_id WHERE e.entry_date<=?"+w+" AND a.sys_key IN("+marks(len(keys))+")", args...)
}

func marks(n int) string {
	b := make([]byte, 0, 2*n)
	for i := range n {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}
