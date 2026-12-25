package purchases

import (
	"encoding/json"
	"slices"

	"tebyar/internal/core"
)

// filter collects WHERE conditions.
type filter struct {
	sql  string
	args []any
}

func (f *filter) add(cond string, args ...any) {
	f.sql += " AND " + cond
	f.args = append(f.args, args...)
}

// common adds the conditions every list shares; the document has alias d and the supplier s.
func (f *filter) common(c *core.Ctx, searchable string) {
	if v := c.Q("from"); v != "" {
		f.add("d.doc_date>=?", v)
	}
	if v := c.Q("to"); v != "" {
		f.add("d.doc_date<=?", v)
	}
	if v := c.QInt("supplier_id"); v != 0 {
		f.add("d.supplier_id=?", v)
	}
	w, args := core.SearchLike("("+searchable+"||' '||s.search)", c.Q("q"))
	f.sql += w
	f.args = append(f.args, args...)
}

func (f *filter) branch(c *core.Ctx) {
	b, args := c.BranchSQL("d.branch_id")
	f.sql += b
	f.args = append(f.args, args...)
	if v := c.QInt("branch_id"); v != 0 {
		f.add("d.branch_id=?", v)
	}
}

func orderBy(c *core.Ctx, allowed map[string]string, def string) string {
	s := c.Q("sort")
	col, ok := allowed[s]
	if !ok || slices.Contains(moneyKeys, s) && !c.Can("products.cost") { // the order would tell what hideCosts removes
		return def
	}
	if c.Q("dir") == "desc" {
		return col + " DESC,d.id DESC"
	}
	return col + ",d.id"
}

// page runs a list: rows, total count and sums.
func page(c *core.Ctx, cols, from string, f filter, sums, order string) (M, error) {
	limit, offset := c.Page()
	rows, err := c.Tx.Rows("SELECT "+cols+" FROM "+from+" WHERE 1"+f.sql+" ORDER BY "+order+" LIMIT ? OFFSET ?", append(slices.Clone(f.args), limit, offset)...)
	if err != nil {
		return nil, err
	}
	s, err := c.Tx.Row("SELECT COUNT(*) AS n,"+sums+" FROM "+from+" WHERE 1"+f.sql, f.args...)
	if err != nil {
		return nil, err
	}
	n := s["n"]
	delete(s, "n")
	return M{"rows": rows, "total": n, "sums": s}, nil
}

var moneyKeys = []string{"gross", "item_discount", "discount", "invoice_discount", "tax", "freight", "other_cost", "total", "paid", "remaining", "net", "extra_cost", "value", "price", "cost", "refund", "unit_cost", "balance", "settled"}

// hideCosts removes amounts for users who may not see purchase prices.
func hideCosts(c *core.Ctx, rows ...M) {
	if c.Can("products.cost") {
		return
	}
	for _, r := range rows {
		for _, k := range moneyKeys {
			delete(r, k)
		}
	}
}

func hidePage(c *core.Ctx, p M) M {
	hideCosts(c, p["rows"].([]M)...)
	hideCosts(c, p["sums"].(M))
	return p
}

func list(c *core.Ctx) (any, error) {
	var f filter
	f.common(c, "d.number||' '||d.supplier_invoice_no")
	f.branch(c)
	if v := c.QInt("warehouse_id"); v != 0 {
		f.add("d.warehouse_id=?", v)
	}
	if v := c.Q("status"); v == "posted" || v == "void" {
		f.add("d.status=?", v)
	}
	switch c.Q("state") {
	case "paid":
		f.add("d.status='posted' AND b.remaining=0")
	case "partial":
		f.add("b.remaining>0 AND b.paid>0")
	case "unpaid":
		f.add("b.remaining>0 AND b.paid=0")
	case "overdue":
		f.add("b.remaining>0 AND d.due_date<?", c.Today())
	}
	p, err := page(c, `d.id,d.number,d.supplier_invoice_no,d.doc_date,d.due_date,d.supplier_id,s.name AS supplier_name,d.order_id,d.branch_id,r.name AS branch_name,w.name AS warehouse_name,d.gross,d.item_discount,d.invoice_discount,d.tax,d.freight,d.other_cost,d.total,
		CASE WHEN d.status='posted' THEN b.paid ELSE 0 END AS paid,b.remaining,d.status,d.note,d.version,
		(SELECT COUNT(*) FROM purchase_items i WHERE i.purchase_id=d.id) AS item_count,EXISTS(SELECT 1 FROM purchase_returns x WHERE x.purchase_id=d.id AND x.status='posted') AS has_return`,
		"purchases d JOIN suppliers s ON s.id=d.supplier_id JOIN v_purchase_balance b ON b.purchase_id=d.id JOIN branches r ON r.id=d.branch_id JOIN warehouses w ON w.id=d.warehouse_id", f,
		"COALESCE(SUM(CASE WHEN d.status='posted' THEN d.total END),0) AS total,COALESCE(SUM(CASE WHEN d.status='posted' THEN b.paid END),0) AS paid,COALESCE(SUM(b.remaining),0) AS remaining",
		orderBy(c, map[string]string{"doc_date": "d.doc_date", "number": "d.id", "supplier_name": "s.name COLLATE FA", "total": "d.total", "remaining": "b.remaining", "due_date": "d.due_date"}, "d.doc_date DESC,d.id DESC"))
	if err != nil {
		return nil, err
	}
	return hidePage(c, p), nil
}

