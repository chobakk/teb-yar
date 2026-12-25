package sales

import "tebyar/internal/core"

const maxAmount = 1_000_000_000_000_000 // rial; keeps every sum far from int64 overflow

// Line is one row of an invoice calculation. Rate, when set, wins over Discount.
type Line struct {
	Price, UnitQty int64 // rial per unit, thousandths of that unit
	Discount       int64
	Rate           *int64
	TaxRate        int64

	Gross, InvoiceDiscount, Net, Tax int64 // results; Net is before tax
}

// Calc is the whole arithmetic of an invoice: fill the first group, call Run, read the second.
type Calc struct {
	Lines     []Line
	Discount  int64 // on the whole invoice
	Rate      *int64
	Points    int64 // value of redeemed loyalty points, on top of Discount
	Extra     int64
	Fee       int64 // installment fee
	FeeRate   *int64
	Paid      int64 // sum of the payments made with the invoice
	Credit    int64 // customer's credit that may be used
	RoundUnit int64 // amounts derived from a rate or a fraction are rounded to this many rials

	Gross, ItemDiscount, InvoiceDiscount, Tax, Total int64
	CreditUsed, Remaining                            int64 // Remaining < 0: paid too much
}

// share returns total*part/whole rounded to a multiple of unit.
func share(total, part, whole, unit int64) int64 {
	return core.MulDiv(total, part, whole*unit) * unit
}

// Run computes the invoice. The invoice discount is spread over the lines and tax is taken on what remains.
func (k *Calc) Run() error {
	u := max(k.RoundUnit, 1)
	weights := make([]int64, len(k.Lines))
	var net int64
	k.Gross, k.ItemDiscount, k.Tax = 0, 0, 0
	for i := range k.Lines {
		l := &k.Lines[i]
		bad := func(msg string) error { return core.Errf("ردیف %d: %s", i+1, msg) }
		if l.UnitQty <= 0 {
			return bad("تعداد باید بیشتر از صفر باشد.")
		}
		if l.Price < 0 {
			return bad("قیمت نمی‌تواند منفی باشد.")
		}
		if l.Price > maxAmount/1000 || l.UnitQty > 1_000_000_000 {
			return bad("تعداد یا قیمت بیش از اندازه بزرگ است.")
		}
		l.Gross = share(l.Price, l.UnitQty, 1000, u)
		if l.Gross > maxAmount/1000 {
			return bad("مبلغ بیش از اندازه بزرگ است.")
		}
		if l.Rate != nil {
			if *l.Rate < 0 || *l.Rate > 10000 {
				return bad("درصد تخفیف باید بین ۰ تا ۱۰۰ باشد.")
			}
			l.Discount = share(l.Gross, *l.Rate, 10000, u)
		}
		if l.Discount < 0 || l.Discount > l.Gross {
			return bad("تخفیف نمی‌تواند بیشتر از مبلغ ردیف باشد.")
		}
		weights[i] = l.Gross - l.Discount
		net += weights[i]
		k.Gross += l.Gross
		k.ItemDiscount += l.Discount
	}
	if k.Rate != nil {
		if *k.Rate < 0 || *k.Rate > 10000 {
			return core.Errf("درصد تخفیف فاکتور باید بین ۰ تا ۱۰۰ باشد.")
		}
		k.Discount = share(net, *k.Rate, 10000, u)
	}
	if k.Discount < 0 || k.Points < 0 || k.Extra < 0 || k.Extra > maxAmount {
		return core.Errf("تخفیف و هزینهٔ جانبی نمی‌تواند منفی باشد.")
	}
	k.InvoiceDiscount = k.Discount + k.Points
	if k.Discount > maxAmount || k.InvoiceDiscount > net {
		return core.Errf("تخفیف فاکتور نمی‌تواند بیشتر از مبلغ کالاها باشد.")
	}
	// Whole units first, so that a discount of 5000 toman does not leave rials on single lines.
	parts := core.Distribute(k.InvoiceDiscount/u, weights)
	rest := k.InvoiceDiscount % u
	for i := range k.Lines {
		l := &k.Lines[i]
		l.InvoiceDiscount = parts[i] * u
		add := min(rest, weights[i]-l.InvoiceDiscount)
		l.InvoiceDiscount += add
		rest -= add
		l.Net = weights[i] - l.InvoiceDiscount
		l.Tax = share(l.Net, l.TaxRate, 10000, u)
		k.Tax += l.Tax
	}
	base := net - k.InvoiceDiscount + k.Tax + k.Extra
	k.CreditUsed = max(0, min(k.Credit, base-k.Paid))
	if k.FeeRate != nil {
		if *k.FeeRate < 0 || *k.FeeRate > 100000 {
			return core.Errf("درصد کارمزد اقساط درست نیست.")
		}
		k.Fee = share(max(0, base-k.Paid-k.CreditUsed), *k.FeeRate, 10000, u)
	}
	if k.Fee < 0 || k.Fee > maxAmount {
		return core.Errf("کارمزد اقساط درست نیست.")
	}
	k.Total = base + k.Fee
	k.Remaining = k.Total - k.Paid - k.CreditUsed
	return nil
}

