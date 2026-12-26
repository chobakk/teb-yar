package sales

import "tebyar/internal/core"

// undone is what a posted invoice had before it was taken back.
type undone struct {
	receipts []M              // own receipts, still posted
	settled  map[string]int64 // "receipt:12" -> amount, by documents that are not its own
}

const ownReceipts = `SELECT r.*,k.number AS check_number,k.due_date AS check_due,k.sayad_id,k.issue_date,k.bank_name,k.bank_branch,k.owner_name,k.status AS check_status
	FROM receipts r LEFT JOIN checks k ON k.id=r.check_id WHERE r.source_type='sale' AND r.source_id=? AND r.status='posted'
	AND NOT EXISTS(SELECT 1 FROM installment_payments p WHERE p.receipt_id=r.id) ORDER BY r.id`

// undo takes back stock, ledger, settlements and points of a posted invoice and keeps its present state as a version.
// Receipts and installment rows are left to the caller.
func undo(c *core.Ctx, s M, reason string) (*undone, error) {
	id := core.I(s, "id")
	n, err := c.Tx.Int("SELECT number FROM sales_returns WHERE sale_id=? AND status='posted' LIMIT 1", id)
	if err != nil {
		return nil, err
	}
	if n != 0 {
		return nil, core.Errf("برای این فاکتور مرجوعی شمارهٔ %d ثبت شده است. اول آن مرجوعی را باطل کنید.", n)
	}
	if n, err = c.Tx.Int("SELECT COUNT(*) FROM installments i WHERE sale_id=? AND (paid>0 OR late_fee_paid>0 OR EXISTS(SELECT 1 FROM installment_payments p WHERE p.installment_id=i.id))", id); err != nil {
		return nil, err
	}
	if n != 0 {
		return nil, core.Errf("از اقساط این فاکتور پولی دریافت شده است. اول دریافت قسط را از بخش اقساط برگردانید.")
	}
	snap, err := detail(c, id)
	if err != nil {
		return nil, err
	}
	if err := c.SaveVersion("sale", id, core.I(s, "version"), snap, reason); err != nil {
		return nil, err
	}
	u := &undone{settled: map[string]int64{}}
	if u.receipts, err = c.Tx.Rows(ownReceipts, id); err != nil {
		return nil, err
	}
	own := map[int64]bool{}
	for _, r := range u.receipts {
		own[core.I(r, "id")] = true
	}
	rows, err := c.Tx.Rows("SELECT by_type,by_id,SUM(amount) AS amount FROM allocations WHERE doc_type='sale' AND doc_id=? GROUP BY by_type,by_id ORDER BY MIN(id)", id)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if core.S(r, "by_type") != "receipt" || !own[core.I(r, "by_id")] {
			u.settled[sourceKey(core.S(r, "by_type"), core.I(r, "by_id"))] = core.I(r, "amount")
		}
	}
	if _, err := c.Tx.Exec("DELETE FROM allocations WHERE doc_type='sale' AND doc_id=?", id); err != nil {
		return nil, err
	}
	if err := reversePoints(c, id); err != nil {
		return nil, err
	}
	return u, c.ReverseDoc("sale", id, reason, core.ReverseOpts{})
}

func sourceKey(typ string, id int64) string { return typ + ":" + core.JSONInt(id) }

// ---- customer credit ----

// credit is an unsettled receipt or return of the customer that can pay an invoice.
type credit struct {
	typ     string
	id      int64
	amount  int64
	deposit bool
}

