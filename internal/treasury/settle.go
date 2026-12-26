package treasury

import (
	"strings"

	"tebyar/internal/core"
)

// settlement is what a receipt or payment paid: invoices and, for receipts, installments.
type settlement struct {
	Allocs []alloc   `json:"allocations"`
	Parts  []instPay `json:"installments"`
}

type alloc struct {
	Type   string `json:"doc_type"`
	ID     int64  `json:"doc_id"`
	Amount int64  `json:"amount"`
}

type instPay struct {
	ID      int64 `json:"installment_id"`
	SaleID  int64 `json:"sale_id"`
	Amount  int64 `json:"amount"`
	LateFee int64 `json:"late_fee"`
}

func (s settlement) fee() (n int64) {
	for _, p := range s.Parts {
		n += p.LateFee
	}
	return n
}

// usedDeposit refuses changes to a deposit that an invoice has used: the entry which moved it to the party's account
// belongs to that invoice, so only the invoice can give it back.
func usedDeposit(c *core.Ctx, kind string, r core.M) error {
	if core.S(r, "purpose") != "deposit" {
		return nil
	}
	nos, err := c.Tx.Str("SELECT COALESCE(GROUP_CONCAT(n,'، '),'') FROM (SELECT DISTINCT COALESCE(s.number,p.number) AS n FROM allocations a LEFT JOIN sales s ON a.doc_type='sale' AND s.id=a.doc_id LEFT JOIN purchases p ON a.doc_type='purchase' AND p.id=a.doc_id WHERE a.by_type=? AND a.by_id=? ORDER BY a.id)", kind, r["id"])
	if err != nil || nos == "" {
		return err
	}
	return core.Errf("%s شمارهٔ %d بیعانه یا پیش‌پرداخت است و در فاکتور %s مصرف شده است. اول آن را از فاکتور بردارید (فاکتور را ویرایش یا باطل کنید) و بعد دوباره امتحان کنید.", titles[kind], core.I(r, "number"), nos)
}

// release frees the invoices and installments a document had paid and returns them, so that they can be restored.
func release(c *core.Ctx, kind string, id int64) (settlement, error) {
	var s settlement
	rows, err := c.Tx.Rows("SELECT * FROM allocations WHERE by_type=? AND by_id=? ORDER BY id", kind, id)
	if err != nil {
		return s, err
	}
	for _, r := range rows {
		s.Allocs = append(s.Allocs, alloc{core.S(r, "doc_type"), core.I(r, "doc_id"), core.I(r, "amount")})
	}
	if _, err := c.Tx.Exec("DELETE FROM allocations WHERE by_type=? AND by_id=?", kind, id); err != nil || kind != "receipt" {
		return s, err
	}
	rows, err = c.Tx.Rows("SELECT ip.*,i.sale_id FROM installment_payments ip JOIN installments i ON i.id=ip.installment_id WHERE receipt_id=? ORDER BY ip.id", id)
	if err != nil {
		return s, err
	}
	if _, err := c.Tx.Exec("DELETE FROM installment_payments WHERE receipt_id=?", id); err != nil {
		return s, err
	}
	for _, r := range rows {
		p := instPay{core.I(r, "installment_id"), core.I(r, "sale_id"), core.I(r, "amount"), core.I(r, "late_fee")}
		s.Parts = append(s.Parts, p)
		if err := recalc(c, p.ID); err != nil {
			return s, err
		}
	}
	return s, nil
}

// restore pays the same invoices and installments again, as far as amount and their open balances allow.
func restore(c *core.Ctx, kind string, id int64, s settlement, amount int64) error {
	if amount -= s.fee(); amount < 0 {
		return core.Errf("مبلغ از جریمهٔ دیرکرد ثبت‌شده کمتر است.")
	}
	cut := map[int64]int64{} // sale → part of its old settlement that is not restored
	for _, a := range s.Allocs {
		got, err := allocate(c, kind, id, a.Type, a.ID, min(a.Amount, amount))
		if err != nil {
			return err
		}
		amount -= got
		if a.Type == "sale" {
			cut[a.ID] += a.Amount - got
		}
	}
	for i := len(s.Parts) - 1; i >= 0; i-- { // the last installments lose first
		p := s.Parts[i]
		same, err := c.Tx.Int("SELECT COUNT(*) FROM installments WHERE id=? AND sale_id=?", p.ID, p.SaleID)
		if err != nil {
			return err
		}
		if same == 0 { // the invoice was edited since; its new plan is paid below
			if p.LateFee > 0 {
				return core.Errf("اقساط این فاکتور بعد از برگشت چک عوض شده است و جریمهٔ دیرکرد آن دیگر قسطی ندارد. چک را پس بدهید و دریافت تازه‌ای ثبت کنید.")
			}
			continue
		}
		less := min(p.Amount, cut[p.SaleID])
		cut[p.SaleID] -= less
		if err := payInstallment(c, id, p.ID, p.Amount-less, p.LateFee); err != nil {
			return err
		}
	}
	return linkAllocations(c, kind, id)
}