// journalOf lists the ledger entries of some documents.
func journalOf(c *core.Ctx, where string, args ...any) ([]M, error) {
	if !c.Can("accounting.view") {
		return []M{}, nil
	}
	return c.Tx.Rows("SELECT id,number,entry_date,description,kind,reversed_by FROM journal_entries WHERE "+where+" ORDER BY id", args...)
}

func decodeSerials(rows []M) {
	for _, r := range rows {
		r["serials"] = json.RawMessage(core.S(r, "serials"))
	}
}

func detail(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	p, err := c.Tx.Row(`SELECT p.*,s.name AS supplier_name,s.phone AS supplier_phone,s.address AS supplier_address,s.economic_code AS supplier_economic_code,s.national_id AS supplier_national_id,s.payment_days,
		w.name AS warehouse_name,r.name AS branch_name,o.number AS order_number,u.full_name AS user_name,b.remaining FROM purchases p JOIN suppliers s ON s.id=p.supplier_id JOIN warehouses w ON w.id=p.warehouse_id
		JOIN branches r ON r.id=p.branch_id JOIN v_purchase_balance b ON b.purchase_id=p.id LEFT JOIN purchase_orders o ON o.id=p.order_id LEFT JOIN users u ON u.id=p.user_id WHERE p.id=?`, id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(p, "branch_id")); err != nil {
		return nil, err
	}
	items, err := c.Tx.Rows(`SELECT i.*,x.name AS product_name,x.code AS product_code,x.unit_id AS base_unit_id,x.track_serial,x.track_expiry,x.is_service,x.sale_price,u.name AS unit_name,bu.name AS base_unit_name,`+returnedSQL+` AS returned_qty,
		(SELECT COALESCE(SUM(l.qty_left),0) FROM stock_movements m JOIN stock_layers l ON l.movement_id=m.id WHERE m.source_type='purchase' AND m.source_id=i.purchase_id AND m.line_id=i.id) AS left_qty
		FROM purchase_items i JOIN products x ON x.id=i.product_id JOIN units u ON u.id=i.unit_id JOIN units bu ON bu.id=x.unit_id WHERE i.purchase_id=? ORDER BY i.line_no`, id)
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		if core.I(i, "track_serial") == 1 {
			in := []string{}
			for _, s := range parseSerials(i) {
				if n, err := c.Tx.Int("SELECT COUNT(*) FROM product_serials WHERE product_id=? AND serial=? AND status='in_stock'", i["product_id"], s); err != nil {
					return nil, err
				} else if n > 0 {
					in = append(in, s)
				}
			}
			i["serials_in_stock"] = in
		}
		if i["units"], err = productUnits(c, core.I(i, "product_id")); err != nil {
			return nil, err
		}
	}
	decodeSerials(items)
	returns, err := c.Tx.Rows("SELECT r.id,r.number,r.doc_date,r.net,r.tax,r.total,r.reason,r.status FROM purchase_returns r WHERE r.purchase_id=? ORDER BY r.id", id)
	if err != nil {
		return nil, err
	}
	p["payments"] = []M{}
	if c.Can("products.cost") {
		if p["payments"], err = c.Tx.Rows(`SELECT m.id,m.number,m.doc_date,m.amount,m.method,k.name AS method_name,m.fund_type,m.fund_id,COALESCE(b.name,a.name,'') AS fund_name,m.tracking_no,m.purpose,m.status,m.source_type='purchase' AND m.source_id=?1 AS own,
			COALESCE((SELECT SUM(amount) FROM allocations x WHERE x.by_type='payment' AND x.by_id=m.id AND x.doc_type='purchase' AND x.doc_id=?1),0) AS settled,
			m.check_id,ch.number AS check_number,ch.due_date AS check_due_date,ch.status AS check_status,ch.direction AS check_direction
			FROM payments m JOIN payment_methods k ON k.key=m.method LEFT JOIN checks ch ON ch.id=m.check_id LEFT JOIN cashboxes b ON m.fund_type='cashbox' AND b.id=m.fund_id LEFT JOIN bank_accounts a ON m.fund_type='bank' AND a.id=m.fund_id
			WHERE m.source_type='purchase' AND m.source_id=?1 OR m.id IN(SELECT by_id FROM allocations WHERE by_type='payment' AND doc_type='purchase' AND doc_id=?1) ORDER BY m.id`, id); err != nil {
			return nil, err
		}
	}
	p["paid"], err = c.Tx.Int("SELECT SUM(amount) FROM allocations WHERE doc_type='purchase' AND doc_id=? AND by_type='payment'", id)
	if err != nil {
		return nil, err
	}
	if p["journal"], err = journalOf(c, "source_type='purchase' AND source_id=?", id); err != nil {
		return nil, err
	}
	hideCosts(c, p)
	hideCosts(c, items...)
	hideCosts(c, returns...)
	p["items"], p["returns"] = items, returns
	return p, nil
}

