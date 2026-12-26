package sales

import (
	"encoding/json"

	"tebyar/internal/core"
)

const returnedSQL = "(SELECT COALESCE(SUM(ri.qty),0) FROM sales_return_items ri JOIN sales_returns r ON r.id=ri.return_id AND r.status='posted' WHERE ri.sale_item_id=i.id)"

// detail is everything a user may see of an invoice, without cost and profit: it is also the snapshot kept in the history.
func detail(c *core.Ctx, id int64) (M, error) {
	s, err := c.Tx.Row(`SELECT s.*,t.name AS customer_name,t.code AS customer_code,t.phone AS customer_phone,t.address AS customer_address,t.national_id AS customer_national_id,t.economic_code AS customer_economic_code,
		b.name AS branch_name,w.name AS warehouse_name,u.full_name AS seller_name,x.full_name AS user_name,v.paid,v.remaining
		FROM sales s JOIN v_sale_balance v ON v.sale_id=s.id LEFT JOIN customers t ON t.id=s.customer_id JOIN branches b ON b.id=s.branch_id JOIN warehouses w ON w.id=s.warehouse_id
		LEFT JOIN users u ON u.id=s.seller_id LEFT JOIN users x ON x.id=s.user_id WHERE s.id=?`, id)
	if err != nil {
		return nil, err
	}
	delete(s, "cost")
	if err := c.CheckBranch(core.I(s, "branch_id")); err != nil {
		return nil, err
	}
	if cid := core.I(s, "customer_id"); cid != 0 {
		if s["customer_balance"], err = c.PartyBalance(party(cid)); err != nil {
			return nil, err
		}
	}
	earned, redeemed, err := salePoints(c, id)
	if err != nil {
		return nil, err
	}
	s["points_earned"], s["redeem_points"] = earned, redeemed
	s["points_value"] = min(redeemed*c.SettingInt("loyalty_point_value"), core.I(s, "invoice_discount"))
	for key, q := range map[string]string{
		"items": `SELECT i.id,i.line_no,i.product_id,i.unit_id,i.unit_factor,i.unit_qty,i.qty,i.price,i.gross,i.discount,i.discount_auto,i.discount_rule_id,r.name AS discount_rule,i.invoice_discount,i.tax_rate,i.tax,i.net,i.lot_no,i.serials,i.note,
			p.name AS product_name,p.code AS product_code,p.is_service,p.track_serial,p.track_expiry,u.name AS unit_name,bu.name AS base_unit_name,` + returnedSQL + ` AS returned_qty
			FROM sale_items i JOIN products p ON p.id=i.product_id JOIN units u ON u.id=i.unit_id JOIN units bu ON bu.id=p.unit_id LEFT JOIN discount_rules r ON r.id=i.discount_rule_id WHERE i.sale_id=? ORDER BY i.line_no`,
		"payments": `SELECT r.id,r.number,r.doc_date,r.method,m.name AS method_name,r.fund_type,r.fund_id,r.amount,r.tracking_no,r.purpose,r.source_type='sale' AND r.source_id=s.id AND NOT EXISTS(SELECT 1 FROM installment_payments p WHERE p.receipt_id=r.id) AS own,
			COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.doc_type='sale' AND a.doc_id=s.id AND a.by_type='receipt' AND a.by_id=r.id),0) AS settled,
			CASE r.fund_type WHEN 'cashbox' THEN (SELECT name FROM cashboxes WHERE id=r.fund_id) WHEN 'bank' THEN (SELECT name FROM bank_accounts WHERE id=r.fund_id) END AS fund_name,
			k.id AS check_id,k.number AS check_number,k.sayad_id,k.issue_date,k.due_date,k.bank_name,k.bank_branch,k.owner_name,k.status AS check_status
			FROM sales s JOIN receipts r ON r.status='posted' AND (r.source_type='sale' AND r.source_id=s.id OR r.id IN(SELECT by_id FROM allocations a WHERE a.doc_type='sale' AND a.doc_id=s.id AND a.by_type='receipt'))
			LEFT JOIN payment_methods m ON m.key=r.method LEFT JOIN checks k ON k.id=r.check_id WHERE s.id=? ORDER BY r.id`,
		"returns":      "SELECT id,number,doc_date,total,refund,reason,status FROM sales_returns WHERE sale_id=? ORDER BY id",
		"installments": "SELECT id,seq,due_date,amount,paid,late_fee,late_fee_paid,status FROM installments WHERE sale_id=? ORDER BY seq",
	} {
		if s[key], err = c.Tx.Rows(q, id); err != nil {
			return nil, err
		}
	}
	for _, it := range s["items"].([]M) {
		it["serials"] = json.RawMessage(core.S(it, "serials"))
		it["discount_rate"] = rateOf(core.I(it, "gross"), core.I(it, "discount"), roundUnit(c))
	}
	for _, p := range s["payments"].([]M) {
		if core.S(p, "method") == "check" {
			p["check"] = M{"number": p["check_number"], "sayad_id": p["sayad_id"], "issue_date": p["issue_date"], "due_date": p["due_date"], "bank_name": p["bank_name"], "bank_branch": p["bank_branch"], "owner_name": p["owner_name"]}
		}
	}
	return s, nil
}