// allocate settles an invoice and tells how much of amount it took.
func allocate(c *core.Ctx, kind string, id int64, docType string, docID, amount int64) (int64, error) {
	rem, err := c.Remaining(docType, docID)
	if err != nil {
		return 0, err
	}
	amount = max(min(amount, rem), 0)
	return amount, c.Allocate(docType, docID, kind, id, amount)
}

// allocateRest settles an invoice with what is left of a document of this amount.
func allocateRest(c *core.Ctx, kind string, id int64, docType string, docID, amount int64) error {
	used, err := c.Tx.Int("SELECT SUM(amount) FROM allocations WHERE by_type=? AND by_id=?", kind, id)
	if err != nil {
		return err
	}
	fee, err := c.Tx.Int("SELECT SUM(late_fee) FROM installment_payments WHERE receipt_id=?", id)
	if err != nil {
		return err
	}
	if kind != "receipt" {
		fee = 0
	}
	got, err := allocate(c, kind, id, docType, docID, amount-used-fee)
	if err != nil || docType != "sale" {
		return err
	}
	return linkInstallments(c, id, docID, got)
}

// linkAllocations marks installments as paid when a receipt settled an installment sale.
func linkAllocations(c *core.Ctx, kind string, id int64) error {
	if kind != "receipt" {
		return nil
	}
	rows, err := c.Tx.Rows("SELECT doc_id,amount FROM allocations WHERE by_type='receipt' AND by_id=? AND doc_type='sale'", id)
	for _, r := range rows {
		if err := linkInstallments(c, id, core.I(r, "doc_id"), core.I(r, "amount")); err != nil {
			return err
		}
	}
	return err
}

// linkInstallments pays the plan with a settlement of the invoice, after what the invoice owes outside its plan (a down
// payment that bounced), so that the open installments never ask for more than the invoice does.
func linkInstallments(c *core.Ctx, receiptID, saleID, amount int64) error {
	over, err := c.Tx.Int("SELECT (SELECT SUM(amount-paid) FROM installments WHERE sale_id=?1 AND status='open')-(SELECT remaining FROM v_sale_balance WHERE sale_id=?1)", saleID)
	if err != nil {
		return err
	}
	amount = min(amount, over)
	rows, err := c.Tx.Rows("SELECT id,amount-paid AS remaining FROM installments WHERE sale_id=? AND status='open' ORDER BY due_date,seq", saleID)
	for _, r := range rows {
		a := min(amount, core.I(r, "remaining"))
		if a <= 0 {
			break
		}
		if err := payInstallment(c, receiptID, core.I(r, "id"), a, 0); err != nil {
			return err
		}
		amount -= a
	}
	return err
}

// payInstallment links a receipt to an installment; anything above its open amount is left out.
func payInstallment(c *core.Ctx, receiptID, id, amount, fee int64) error {
	open, err := c.Tx.Int("SELECT amount-paid FROM installments WHERE id=? AND status='open'", id)
	if err != nil {
		return err
	}
	if amount = max(min(amount, open), 0); amount == 0 && fee == 0 {
		return nil
	}
	if _, err := c.Tx.Insert("installment_payments", core.M{"installment_id": id, "receipt_id": receiptID, "amount": amount, "late_fee": fee}); err != nil {
		return err
	}
	return recalc(c, id)
}

// recalc derives the paid amounts and status of an installment from its payments.
func recalc(c *core.Ctx, id int64) error {
	_, err := c.Tx.Exec(`UPDATE installments SET paid=t.a, late_fee=t.f, late_fee_paid=t.f, status=CASE WHEN status='void' THEN 'void' WHEN t.a>=amount THEN 'paid' ELSE 'open' END
		FROM (SELECT COALESCE(SUM(amount),0) AS a, COALESCE(SUM(late_fee),0) AS f FROM installment_payments WHERE installment_id=?) t WHERE id=?`, id, id)
	return err
}

// postFee charges a late fee to the customer. It is part of the receipt that pays it and is reversed with it.
func postFee(c *core.Ctx, receiptID int64, date string, branch, customer, fee int64) error {
	_, err := c.Post(core.Entry{Date: date, Desc: "جریمهٔ دیرکرد قسط", SourceType: "receipt", SourceID: receiptID, BranchID: branch, Lines: feeLines(customer, fee)})
	return err
}

func feeLines(customer, fee int64) []core.Line {
	p := core.Party{Type: "customer", ID: customer}
	return []core.Line{core.Dr("ar", fee, p), core.Cr("late_fee_income", fee, p)}
}

func joinNonEmpty(sep string, parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}
