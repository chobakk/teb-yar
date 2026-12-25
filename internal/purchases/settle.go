package purchases

import (
	"tebyar/internal/core"
)

// credits lists what the shop has paid to or returned to a supplier without settling an invoice, oldest first.
// Prepayments (purpose deposit) come before ordinary overpayments.
func credits(c *core.Ctx, supplier int64) ([]M, error) {
	rows, err := c.Tx.Rows(`SELECT * FROM (
		SELECT 'payment' AS by_type,p.id AS by_id,p.number,p.doc_date,p.purpose,CASE WHEN p.source_type='purchase' THEN p.source_id END AS purchase_id,
			p.amount-COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.by_type='payment' AND a.by_id=p.id),0) AS free
			FROM payments p WHERE p.status='posted' AND p.party_type='supplier' AND p.party_id=?1 AND p.purpose IN('party','deposit')
		UNION ALL
		SELECT 'purchase_return',r.id,r.number,r.doc_date,'party',r.purchase_id,
			r.total-COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.by_type='purchase_return' AND a.by_id=r.id),0)
			-COALESCE((SELECT SUM(amount) FROM receipts x WHERE x.source_type='purchase_return' AND x.source_id=r.id AND x.status='posted'),0)
			FROM purchase_returns r WHERE r.status='posted' AND r.supplier_id=?1
		) WHERE free>0 ORDER BY purpose='deposit' DESC,doc_date,by_id`, supplier)
	if err != nil {
		return nil, err
	}
	// Money the supplier paid back outside a return has used up part of that credit.
	for _, purpose := range []string{"deposit", "party"} {
		back, err := c.Tx.Int("SELECT SUM(amount) FROM receipts WHERE status='posted' AND party_type='supplier' AND party_id=? AND purpose=? AND source_type<>'purchase_return'", supplier, purpose)
		if err != nil {
			return nil, err
		}
		for i := len(rows) - 1; i >= 0 && back > 0; i-- {
			if core.S(rows[i], "purpose") == purpose {
				n := min(back, core.I(rows[i], "free"))
				rows[i]["free"] = core.I(rows[i], "free") - n
				back -= n
			}
		}
	}
	out := []M{}
	for _, r := range rows {
		if core.I(r, "free") > 0 {
			out = append(out, r)
		}
	}
	return out, nil
}

func creditOf(c *core.Ctx) (any, error) {
	if err := c.Need("products.cost", "treasury.view"); err != nil {
		return nil, err
	}
	rows, err := credits(c, c.QInt("supplier_id"))
	var sum int64
	for _, r := range rows {
		sum += core.I(r, "free")
	}
	return M{"rows": rows, "total": sum}, err
}

// useDeposit moves amount of a prepayment from supplier_deposit to the supplier's debt (negative = back). The entry
// belongs to the payment, so cancelling the payment undoes it as well.
func useDeposit(c *core.Ctx, p M, payment, amount int64) error {
	r, err := c.Tx.Row("SELECT number,doc_date,branch_id FROM payments WHERE id=?", payment)
	if err != nil {
		return err
	}
	date := max(core.S(p, "doc_date"), core.S(r, "doc_date"))
	if _, err := c.CheckDate(date); err != nil {
		date = c.Today()
	}
	desc := "تسویهٔ خرید " + core.S(p, "number") + " از پیش‌پرداخت"
	if amount < 0 {
		desc = "برگرداندن پیش‌پرداخت از خرید " + core.S(p, "number")
	}
	sup := core.Party{Type: "supplier", ID: core.I(p, "supplier_id")}
	_, err = c.Post(core.Entry{Date: date, Desc: desc, SourceType: "payment", SourceID: payment, BranchID: core.I(p, "branch_id"), Lines: []core.Line{core.Dr("ap", amount, sup), core.Cr("supplier_deposit", amount, sup)}})
	return err
}

// applyCredit settles the purchase with up to limit of the supplier's credit; own = only this purchase's own documents.
func applyCredit(c *core.Ctx, p M, limit int64, own bool) error {
	id := core.I(p, "id")
	rows, err := credits(c, core.I(p, "supplier_id"))
	if err != nil {
		return err
	}
	for _, r := range rows {
		if own && core.I(r, "purchase_id") != id {
			continue
		}
		rem, err := c.Remaining("purchase", id)
		if err != nil {
			return err
		}
		n := min(limit, rem, core.I(r, "free"))
		if n <= 0 {
			break
		}
		if err := c.Allocate("purchase", id, core.S(r, "by_type"), core.I(r, "by_id"), n); err != nil {
			return err
		}
		if core.S(r, "purpose") == "deposit" {
			if err := useDeposit(c, p, core.I(r, "by_id"), n); err != nil {
				return err
			}
		}
		limit -= n
	}
	return nil
}

