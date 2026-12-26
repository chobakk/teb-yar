package parties

import (
	"strings"

	"tebyar/internal/core"
)

// detail is the record itself plus everything the page of one customer or supplier shows. Lists the user may not see are null.
// Document lists and their totals follow the user's branch; the balance is one for the whole shop.
func (k kind) detail(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	out, err := k.row(c, id)
	if err != nil {
		return nil, err
	}
	out["national_id_problem"] = nationalIDProblem(core.S(out, "national_id"))
	if c.Can(k.doc() + "s.view") {
		if err := k.addInvoices(c, id, out); err != nil {
			return nil, err
		}
	}
	if c.Can("treasury.view") {
		w, args := c.BranchSQL("m.branch_id")
		both := append([]any{string(k), id}, args...)
		const cols = ` AS direction,m.id,m.number,m.doc_date,m.amount,m.method,pm.name AS method_name,m.purpose,m.tracking_no,m.description,m.status,m.created_at`
		if out["money"], err = c.Tx.Rows("SELECT 'receipt'"+cols+" FROM receipts m JOIN payment_methods pm ON pm.key=m.method WHERE m.party_type=? AND m.party_id=?"+w+
			" UNION ALL SELECT 'payment'"+cols+" FROM payments m JOIN payment_methods pm ON pm.key=m.method WHERE m.party_type=? AND m.party_id=?"+w+" ORDER BY doc_date DESC,created_at DESC", append(both, both...)...); err != nil {
			return nil, err
		}
	}
	if c.Can("checks.view") {
		w, args := " WHERE party_type=? AND party_id=?", []any{string(k), id}
		if k == "supplier" {
			w, args = w+" OR endorsed_to=?", append(args, id)
		}
		if out["checks"], err = c.Tx.Rows(checkCols+w+" ORDER BY due_date DESC,id DESC", args...); err != nil {
			return nil, err
		}
	}
	if k == "customer" {
		if c.Can("installments.view") {
			if out["installments"], err = c.Tx.Rows(installmentCols+" ORDER BY i.due_date,i.id", id); err != nil {
				return nil, err
			}
		}
		if out["points_history"], err = c.Tx.Rows("SELECT id,points,reason,source_type,source_id,at FROM loyalty_points WHERE customer_id=? ORDER BY id DESC", id); err != nil {
			return nil, err
		}
	}
	if out["adjustments"], err = adjustmentsOf(c, k, id); err != nil {
		return nil, err
	}
	out["notes"], err = c.Tx.Rows("SELECT n.id,n.note,n.created_at,COALESCE(u.full_name,'سیستم') AS username FROM party_notes n LEFT JOIN users u ON u.id=n.user_id WHERE n.party_type=? AND n.party_id=? ORDER BY n.id DESC", string(k), id)
	return out, err
}