// rateOf finds the round percentage a discount was typed as, so that it follows a changed quantity; nil when there is none.
func rateOf(gross, discount, unit int64) any {
	if r := core.MulDiv(discount, 100, gross) * 100; discount > 0 && share(gross, r, 10000, unit) == discount {
		return r
	}
	return nil
}

func getSale(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	s, err := detail(c, id)
	if err != nil {
		return nil, err
	}
	cost, err := c.Tx.Int("SELECT cost-COALESCE((SELECT SUM(cost) FROM sales_returns WHERE sale_id=sales.id AND status='posted'),0) FROM sales WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if c.Can("products.cost") {
		s["cost"] = cost
	}
	if c.Can("reports.profit") && core.S(s, "status") == "posted" {
		back, err := c.Tx.Int("SELECT SUM(net) FROM sales_returns WHERE sale_id=? AND status='posted'", id)
		if err != nil {
			return nil, err
		}
		s["profit"] = core.I(s, "total") - core.I(s, "tax") - back - cost
	}
	if c.Can("accounting.view") {
		if s["entries"], err = c.Tx.Rows(`SELECT id,number,entry_date,description,kind,(SELECT SUM(debit) FROM journal_lines l WHERE l.entry_id=e.id) AS amount FROM journal_entries e WHERE source_type='sale' AND source_id=?1
			OR source_type='receipt' AND source_id IN(SELECT id FROM receipts WHERE source_type='sale' AND source_id=?1) OR source_type='sale_return' AND source_id IN(SELECT id FROM sales_returns WHERE sale_id=?1) ORDER BY id`, id); err != nil {
			return nil, err
		}
	}
	return s, nil
}

var sortCols = map[string]string{"number": "s.id", "doc_date": "s.doc_date", "customer_name": "t.name COLLATE FA", "total": "s.total", "paid": "v.paid", "remaining": "v.remaining", "seller_name": "u.full_name COLLATE FA", "profit": "profit"}

// orderBy reads ?sort=col&dir=asc|desc (or sort=-col) and allows only known columns.
func orderBy(c *core.Ctx, cols map[string]string, def string) string {
	key, dir := c.Q("sort"), " ASC"
	if len(key) > 0 && key[0] == '-' {
		key, dir = key[1:], " DESC"
	}
	if c.Q("dir") == "desc" || c.Q("desc") == "1" {
		dir = " DESC"
	}
	if col, ok := cols[key]; ok {
		return " ORDER BY " + col + dir + "," + def
	}
	return " ORDER BY " + def
}

