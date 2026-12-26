package treasury

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"tebyar/internal/core"
)

func registerInstallments(a *core.App) {
	a.Handle("GET /api/installments", "installments.view", listInstallments)
	a.Handle("GET /api/installments/summary", "installments.view", installmentSummary)
	a.Handle("GET /api/installments/sale/{id}", "installments.view", saleInstallments)
	a.Handle("POST /api/installments/pay", "installments.view", payInstallments)
	a.Handle("POST /api/installments/payments/{id}/void", "treasury.edit", func(c *core.Ctx) (any, error) { return voidMoney(c, "receipt") })
}

const instFrom = "installments i JOIN sales s ON s.id=i.sale_id AND s.status='posted' JOIN customers k ON k.id=i.customer_id"

// fee_from is the day from which the late fee counts: the due date, or the last payment when that came later.
const instCols = `i.*,i.amount-i.paid AS remaining,s.number AS sale_number,s.branch_id,k.name AS customer_name,k.phone,
	(SELECT COUNT(*) FROM installments n WHERE n.sale_id=i.sale_id) AS of_count,
	max(i.due_date,COALESCE((SELECT MAX(r.doc_date) FROM installment_payments ip JOIN receipts r ON r.id=ip.receipt_id WHERE ip.installment_id=i.id),'')) AS fee_from`

func instWhere(c *core.Ctx) *where {
	w := &where{}
	w.add("i.status<>'void'")
	w.raw(c.BranchSQL("s.branch_id"))
	return w
}

func listInstallments(c *core.Ctx) (any, error) {
	w := instWhere(c)
	today := c.Today()
	switch c.Q("status") {
	case "", "open":
		w.add("i.status='open'")
	case "overdue":
		w.add("i.status='open' AND i.due_date<?", today)
	case "today":
		w.add("i.status='open' AND i.due_date=?", today)
	case "upcoming":
		w.add("i.status='open' AND i.due_date>?", today)
	case "paid":
		w.add("i.status='paid'")
	}
	w.dates(c, "i.due_date")
	w.eq(c, "customer_id", "i.customer_id", "sale_id", "i.sale_id")
	if q := c.Q("q"); q != "" {
		l, args := core.SearchLike("k.search", q)
		w.add("(1"+l+" OR s.number=?)", append(args, core.Norm(q))...)
	}
	r, err := list(c, instCols, instFrom, w, "COALESCE(SUM(i.amount),0) AS amount,COALESCE(SUM(i.paid),0) AS paid,COALESCE(SUM(i.amount-i.paid),0) AS remaining", "i.due_date,i.sale_id,i.seq",
		map[string]string{"due_date": "i.due_date", "amount": "i.amount", "remaining": "i.amount-i.paid", "customer_name": "k.name"})
	if err == nil {
		addLate(c, r["rows"].([]core.M))
	}
	return r, err
}

// addLate fills in days_late and the suggested late fee as of today.
func addLate(c *core.Ctx, rows []core.M) {
	rate := c.SettingInt("late_fee_rate")
	for _, r := range rows {
		r["days_late"], r["suggested_fee"] = int64(0), int64(0)
		if core.S(r, "status") == "open" && core.S(r, "due_date") < c.Today() {
			r["days_late"] = days(core.S(r, "due_date"), c.Today())
			r["suggested_fee"] = lateFee(core.I(r, "remaining"), rate, days(core.S(r, "fee_from"), c.Today()))
		}
	}
}

// lateFee is rate basis points per day on the unpaid amount.
func lateFee(amount, rate, days int64) int64 {
	return core.MulDiv(amount, max(rate, 0)*max(days, 0), 10000)
}

func days(from, to string) int64 {
	a, _ := time.Parse("2006-01-02", from)
	b, _ := time.Parse("2006-01-02", to)
	return int64(b.Sub(a).Hours() / 24)
}

func installmentSummary(c *core.Ctx) (any, error) {
	w := instWhere(c)
	soon := c.SettingInt("alert_installment_days")
	r, err := c.Tx.Row(`SELECT COALESCE(SUM(i.due_date<?1),0) AS overdue_n,COALESCE(SUM(CASE WHEN i.due_date<?1 THEN i.amount-i.paid END),0) AS overdue,
		COALESCE(SUM(i.due_date=?1),0) AS today_n,COALESCE(SUM(CASE WHEN i.due_date=?1 THEN i.amount-i.paid END),0) AS today,
		COALESCE(SUM(i.due_date>?1 AND i.due_date<=?2),0) AS soon_n,COALESCE(SUM(CASE WHEN i.due_date>?1 AND i.due_date<=?2 THEN i.amount-i.paid END),0) AS soon,
		COUNT(*) AS n,COALESCE(SUM(i.amount-i.paid),0) AS remaining FROM `+instFrom+" WHERE i.status='open'"+w.sql.String(), append([]any{c.Today(), core.AddDays(c.Today(), int(soon))}, w.args...)...)
	if err == nil {
		r["soon_days"], r["late_fee_rate"] = soon, c.SettingInt("late_fee_rate")
	}
	return r, err
}