func productUnits(c *core.Ctx, product int64) ([]M, error) {
	return c.Tx.Rows(`SELECT x.unit_id,u.name,1000 AS factor FROM products x JOIN units u ON u.id=x.unit_id WHERE x.id=?1
		UNION ALL SELECT * FROM (SELECT pu.unit_id,u.name,pu.factor FROM product_units pu JOIN units u ON u.id=pu.unit_id WHERE pu.product_id=?1 ORDER BY pu.factor)`, product)
}

// comparePrices shows what each supplier charged for a product, per base unit and before tax.
func comparePrices(c *core.Ctx) (any, error) {
	if err := c.Need("products.cost"); err != nil {
		return nil, err
	}
	product := c.QInt("product_id")
	b, bargs := c.BranchSQL("d.branch_id")
	from := " FROM purchase_items i JOIN purchases d ON d.id=i.purchase_id AND d.status='posted' JOIN suppliers s ON s.id=d.supplier_id WHERE i.product_id=? AND i.net>0" + b
	args := append([]any{product}, bargs...)
	lines, err := c.Tx.Rows("SELECT d.id,d.number,d.doc_date,d.supplier_id,s.name AS supplier_name,s.phone,i.qty,i.net"+from+" ORDER BY d.doc_date DESC,d.id DESC,i.line_no DESC", args...)
	if err != nil {
		return nil, err
	}
	bySupplier := map[int64]M{}
	suppliers := []M{}
	for _, l := range lines {
		price := core.MulDiv(core.I(l, "net"), 1000, core.I(l, "qty"))
		l["price"] = price
		s := bySupplier[core.I(l, "supplier_id")]
		if s == nil {
			s = M{"supplier_id": l["supplier_id"], "supplier_name": l["supplier_name"], "phone": l["phone"], "last_price": price, "last_date": l["doc_date"], "last_id": l["id"], "lowest_price": price, "lowest_date": l["doc_date"], "times": int64(0), "qty": int64(0), "net": int64(0)}
			bySupplier[core.I(l, "supplier_id")] = s
			suppliers = append(suppliers, s)
		}
		if price < core.I(s, "lowest_price") {
			s["lowest_price"], s["lowest_date"] = price, l["doc_date"]
		}
		s["times"], s["qty"], s["net"] = core.I(s, "times")+1, core.I(s, "qty")+core.I(l, "qty"), core.I(s, "net")+core.I(l, "net")
	}
	for _, s := range suppliers {
		s["average_price"] = core.MulDiv(core.I(s, "net"), 1000, core.I(s, "qty"))
	}
	slices.SortStableFunc(suppliers, func(a, b M) int { return int(core.I(a, "last_price") - core.I(b, "last_price")) })
	return M{"suppliers": suppliers, "lines": lines[:min(len(lines), 100)]}, nil
}