// credits lists what the customer has to their credit, apart from this invoice's own receipts. prev holds what had
// settled this invoice before the edit: it comes first, and alone when more is false.
func credits(c *core.Ctx, customer, saleID, balance int64, prev map[string]int64, more bool) (out []credit, total int64, err error) {
	rows, err := c.Tx.Rows(`SELECT 'receipt' AS typ,r.id,r.purpose,r.doc_date,r.amount-COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.by_type='receipt' AND a.by_id=r.id),0) AS free
		FROM receipts r LEFT JOIN checks k ON k.id=r.check_id WHERE r.party_type='customer' AND r.party_id=?1 AND r.status='posted' AND r.purpose IN('party','deposit')
		AND NOT(r.source_type='sale' AND r.source_id=?2) AND COALESCE(k.status,'') NOT IN('bounced','void') AND NOT EXISTS(SELECT 1 FROM installment_payments p WHERE p.receipt_id=r.id)
		UNION ALL SELECT 'sale_return',r.id,'',r.doc_date,r.total-r.refund-COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.by_type='sale_return' AND a.by_id=r.id),0)
		FROM sales_returns r WHERE r.customer_id=?1 AND r.status='posted' ORDER BY doc_date,id`, customer, saleID)
	if err != nil {
		return nil, 0, err
	}
	var first, later []credit
	var prevSum, sum int64
	for _, r := range rows {
		free := core.I(r, "free")
		if free <= 0 {
			continue
		}
		x := credit{core.S(r, "typ"), core.I(r, "id"), free, core.S(r, "purpose") == "deposit"}
		sum += free
		if was := min(prev[sourceKey(x.typ, x.id)], free); was > 0 {
			prevSum += was
			y := x
			y.amount = was
			first = append(first, y)
			x.amount -= was
		}
		if x.amount > 0 {
			later = append(later, x)
		}
	}
	if !more {
		return first, prevSum, nil
	}
	// Money that was already paid back to the customer without naming a receipt is no credit any more.
	open, err := c.Tx.Int("SELECT SUM(b.remaining) FROM sales s JOIN v_sale_balance b ON b.sale_id=s.id WHERE s.customer_id=? AND s.status='posted' AND s.id<>?", customer, saleID)
	if err != nil {
		return nil, 0, err
	}
	return append(first, later...), max(prevSum, min(sum, open-balance)), nil
}

// useCredits settles the invoice with the given credits, at most amount. Deposits are moved to the customer's account
// by an entry of the invoice itself, so that it is reversed together with the invoice.
func (d *doc) useCredits(amount int64) error {
	var deposits int64
	for _, x := range d.credits {
		n := min(x.amount, amount)
		if n <= 0 {
			break
		}
		if err := d.c.Allocate("sale", d.id, x.typ, x.id, n); err != nil {
			return err
		}
		amount -= n
		if x.deposit {
			deposits += n
		}
	}
	p := party(d.in.CustomerID)
	_, err := d.c.Post(core.Entry{Date: d.in.DocDate, Desc: "تسویهٔ " + d.title() + " از پیش‌دریافت", SourceType: "sale", SourceID: d.id, BranchID: d.branch,
		Lines: []core.Line{core.Dr("customer_deposit", deposits, p), core.Cr("ar", deposits, p)}})
	return err
}

// ---- loyalty points ----
// Rows of source sale are earned points and rows of source sale_redeem are used ones; both follow the invoice.
// Rows of source sale_return give back the share of a return.

func addPoints(c *core.Ctx, customer, points int64, reason, source string, id int64) error {
	if points == 0 || customer == 0 {
		return nil
	}
	if _, err := c.Tx.Insert("loyalty_points", M{"customer_id": customer, "points": points, "reason": reason, "source_type": source, "source_id": id, "at": c.Stamp()}); err != nil {
		return err
	}
	_, err := c.Tx.Exec("UPDATE customers SET points=points+? WHERE id=?", points, customer)
	return err
}

func reversePoints(c *core.Ctx, saleID int64) error {
	rows, err := c.Tx.Rows("SELECT customer_id,source_type,SUM(points) AS points FROM loyalty_points WHERE source_type IN('sale','sale_redeem') AND source_id=? GROUP BY 1,2", saleID)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if err := addPoints(c, core.I(r, "customer_id"), -core.I(r, "points"), "برگشت امتیاز فاکتور", core.S(r, "source_type"), saleID); err != nil {
			return err
		}
	}
	return nil
}

func salePoints(c *core.Ctx, saleID int64) (earned, redeemed int64, err error) {
	if earned, err = c.Tx.Int("SELECT SUM(points) FROM loyalty_points WHERE source_type='sale' AND source_id=?", saleID); err == nil {
		redeemed, err = c.Tx.Int("SELECT -SUM(points) FROM loyalty_points WHERE source_type='sale_redeem' AND source_id=?", saleID)
	}
	return
}