// saleInstallments is the full schedule of one invoice with its payments.
func saleInstallments(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	w := instWhere(c)
	w.add("i.sale_id=?", id)
	rows, err := c.Tx.Rows("SELECT "+instCols+" FROM "+instFrom+" WHERE 1"+w.sql.String()+" ORDER BY i.seq", w.args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, core.ErrNotFound
	}
	addLate(c, rows)
	pays, err := c.Tx.Rows("SELECT ip.receipt_id,ip.amount,ip.late_fee,i.seq,r.number,r.doc_date,r.method,m.name AS method_name,ch.status AS check_status FROM installment_payments ip JOIN installments i ON i.id=ip.installment_id JOIN receipts r ON r.id=ip.receipt_id JOIN payment_methods m ON m.key=r.method LEFT JOIN checks ch ON ch.id=r.check_id WHERE i.sale_id=? ORDER BY r.doc_date,ip.id", id)
	if err != nil {
		return nil, err
	}
	sale, err := c.Tx.Row("SELECT s.id,s.number,s.doc_date,s.total,b.remaining FROM sales s JOIN v_sale_balance b ON b.sale_id=s.id WHERE s.id=?", id)
	return core.M{"sale": sale, "rows": rows, "payments": pays, "late_fee_rate": c.SettingInt("late_fee_rate")}, err
}

type payItem struct {
	ID      int64 `json:"id"`
	Amount  int64 `json:"amount"`
	LateFee int64 `json:"late_fee"`
	row     core.M
}

// payInstallments takes one payment (in one or more methods) for one or more installments of a customer.
func payInstallments(c *core.Ctx) (any, error) {
	var in struct {
		DocDate     string         `json:"doc_date"`
		Description string         `json:"description"`
		Items       []*payItem     `json:"items"`
		Parts       []core.PayPart `json:"parts"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	due, err := loadItems(c, in.Items)
	if err != nil {
		return nil, err
	}
	for _, p := range in.Parts {
		due -= p.Amount
	}
	if len(in.Parts) == 0 || due != 0 {
		return nil, core.Errf("جمع مبلغ‌های دریافتی باید برابر جمع اقساط و جریمه باشد.")
	}
	first := in.Items[0].row
	d := core.MoneyDoc{Date: in.DocDate, Party: core.Party{Type: "customer", ID: core.I(first, "customer_id")}, BranchID: core.I(first, "branch_id"), Description: joinNonEmpty(" - ", itemsTitle(in.Items), strings.TrimSpace(in.Description))}
	ids := []int64{}
	for _, p := range in.Parts {
		if err := checkPart(c, &p, 0); err != nil {
			return nil, err
		}
		d.Part = p
		id, err := c.CreateReceipt(d)
		if err != nil {
			return nil, err
		}
		if err := spread(c, id, d, in.Items); err != nil {
			return nil, err
		}
		if err := auditMoney(c, "create", "receipt", id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return core.M{"id": ids[0], "ids": ids}, nil
}

// loadItems checks the chosen installments and returns what they cost together.
func loadItems(c *core.Ctx, items []*payItem) (total int64, err error) {
	if len(items) == 0 {
		return 0, core.Errf("قسطی انتخاب نشده است.")
	}
	seen := map[int64]bool{}
	for _, it := range items {
		if it == nil {
			return 0, core.Errf("قسط انتخاب‌شده درست نیست.")
		}
		if it.row, err = c.Tx.Row("SELECT "+instCols+" FROM "+instFrom+" WHERE i.id=?", it.ID); err != nil {
			return 0, err
		}
		if err := c.CheckBranch(core.I(it.row, "branch_id")); err != nil {
			return 0, err
		}
		first := items[0].row
		switch {
		case seen[it.ID]:
			return 0, core.Errf("یک قسط دو بار انتخاب شده است.")
		case core.S(it.row, "status") != "open":
			return 0, core.Errf("قسط %d فاکتور %s قبلاً تسویه شده است.", core.I(it.row, "seq"), core.S(it.row, "sale_number"))
		case it.Amount < 0 || it.LateFee < 0 || it.Amount+it.LateFee == 0:
			return 0, core.Errf("مبلغ قسط درست نیست.")
		case it.Amount > core.I(it.row, "remaining"):
			return 0, core.Errf("مبلغ از ماندهٔ قسط %d بیشتر است. باقی را روی قسط بعد ثبت کنید.", core.I(it.row, "seq"))
		case core.I(it.row, "customer_id") != core.I(first, "customer_id") || core.I(it.row, "branch_id") != core.I(first, "branch_id"):
			return 0, core.Errf("در هر دریافت فقط اقساط یک مشتری ثبت می‌شود.")
		}
		seen[it.ID] = true
		total += it.Amount + it.LateFee
	}
	return total, nil
}

func itemsTitle(items []*payItem) string {
	var sales []string
	seqs := map[string][]string{}
	for _, it := range items {
		n := core.S(it.row, "sale_number")
		if !slices.Contains(sales, n) {
			sales = append(sales, n)
		}
		seqs[n] = append(seqs[n], fmt.Sprint(core.I(it.row, "seq")))
	}
	for i, n := range sales {
		sales[i] = "قسط " + strings.Join(seqs[n], " و ") + " فاکتور " + n
	}
	return strings.Join(sales, "، ")
}

// spread gives a receipt's money to the installments that are not covered yet and charges their late fees.
func spread(c *core.Ctx, receiptID int64, d core.MoneyDoc, items []*payItem) error {
	left, fees := d.Part.Amount, int64(0)
	for _, it := range items {
		amount := min(left, it.Amount)
		left -= amount
		fee := min(left, it.LateFee)
		left -= fee
		if amount+fee == 0 {
			continue
		}
		it.Amount -= amount
		it.LateFee -= fee
		fees += fee
		if _, err := allocate(c, "receipt", receiptID, "sale", core.I(it.row, "sale_id"), amount); err != nil {
			return err
		}
		if err := payInstallment(c, receiptID, it.ID, amount, fee); err != nil {
			return err
		}
	}
	return postFee(c, receiptID, d.Date, d.BranchID, d.Party.ID, fees)
}