// Installment is one row of a payment plan.
type Installment struct {
	DueDate string `json:"due_date"`
	Amount  int64  `json:"amount"`
}

// Plan splits amount into count installments, every months Jalali months apart. A day that a month
// does not have becomes the last day of that month.
func Plan(amount int64, count int, first string, months int, unit int64) ([]Installment, error) {
	if count < 1 || count > 120 {
		return nil, core.Errf("تعداد اقساط باید بین ۱ تا ۱۲۰ باشد.")
	}
	if months < 1 || months > 24 {
		return nil, core.Errf("فاصلهٔ اقساط باید بین ۱ تا ۲۴ ماه باشد.")
	}
	if !core.ValidDate(first) {
		return nil, core.Errf("تاریخ اولین قسط را وارد کنید.")
	}
	if amount < int64(count)*max(unit, 1) {
		return nil, core.Errf("مبلغ باقی‌مانده برای %d قسط کافی نیست.", count)
	}
	unit = max(unit, 1)
	weights := make([]int64, count)
	for i := range weights {
		weights[i] = 1
	}
	parts := core.Distribute(amount/unit, weights)
	y, m, d := core.Jalali(first)
	out := make([]Installment, count)
	for i := range out {
		n := y*12 + m - 1 + i*months
		yy, mm := n/12, n%12+1
		out[i] = Installment{core.JalaliToISO(yy, mm, min(d, core.JalaliMonthDays(yy, mm))), parts[i] * unit}
	}
	out[count-1].Amount += amount % unit
	return out, nil
}

func checkPlan(rows []Installment, amount int64, saleDate string) error {
	var sum int64
	prev := saleDate
	for i, r := range rows {
		if !core.ValidDate(r.DueDate) || r.DueDate < prev {
			return core.Errf("تاریخ قسط %d درست نیست. تاریخ هر قسط باید بعد از تاریخ فاکتور و قسط قبلی باشد.", i+1)
		}
		if r.Amount <= 0 || r.Amount > maxAmount {
			return core.Errf("مبلغ قسط %d باید بیشتر از صفر باشد.", i+1)
		}
		prev = r.DueDate
		sum += r.Amount
	}
	if len(rows) == 0 || len(rows) > 120 {
		return core.Errf("تعداد اقساط باید بین ۱ تا ۱۲۰ باشد.")
	}
	if sum != amount {
		return errPlanSum
	}
	return nil
}

var errPlanSum = core.Errf("جمع قسط‌ها با مبلغ باقی‌ماندهٔ فاکتور برابر نیست. مبلغ قسط‌ها را اصلاح کنید یا دوباره تقسیم کنید.")

// proportion gives this step's part of total when done of all was given out before and n is given out now.
// Added up over the steps the parts are exactly total.
func proportion(total, done, n, all, unit int64) int64 {
	upTo := func(x int64) int64 {
		if x >= all {
			return total
		}
		return share(total, x, all, max(unit, 1))
	}
	return upTo(done+n) - upTo(done)
}