func (k kind) addInvoices(c *Ctx, id int64, out M) error {
	doc, col := k.doc(), string(k)+"_id"
	returns := k.pick("sales_returns", "purchase_returns")
	bs, ba := c.BranchSQL("d.branch_id")
	args := append([]any{id}, ba...)
	// next_due and overdue: for an instalment sale from its open instalments (and what is unpaid outside them), otherwise
	// from the invoice itself.
	due := ",COALESCE(NULLIF(d.due_date,''),d.doc_date) AS next_due,CASE WHEN COALESCE(NULLIF(d.due_date,''),d.doc_date)<@today THEN b.remaining ELSE 0 END AS overdue"
	if k == "customer" {
		due = `,COALESCE((SELECT MIN(i.due_date) FROM installments i WHERE i.sale_id=d.id AND i.status='open'),NULLIF(d.due_date,''),d.doc_date) AS next_due,
			COALESCE((SELECT SUM(i.amount-i.paid) FROM installments i WHERE i.sale_id=d.id AND i.status='open' AND i.due_date<@today),0)
			+CASE WHEN COALESCE(NULLIF(d.due_date,''),d.doc_date)<@today THEN b.remaining-` + planned + ` ELSE 0 END AS overdue`
	}
	due = strings.ReplaceAll(due, "@today", "'"+c.Today()+"'")
	rows, err := c.Tx.Rows("SELECT d.id,d.number,d.doc_date,d.due_date,d.total,d.status,d.note"+k.pick(",d.is_installment", ",d.supplier_invoice_no")+",b.paid,b.remaining"+due+" FROM "+doc+"s d JOIN v_"+doc+"_balance b ON b."+doc+"_id=d.id WHERE d."+col+"=?"+bs+" ORDER BY d.doc_date DESC,d.id DESC", args...)
	if err != nil {
		return err
	}
	open, last := []M{}, M(nil)
	var total, count, openTotal, overdue int64
	for _, r := range rows {
		if core.S(r, "status") != "posted" {
			continue
		}
		if last == nil {
			last = r
		}
		total += core.I(r, "total")
		count++
		if rem := core.I(r, "remaining"); rem > 0 {
			open = append(open, r)
			openTotal += rem
			overdue += core.I(r, "overdue")
		}
	}
	returned, err := c.Tx.Rows("SELECT d.id,d.number,d.doc_date,d.total,d.status,d.reason FROM "+returns+" d WHERE d."+col+"=?"+bs+" ORDER BY d.doc_date DESC,d.id DESC", args...)
	if err != nil {
		return err
	}
	var returnTotal int64
	for _, r := range returned {
		if core.S(r, "status") == "posted" {
			returnTotal += core.I(r, "total")
		}
	}
	// Money that really changed hands: a voided receipt or a bounced cheque takes its amount back out.
	es, ea := c.BranchSQL("e.branch_id")
	paid, err := c.Tx.Int("SELECT SUM(l.credit-l.debit) FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id AND e.status='posted' WHERE l.party_type=? AND l.party_id=? AND l.account_id IN "+core.PartyAccounts+
		" AND e.source_type IN('receipt','payment','check_event')"+es, append([]any{string(k), id}, ea...)...)
	if err != nil {
		return err
	}
	if k == "supplier" {
		paid = -paid
	}
	items, itemRef := doc+"_items", doc+"_item_id"
	returnItems := k.pick("sales_return_items", "purchase_return_items")
	top, err := c.Tx.Rows(`SELECT p.id,p.code,p.name,u.name AS unit_name,SUM(i.qty-COALESCE(r.qty,0)) AS qty,SUM(i.net-COALESCE(r.net,0)) AS amount,COUNT(DISTINCT d.id) AS times,MAX(d.doc_date) AS last_date
		FROM `+items+` i JOIN `+doc+`s d ON d.id=i.`+doc+`_id AND d.status='posted' JOIN products p ON p.id=i.product_id JOIN units u ON u.id=p.unit_id
		LEFT JOIN (SELECT x.`+itemRef+` AS item,SUM(x.qty) AS qty,SUM(x.net) AS net FROM `+returnItems+` x JOIN `+returns+` h ON h.id=x.return_id AND h.status='posted' GROUP BY 1) r ON r.item=i.id
		WHERE d.`+col+`=?`+bs+` GROUP BY p.id HAVING SUM(i.qty-COALESCE(r.qty,0))>0 ORDER BY amount DESC,p.id LIMIT 20`, args...)
	if err != nil {
		return err
	}
	if k == "supplier" && !c.Can("products.cost") { // amount and quantity together are the purchase price
		for _, r := range top {
			delete(r, "amount")
		}
	}
	out["invoices"], out["open_invoices"], out["returns"], out["top_products"], out["last_invoice"] = rows, open, returned, top, last
	out["totals"] = M{"count": count, "total": total, "returned": returnTotal, "net": total - returnTotal, "paid": paid, "open": openTotal, "overdue": overdue}
	return nil
}