// release frees up to amount of what settled the purchase, newest first and returns last.
func release(c *core.Ctx, p M, amount int64) error {
	rows, err := c.Tx.Rows(`SELECT a.*,COALESCE(m.purpose,'') AS purpose FROM allocations a LEFT JOIN payments m ON a.by_type='payment' AND m.id=a.by_id
		WHERE a.doc_type='purchase' AND a.doc_id=? ORDER BY a.by_type='purchase_return',a.id DESC`, p["id"])
	if err != nil {
		return err
	}
	for _, r := range rows {
		n := min(amount, core.I(r, "amount"))
		if n <= 0 {
			break
		}
		if n == core.I(r, "amount") {
			_, err = c.Tx.Exec("DELETE FROM allocations WHERE id=?", r["id"])
		} else {
			err = c.Tx.Update("allocations", core.I(r, "id"), M{"amount": core.I(r, "amount") - n})
		}
		if err != nil {
			return err
		}
		if core.S(r, "purpose") == "deposit" {
			if err := useDeposit(c, p, core.I(r, "by_id"), -n); err != nil {
				return err
			}
		}
		amount -= n
	}
	return nil
}

// resettle fits the settlement to a changed total: too much becomes the supplier's credit again, and what this
// purchase's own payments and returns still have free pays the new remainder.
func resettle(c *core.Ctx, p M) error {
	rem, err := c.Remaining("purchase", core.I(p, "id"))
	if err != nil {
		return err
	}
	if rem < 0 {
		return release(c, p, -rem)
	}
	return applyCredit(c, p, rem, true)
}

// pay records payments for the purchase and settles it with them.
func pay(c *core.Ctx, p M, parts []core.PayPart, date string) error {
	if len(parts) == 0 {
		return nil
	}
	if err := c.Need("treasury.create"); err != nil {
		return err
	}
	id := core.I(p, "id")
	rem, err := c.Remaining("purchase", id)
	if err != nil {
		return err
	}
	var sum, endorsed int64
	for _, x := range parts {
		if x.EndorseID != 0 {
			endorsed += x.Amount // a customer's cheque cannot be split, so it may exceed the invoice
		} else {
			sum += x.Amount
		}
	}
	if sum > max(0, rem-endorsed) {
		return core.Errf("مبلغ پرداخت از ماندهٔ فاکتور بیشتر است. برای پیش‌پرداخت، از بخش پرداخت‌ها سند جدا ثبت کنید.")
	}
	for _, x := range parts {
		if _, err := c.CreatePayment(core.MoneyDoc{Date: date, Party: core.Party{Type: "supplier", ID: core.I(p, "supplier_id")}, Description: "خرید شمارهٔ " + core.S(p, "number"),
			SourceType: "purchase", SourceID: id, BranchID: core.I(p, "branch_id"), Part: x, AllocType: "purchase", AllocID: id}); err != nil {
			return err
		}
	}
	return nil
}

func payLater(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct {
		DocDate   string         `json:"doc_date"`
		Payments  []core.PayPart `json:"payments"`
		UseCredit int64          `json:"use_credit"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if len(in.Payments) == 0 && in.UseCredit <= 0 {
		return nil, core.Errf("مبلغ پرداخت را وارد کنید.")
	}
	p, err := load(c, id)
	if err != nil {
		return nil, err
	}
	if in.UseCredit > 0 {
		if err := applyCredit(c, p, in.UseCredit, false); err != nil {
			return nil, err
		}
	}
	if err := pay(c, p, in.Payments, in.DocDate); err != nil {
		return nil, err
	}
	rem, err := c.Remaining("purchase", id)
	if err != nil {
		return nil, err
	}
	c.Audit("pay", "purchase", id, "ثبت پرداخت برای خرید شمارهٔ "+core.S(p, "number"), nil, in)
	return M{"id": id, "remaining": rem}, nil
}

// voidOwn cancels the receipts or payments that a document created.
func voidOwn(c *core.Ctx, kind, source string, id int64, reason string) error {
	rows, err := c.Tx.Rows("SELECT id FROM "+kind+"s WHERE source_type=? AND source_id=? AND status='posted' ORDER BY id DESC", source, id)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := c.VoidMoney(kind, core.I(r, "id"), reason); err != nil {
			return err
		}
	}
	return nil
}

// movePayments books this purchase's own payments on another supplier.
func movePayments(c *core.Ctx, purchase, supplier int64) error {
	rows, err := c.Tx.Rows("SELECT * FROM payments WHERE source_type='purchase' AND source_id=? AND status='posted' ORDER BY id", purchase)
	if err != nil {
		return err
	}
	for _, r := range rows {
		part := core.PayPart{Method: core.S(r, "method"), FundType: core.S(r, "fund_type"), FundID: core.I(r, "fund_id"), Amount: core.I(r, "amount"), TrackingNo: core.S(r, "tracking_no")}
		if cid := core.I(r, "check_id"); cid != 0 {
			k, err := c.Tx.Row("SELECT * FROM checks WHERE id=?", cid)
			if err != nil {
				return err
			}
			if core.S(k, "direction") == "in" {
				part.EndorseID = cid
			} else {
				part.Check = &core.CheckInput{Number: core.S(k, "number"), SayadID: core.S(k, "sayad_id"), IssueDate: core.S(k, "issue_date"), DueDate: core.S(k, "due_date"), BankName: core.S(k, "bank_name"), BankBranch: core.S(k, "bank_branch"), OwnerName: core.S(k, "owner_name")}
			}
		}
		if err := c.UpdateMoney("payment", core.I(r, "id"), core.MoneyDoc{Date: core.S(r, "doc_date"), Party: core.Party{Type: "supplier", ID: supplier}, Purpose: core.S(r, "purpose"), Description: core.S(r, "description"), Part: part}, "تغییر تأمین‌کنندهٔ خرید"); err != nil {
			return err
		}
	}
	return nil
}