// dues lists unpaid purchases by due date and adds them up per supplier.
func dues(c *core.Ctx) (any, error) {
	if err := c.Need("products.cost", "treasury.view"); err != nil {
		return nil, err
	}
	b, args := c.BranchSQL("d.branch_id")
	rows, err := c.Tx.Rows(`SELECT d.id,d.number,d.supplier_invoice_no,d.doc_date,d.due_date,d.supplier_id,s.name AS supplier_name,s.phone,d.total,v.paid,v.remaining,CAST(julianday(?)-julianday(d.due_date) AS INTEGER) AS days_late
		FROM purchases d JOIN suppliers s ON s.id=d.supplier_id JOIN v_purchase_balance v ON v.purchase_id=d.id WHERE v.remaining>0`+b+" ORDER BY d.due_date,d.id", append([]any{c.Today()}, args...)...)
	if err != nil {
		return nil, err
	}
	bySupplier := map[int64]M{}
	suppliers := []M{}
	var total, late int64
	for _, r := range rows {
		s := bySupplier[core.I(r, "supplier_id")]
		if s == nil {
			bal, err := c.PartyBalance(core.Party{Type: "supplier", ID: core.I(r, "supplier_id")})
			if err != nil {
				return nil, err
			}
			s = M{"supplier_id": r["supplier_id"], "supplier_name": r["supplier_name"], "phone": r["phone"], "next_due": r["due_date"], "count": int64(0), "remaining": int64(0), "overdue": int64(0), "balance": bal}
			bySupplier[core.I(r, "supplier_id")] = s
			suppliers = append(suppliers, s)
		}
		n := core.I(r, "remaining")
		s["count"], s["remaining"] = core.I(s, "count")+1, core.I(s, "remaining")+n
		total += n
		if core.I(r, "days_late") > 0 {
			s["overdue"] = core.I(s, "overdue") + n
			late += n
		}
	}
	return M{"rows": rows, "suppliers": suppliers, "sums": M{"remaining": total, "overdue": late}}, nil
}

func listReturns(c *core.Ctx) (any, error) {
	var f filter
	f.common(c, "d.number||' '||p.number||' '||d.reason")
	f.branch(c)
	if v := c.QInt("purchase_id"); v != 0 {
		f.add("d.purchase_id=?", v)
	}
	if v := c.Q("status"); v == "posted" || v == "void" {
		f.add("d.status=?", v)
	}
	p, err := page(c, `d.id,d.number,d.doc_date,d.purchase_id,p.number AS purchase_number,d.supplier_id,s.name AS supplier_name,w.name AS warehouse_name,d.net,d.tax,d.total,d.refund,d.reason,d.status`,
		"purchase_returns d JOIN purchases p ON p.id=d.purchase_id JOIN suppliers s ON s.id=d.supplier_id JOIN warehouses w ON w.id=d.warehouse_id", f,
		"COALESCE(SUM(CASE WHEN d.status='posted' THEN d.net END),0) AS net,COALESCE(SUM(CASE WHEN d.status='posted' THEN d.tax END),0) AS tax,COALESCE(SUM(CASE WHEN d.status='posted' THEN d.total END),0) AS total",
		orderBy(c, map[string]string{"doc_date": "d.doc_date", "number": "d.number", "supplier_name": "s.name COLLATE FA", "total": "d.total"}, "d.doc_date DESC,d.id DESC"))
	if err != nil {
		return nil, err
	}
	return hidePage(c, p), nil
}

func detailReturn(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	r, err := c.Tx.Row(`SELECT r.*,p.number AS purchase_number,p.doc_date AS purchase_date,p.supplier_invoice_no,s.name AS supplier_name,s.phone AS supplier_phone,s.address AS supplier_address,w.name AS warehouse_name,u.full_name AS user_name,
		COALESCE((SELECT SUM(amount) FROM allocations a WHERE a.by_type='purchase_return' AND a.by_id=r.id),0) AS settled
		FROM purchase_returns r JOIN purchases p ON p.id=r.purchase_id JOIN suppliers s ON s.id=r.supplier_id JOIN warehouses w ON w.id=r.warehouse_id LEFT JOIN users u ON u.id=r.user_id WHERE r.id=?`, id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(r, "branch_id")); err != nil {
		return nil, err
	}
	items, err := c.Tx.Rows(`SELECT i.*,x.name AS product_name,x.code AS product_code,x.is_service,x.track_serial,u.name AS unit_name FROM purchase_return_items i JOIN products x ON x.id=i.product_id JOIN units u ON u.id=x.unit_id WHERE i.return_id=? ORDER BY i.id`, id)
	if err != nil {
		return nil, err
	}
	decodeSerials(items)
	r["receipts"] = []M{}
	if c.Can("products.cost") {
		if r["receipts"], err = c.Tx.Rows(`SELECT m.id,m.number,m.doc_date,m.amount,m.method,k.name AS method_name,m.fund_type,m.fund_id,m.tracking_no,m.status,COALESCE(b.name,a.name,'') AS fund_name,ch.number AS check_number,ch.due_date AS check_due_date,ch.bank_name AS check_bank_name,ch.bank_branch AS check_bank_branch,ch.owner_name AS check_owner_name,ch.sayad_id AS check_sayad_id FROM receipts m JOIN payment_methods k ON k.key=m.method LEFT JOIN checks ch ON ch.id=m.check_id
			LEFT JOIN cashboxes b ON m.fund_type='cashbox' AND b.id=m.fund_id LEFT JOIN bank_accounts a ON m.fund_type='bank' AND a.id=m.fund_id WHERE m.source_type='purchase_return' AND m.source_id=? ORDER BY m.id`, id); err != nil {
			return nil, err
		}
	}
	if r["journal"], err = journalOf(c, "source_type='purchase_return' AND source_id=?", id); err != nil {
		return nil, err
	}
	hideCosts(c, r)
	hideCosts(c, items...)
	r["items"] = items
	return r, nil
}

