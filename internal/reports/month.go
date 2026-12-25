package reports

import (
	"fmt"
	"sort"

	"tebyar/internal/core"
)

// offerDays: this long after a month has ended the finished month is offered.
const offerDays = 7

type yearMonth struct {
	Year  int    `json:"year"`
	Month int    `json:"month"`
	Label string `json:"label"`
}

func newYearMonth(y, m int) yearMonth {
	return yearMonth{y, m, fmt.Sprintf("%s %d", core.JalaliMonths[m], y)}
}

func (ym yearMonth) previous() yearMonth {
	if ym.Month == 1 {
		return newYearMonth(ym.Year-1, 12)
	}
	return newYearMonth(ym.Year, ym.Month-1)
}

// step is one line of the calculation from sales to profit. Amount carries its sign: the lines of a block add up to its total.
type step struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	Amount    int64  `json:"amount"`
	Previous  int64  `json:"previous"`
	LastYear  int64  `json:"last_year"`
	Total     bool   `json:"total,omitempty"`
	Rate      any    `json:"rate,omitempty"`       // share of net sales
	AccountID int64  `json:"account_id,omitempty"` // a single account inside a section
}

func monthReport(c *core.Ctx) (any, error) {
	y, m, day := core.Jalali(c.Today())
	now := newYearMonth(y, m)
	ym := now
	if c.Q("year") != "" || c.Q("month") != "" {
		qy, qm := c.QInt("year"), c.QInt("month")
		if qy < 1300 || qy > 1600 || qm < 1 || qm > 12 {
			return nil, core.Errf("ماه انتخاب‌شده درست نیست.")
		}
		ym = newYearMonth(int(qy), int(qm))
	}
	from, end := core.JalaliMonthRange(ym.Year, ym.Month)
	if from > c.Today() {
		return nil, core.Errf("%s هنوز شروع نشده است.", ym.Label)
	}
	s, err := newScope(c, from, min(end, c.Today()))
	if err != nil {
		return nil, err
	}
	s = s.in(from, min(end, c.Today()))
	out := core.M{"year": ym.Year, "month": ym.Month, "label": ym.Label, "from": s.from, "to": s.to, "running": s.to < end, "branch_id": s.branch}
	if s.branch != 0 {
		if out["branch"], err = c.Tx.Str("SELECT name FROM branches WHERE id=?", s.branch); err != nil {
			return nil, err
		}
	}
	if ym == now && day <= offerDays {
		if has, err := hasMonth(c, now.previous()); err != nil {
			return nil, err
		} else if has {
			out["offer"] = now.previous()
		}
	}
	posts, err := s.postings()
	if err != nil {
		return nil, err
	}
	// A running month is compared with the same number of days of the other months.
	days := daysBetween(s.from, s.to)
	compare := func(o yearMonth) ([]posting, core.M, error) {
		f, t := core.JalaliMonthRange(o.Year, o.Month)
		if s.to < end {
			t = min(t, core.AddDays(f, days))
		}
		ps, err := s.in(f, t).postings()
		return ps, core.M{"year": o.Year, "month": o.Month, "label": o.Label, "from": f, "to": t, "empty": len(ps) == 0}, err
	}
	prev, prevInfo, err := compare(ym.previous())
	if err != nil {
		return nil, err
	}
	last, lastInfo, err := compare(newYearMonth(ym.Year-1, ym.Month))
	if err != nil {
		return nil, err
	}
	out["previous"], out["last_year"] = prevInfo, lastInfo
	out["steps"] = steps(posts, prev, last)
	f := total(posts)
	out["figures"] = core.M{"sales": f.net(), "cost": f.cost(), "gross_profit": f.gross(), "spent": f.spent(), "income": f[secIncome], "profit": f.profit(), "margin": margin(f.profit(), f.net())}

	for key, fn := range map[string]func(scope) (any, error){"daily": daily, "products": topProducts, "customers": topCustomers, "cash": cashStory, "balances": balancesAt, "counts": counts} {
		if out[key], err = fn(s); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func hasMonth(c *core.Ctx, ym yearMonth) (bool, error) {
	from, to := core.JalaliMonthRange(ym.Year, ym.Month)
	n, err := c.Tx.Int("SELECT EXISTS(SELECT 1 FROM journal_entries e JOIN journal_lines l ON l.entry_id=e.id JOIN accounts a ON a.id=l.account_id AND a.type IN('revenue','expense') WHERE e.entry_date BETWEEN ? AND ?"+inStatement+")", from, to)
	return n == 1, err
}

// steps builds the calculation. Lines with no amount in any of the three periods are left out, except the main ones.
func steps(now, prev, last []posting) []step {
	a, b, d := total(now), total(prev), total(last)
	var out []step
	add := func(key, label string, optional bool, pick func(figures) int64) {
		s := step{Key: key, Label: label, Amount: pick(a), Previous: pick(b), LastYear: pick(d)}
		if !optional || s.Amount != 0 || s.Previous != 0 || s.LastYear != 0 {
			out = append(out, s)
		}
	}
	sum := func(key, label string, pick func(figures) int64) {
		add(key, label, false, pick)
		s := &out[len(out)-1]
		s.Total, s.Rate = true, margin(s.Amount, a.net())
	}
	section := func(k string) func(figures) int64 { return func(f figures) int64 { return f[k] } }
	// accounts lists each account of a section on its own line, largest first.
	accounts := func(sec string) {
		lines := map[int64]*step{}
		for i, ps := range [][]posting{now, prev, last} {
			for _, p := range ps {
				if p.acc.section != sec {
					continue
				}
				l := lines[p.acc.id]
				if l == nil {
					l = &step{Key: sec, Label: p.acc.name, AccountID: p.acc.id}
					lines[p.acc.id] = l
				}
				*[]*int64{&l.Amount, &l.Previous, &l.LastYear}[i] += p.amount
			}
		}
		list := make([]step, 0, len(lines))
		for _, l := range lines {
			if l.Amount != 0 || l.Previous != 0 || l.LastYear != 0 {
				list = append(list, *l)
			}
		}
		sort.Slice(list, func(i, j int) bool {
			x, y := max(list[i].Amount, -list[i].Amount), max(list[j].Amount, -list[j].Amount)
			return x > y || x == y && list[i].AccountID < list[j].AccountID
		})
		out = append(out, list...)
	}

	add(secGross, "فروش ناخالص", false, section(secGross))
	add(secDiscount, "تخفیف", false, section(secDiscount))
	add(secReturns, "مرجوعی", false, section(secReturns))
	add(secExtra, "حمل و خدمات جانبی فروش", true, section(secExtra))
	sum("net", "فروش خالص", figures.net)
	add(secCogs, "بهای تمام‌شدهٔ کالای فروخته‌شده", false, section(secCogs))
	add(secVariance, "تفاوت بهای موجودی", true, section(secVariance))
	sum("gross_profit", "سود ناخالص", figures.gross)
	accounts(secExpense)
	accounts(secLoss)
	accounts(secIncome)
	sum("profit", "سود خالص", figures.profit)
	return out
}

func daily(s scope) (any, error) {
	list := spans(s.from, s.to, "day")
	figs, err := s.figuresBy(list)
	labels, dates, sales, profit := []string{}, []string{}, []int64{}, []int64{}
	for i, d := range list {
		_, _, day := core.Jalali(d.from)
		labels, dates = append(labels, fmt.Sprint(day)), append(dates, d.from)
		sales, profit = append(sales, figs[i].net()), append(profit, figs[i].gross())
	}
	return core.M{"labels": labels, "dates": dates, "sales": sales, "profit": profit}, err
}

const topCount = 10

func topProducts(s scope) (any, error) {
	return s.salesBy(byProduct, "SUM(f.net)<>0 OR SUM(f.profit)<>0", "profit DESC,net DESC", topCount)
}

// Buyers without a name are not a customer to rank; the full report shows them.
func topCustomers(s scope) (any, error) {
	return s.salesBy(byCustomer, "SUM(f.net)>0 AND MAX(f.customer_id)>0", "net DESC", topCount)
}

func cashStory(s scope) (any, error) {
	items, err := s.flows()
	if err != nil {
		return nil, err
	}
	var in, out int64
	for _, r := range items {
		in += core.I(r, "money_in")
		out += core.I(r, "money_out")
	}
	factors, err := s.factors()
	return core.M{"in": in, "out": out, "change": in - out, "items": items, "factors": factors}, err
}

// balancesAt is what the shop has, is owed and owes at the end of the period.
func balancesAt(s scope) (any, error) {
	p, err := s.partyTotals()
	if err != nil {
		return nil, err
	}
	out := core.M{"customers_owe": p["customer_owes"], "customers_credit": p["customer_owed"], "suppliers_owed": p["supplier_owed"], "suppliers_owe": p["supplier_owes"]}
	for k, keys := range map[string][]any{"stock": {"inventory"}, "cash": {"cash"}, "bank": {"bank"}, "checks_in": {"notes_rec", "notes_collect"}, "checks_out": {"notes_pay"}} {
		n, err := s.balance(keys...)
		if err != nil {
			return nil, err
		}
		if k == "checks_out" {
			n = -n
		}
		out[k] = n
	}
	return out, nil
}

func counts(s scope) (any, error) {
	w, args := s.branchSQL("branch_id")
	args = append([]any{s.from, s.to}, args...)
	sales, err := s.Tx.Int("SELECT COUNT(*) FROM sales WHERE status='posted' AND doc_date BETWEEN ? AND ?"+w, args...)
	if err != nil {
		return nil, err
	}
	returns, err := s.Tx.Int("SELECT COUNT(*) FROM sales_returns WHERE status='posted' AND doc_date BETWEEN ? AND ?"+w, args...)
	return core.M{"sales": sales, "returns": returns}, err
}