func list(c *core.Ctx) (any, error) {
	where, args := c.BranchSQL("s.branch_id")
	add := func(sql string, a ...any) { where, args = where+" AND "+sql, append(args, a...) }
	switch st := c.Q("status"); st {
	case "draft", "posted", "void":
		add("s.status=?", st)
	case "all":
	default:
		add("s.status<>'draft'")
	}
	if v := c.Q("from"); v != "" {
		add("s.doc_date>=?", v)
	}
	if v := c.Q("to"); v != "" {
		add("s.doc_date<=?", v)
	}
	for k, col := range map[string]string{"customer_id": "s.customer_id", "seller_id": "s.seller_id", "branch_id": "s.branch_id", "warehouse_id": "s.warehouse_id"} {
		if v := c.QInt(k); v != 0 {
			add(col+"=?", v)
		}
	}
	if v := c.QInt("product_id"); v != 0 {
		add("s.id IN(SELECT sale_id FROM sale_items WHERE product_id=?)", v)
	}
	if v := c.QInt("min"); v != 0 {
		add("s.total>=?", v)
	}
	if v := c.QInt("max"); v != 0 {
		add("s.total<=?", v)
	}
	if c.Q("installment") == "1" {
		add("s.is_installment=1")
	}
	switch c.Q("pay") {
	case "paid":
		add("s.status='posted' AND v.remaining=0")
	case "partial":
		add("v.remaining>0 AND v.remaining<s.total")
	case "unpaid":
		add("v.remaining>0 AND v.remaining=s.total")
	case "open":
		add("v.remaining>0")
	}
	if q := c.Q("q"); q != "" {
		like, a := core.SearchLike("(s.number||' '||COALESCE(t.search,'')||' '||s.note)", q)
		where, args = where+like, append(args, a...)
	}
	from := " FROM sales s JOIN v_sale_balance v ON v.sale_id=s.id LEFT JOIN customers t ON t.id=s.customer_id LEFT JOIN users u ON u.id=s.seller_id LEFT JOIN branches b ON b.id=s.branch_id WHERE 1" + where
	profit := "CASE s.status WHEN 'posted' THEN s.total-s.tax-s.cost-COALESCE((SELECT SUM(net-cost) FROM sales_returns r WHERE r.sale_id=s.id AND r.status='posted'),0) END AS profit"
	if !c.Can("reports.profit") {
		profit = "NULL AS profit"
	}
	limit, offset := c.Page()
	order, page := "s.doc_date DESC,s.id DESC", append([]any{}, args...)
	if c.Q("q") != "" && c.Q("sort") == "" { // the invoice whose number was typed comes first
		order, page = "s.number=? COLLATE NOCASE DESC,"+order, append(page, core.Norm(c.Q("q")))
	}
	rows, err := c.Tx.Rows(`SELECT s.id,s.number,s.doc_date,s.doc_time,s.customer_id,COALESCE(t.name,'مشتری متفرقه') AS customer_name,s.total,v.paid,v.remaining,s.status,s.is_installment,s.due_date,s.note,u.full_name AS seller_name,b.name AS branch_name,
		(SELECT COALESCE(SUM(total),0) FROM sales_returns r WHERE r.sale_id=s.id AND r.status='posted') AS returned,`+profit+from+orderBy(c, sortCols, order)+" LIMIT ? OFFSET ?", append(page, limit, offset)...)
	if err != nil {
		return nil, err
	}
	total, err := c.Tx.Int("SELECT COUNT(*)"+from, args...)
	if err != nil {
		return nil, err
	}
	sums, err := c.Tx.Row(`SELECT COALESCE(SUM(total),0) AS total,COALESCE(SUM(paid),0) AS paid,COALESCE(SUM(remaining),0) AS remaining,COALESCE(SUM(returned),0) AS returned,SUM(profit) AS profit
		FROM (SELECT s.total,v.paid,v.remaining,(SELECT COALESCE(SUM(total),0) FROM sales_returns r WHERE r.sale_id=s.id AND r.status='posted') AS returned,`+profit+from+" AND (s.status='posted' OR s.status='draft' AND ?='draft'))", append(append([]any{}, args...), c.Q("status"))...)
	if !c.Can("reports.profit") {
		for _, r := range rows {
			delete(r, "profit")
		}
		delete(sums, "profit")
	}
	return M{"rows": rows, "total": total, "sums": sums}, err
}

// batches lists what can be chosen for a tracked product: batches with their expiry, and serial numbers.
// Those already on the invoice being edited count as available.
func batches(c *core.Ctx) (any, error) {
	pid, wid, sid := c.QInt("product_id"), c.QInt("warehouse_id"), c.QInt("sale_id")
	if _, err := c.WarehouseBranch(wid); err != nil {
		return nil, err
	}
	lots, err := c.Tx.Rows(`SELECT lot_no,MIN(expiry_date) AS expiry_date,SUM(qty) AS qty FROM (
		SELECT lot_no,expiry_date,qty_left AS qty FROM stock_layers WHERE product_id=?1 AND warehouse_id=?2 AND qty_left>0
		UNION ALL SELECT l.lot_no,l.expiry_date,k.qty FROM stock_movements m JOIN stock_consumptions k ON k.movement_id=m.id JOIN stock_layers l ON l.id=k.layer_id
			WHERE m.source_type='sale' AND m.source_id=?3 AND m.product_id=?1 AND m.warehouse_id=?2 AND m.kind='sale' AND NOT EXISTS(SELECT 1 FROM stock_movements r WHERE r.reversal_of=m.id))
		GROUP BY lot_no ORDER BY 2`, pid, wid, sid)
	if err != nil {
		return nil, err
	}
	serials, err := c.Tx.Rows("SELECT serial FROM product_serials WHERE product_id=? AND warehouse_id=? AND (status='in_stock' OR ?<>0 AND out_source='sale:'||?) ORDER BY serial", pid, wid, sid, sid)
	list := []string{}
	for _, r := range serials {
		list = append(list, core.S(r, "serial"))
	}
	return M{"lots": lots, "serials": list, "today": c.Today()}, err
}