func listOrders(c *core.Ctx) (any, error) {
	var f filter
	f.common(c, "d.number||' '||d.note")
	switch v := c.Q("status"); v {
	case "open", "partial", "received", "cancelled":
		f.add("d.status=?", v)
	case "pending":
		f.add("d.status IN('open','partial')")
	case "overdue":
		f.add("d.status IN('open','partial') AND d.expected_date<>'' AND d.expected_date<?", c.Today())
	}
	p, err := page(c, `d.id,d.number,d.doc_date,d.expected_date,d.supplier_id,s.name AS supplier_name,s.phone,d.status,d.note,d.total,
		d.status IN('open','partial') AND d.expected_date<>'' AND d.expected_date<'`+c.Today()+`' AS overdue,
		(SELECT COUNT(*) FROM purchase_order_items i WHERE i.order_id=d.id) AS item_count,
		(SELECT CASE WHEN SUM(qty)=0 THEN 0 ELSE SUM(MIN(received_qty,qty))*10000/SUM(qty) END FROM purchase_order_items i WHERE i.order_id=d.id) AS progress`,
		"purchase_orders d JOIN suppliers s ON s.id=d.supplier_id", f, "COALESCE(SUM(CASE WHEN d.status<>'cancelled' THEN d.total END),0) AS total",
		orderBy(c, map[string]string{"doc_date": "d.doc_date", "number": "d.number", "supplier_name": "s.name COLLATE FA", "total": "d.total", "expected_date": "d.expected_date"}, "d.doc_date DESC,d.id DESC"))
	if err != nil {
		return nil, err
	}
	return hidePage(c, p), nil
}

func detailOrder(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	o, err := c.Tx.Row(`SELECT o.*,s.name AS supplier_name,s.phone AS supplier_phone,s.address AS supplier_address,s.payment_days,u.full_name AS user_name,
		o.status IN('open','partial') AND o.expected_date<>'' AND o.expected_date<? AS overdue FROM purchase_orders o JOIN suppliers s ON s.id=o.supplier_id LEFT JOIN users u ON u.id=o.user_id WHERE o.id=?`, c.Today(), id)
	if err != nil {
		return nil, err
	}
	items, err := c.Tx.Rows(`SELECT i.*,MAX(i.qty-i.received_qty,0) AS left_qty,x.name AS product_name,x.code AS product_code,x.unit_id,u.name AS unit_name,x.is_service,x.track_serial,x.track_expiry,x.tax_rate,x.sale_price,
		(SELECT COALESCE(SUM(qty),0) FROM stock_balances b WHERE b.product_id=i.product_id) AS stock FROM purchase_order_items i JOIN products x ON x.id=i.product_id JOIN units u ON u.id=x.unit_id WHERE i.order_id=? ORDER BY i.id`, id)
	if err != nil {
		return nil, err
	}
	for _, i := range items {
		if i["units"], err = productUnits(c, core.I(i, "product_id")); err != nil {
			return nil, err
		}
	}
	b, args := c.BranchSQL("branch_id")
	purchases, err := c.Tx.Rows("SELECT id,number,doc_date,total,status FROM purchases WHERE order_id=?"+b+" ORDER BY id", append([]any{id}, args...)...)
	if err != nil {
		return nil, err
	}
	hideCosts(c, o)
	hideCosts(c, items...)
	hideCosts(c, purchases...)
	o["items"], o["purchases"] = items, purchases
	return o, nil
}
