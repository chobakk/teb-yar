package inventory

import "tebyar/internal/core"

// balances is a CTE named b(product_id, warehouse_id, qty, value): the running totals now, or the movements up to ?date=.
func balances(c *core.Ctx) (string, []any, error) {
	d := c.Q("date")
	if d == "" || d >= c.Today() && core.ValidDate(d) {
		return "b AS (SELECT product_id,warehouse_id,qty,value FROM stock_balances)", nil, nil
	}
	if !core.ValidDate(d) {
		return "", nil, core.Errf("تاریخ درست نیست.")
	}
	return "b AS (SELECT product_id,warehouse_id,SUM(qty) AS qty,SUM(value) AS value FROM stock_movements WHERE doc_date<=? GROUP BY 1,2)", []any{d}, nil
}

// stockList has one row per product, or per product and warehouse with ?split=1.
// min_stock is a limit for the whole shop (or the user's branch), so "low" looks at total_qty; "out" at the chosen warehouse.
func stockList(c *core.Ctx) (any, error) {
	b, bArgs, err := balances(c)
	if err != nil {
		return nil, err
	}
	wf, wArgs := warehouseFilter(c)
	branch, brArgs := c.BranchSQL("w.branch_id")
	pf, pArgs := productFilter(c)
	group, join, extra, kJoin := "1", "LEFT JOIN", "0 AS warehouse_id,'' AS warehouse_name", ""
	if c.Q("split") == "1" {
		group, join, extra, kJoin = "1,2", "JOIN", "s.warehouse_id,(SELECT name FROM warehouses WHERE id=s.warehouse_id) AS warehouse_name", " AND k.warehouse_id=s.warehouse_id"
	}
	q := "WITH " + b + `, s AS (SELECT b.product_id,w.id AS warehouse_id,SUM(b.qty) AS qty,SUM(b.value) AS value FROM b JOIN warehouses w ON w.id=b.warehouse_id WHERE (b.qty<>0 OR b.value<>0)` + wf + " GROUP BY " + group + `),
		t AS (SELECT b.product_id,SUM(b.qty) AS qty FROM b JOIN warehouses w ON w.id=b.warehouse_id WHERE 1` + branch + ` GROUP BY 1),
		k AS (SELECT k.product_id,w.id AS warehouse_id,SUM(CASE WHEN direction='out' THEN qty-returned_qty ELSE 0 END) AS o,SUM(CASE WHEN direction='in' THEN qty-returned_qty ELSE 0 END) AS i
			FROM consignments k JOIN warehouses w ON w.id=k.warehouse_id WHERE k.status='open'` + wf + " GROUP BY " + group + `),
		x AS (SELECT p.id AS product_id,p.code,p.name,p.model,u.name AS unit_name,COALESCE(g.name,'') AS category_name,p.min_stock,p.active,p.track_serial,p.track_expiry,` + extra + `,
			COALESCE(s.qty,0) AS qty,COALESCE(s.value,0) AS value,CASE WHEN s.qty<>0 THEN s.value*1000/s.qty ELSE 0 END AS avg_cost,COALESCE(t.qty,0) AS total_qty,
			max(p.min_stock-COALESCE(t.qty,0),0) AS shortage,COALESCE(k.o,0) AS consigned_out,COALESCE(k.i,0) AS consigned_in,
			CASE WHEN COALESCE(s.qty,0)<=0 THEN 'out' WHEN p.min_stock>0 AND COALESCE(t.qty,0)<=p.min_stock THEN 'low' ELSE 'ok' END AS state
			FROM products p JOIN units u ON u.id=p.unit_id LEFT JOIN product_categories g ON g.id=p.category_id
			` + join + ` s ON s.product_id=p.id LEFT JOIN t ON t.product_id=p.id LEFT JOIN k ON k.product_id=p.id` + kJoin + `
			WHERE p.is_service=0 AND (p.active=1 OR COALESCE(s.qty,0)<>0)` + pf + ")"
	where := map[string]string{"": "", "low": " WHERE min_stock>0 AND total_qty<=min_stock", "out": " WHERE qty<=0", "available": " WHERE qty>0"}[c.Q("state")]
	args := joinArgs(bArgs, wArgs, brArgs, wArgs, pArgs)
	sums, err := c.Tx.Row(q+" SELECT COUNT(*) AS total,SUM(qty) AS qty,SUM(value) AS value,SUM(state='low') AS low,SUM(state='out') AS \"out\",SUM(consigned_out) AS consigned_out FROM x"+where, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	order := orderBy(c, []string{"code", "name", "category_name", "qty", "value", "avg_cost", "min_stock", "shortage", "warehouse_name", "state"}, "name COLLATE FA,warehouse_id")
	rows, err := c.Tx.Rows(q+" SELECT * FROM x"+where+order+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		r["avg_cost"] = core.MulDiv(core.I(r, "value"), 1000, core.I(r, "qty"))
	}
	hideCost(c, append(rows, sums), "value", "avg_cost")
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, nil
}

// stockSummary totals the stock by ?by=warehouse, branch or category.
func stockSummary(c *core.Ctx) (any, error) {
	by := c.Q("by")
	if by == "" {
		by = "warehouse"
	}
	col, ok := map[string]string{"warehouse": "w.id AS id,w.name AS name", "branch": "br.id AS id,br.name AS name", "category": "COALESCE(g.id,0) AS id,COALESCE(g.name,'بدون دسته') AS name"}[by]
	if !ok {
		return nil, core.Errf("نوع گروه‌بندی درست نیست.")
	}
	b, bArgs, err := balances(c)
	if err != nil {
		return nil, err
	}
	wf, wArgs := warehouseFilter(c)
	pf, pArgs := productFilter(c)
	rows, err := c.Tx.Rows("WITH "+b+" SELECT "+col+`,COUNT(DISTINCT CASE WHEN b.qty<>0 THEN b.product_id END) AS items,SUM(b.qty) AS qty,SUM(b.value) AS value
		FROM b JOIN warehouses w ON w.id=b.warehouse_id JOIN branches br ON br.id=w.branch_id JOIN products p ON p.id=b.product_id LEFT JOIN product_categories g ON g.id=p.category_id
		WHERE 1`+wf+pf+" GROUP BY 1,2 ORDER BY 2", joinArgs(bArgs, wArgs, pArgs)...)
	hideCost(c, rows, "value")
	return core.M{"rows": rows, "total": len(rows)}, err
}

// inbound says on which side a movement counts in a period report: a reversal belongs to the side of what it reverses.
const inbound = "(CASE WHEN COALESCE(r.kind,m.kind) IN('revise','revalue') THEN 1 WHEN r.id IS NOT NULL THEN r.qty>0 ELSE m.qty>0 END)"

const moveFrom = ` FROM stock_movements m JOIN products p ON p.id=m.product_id JOIN units u ON u.id=p.unit_id JOIN warehouses w ON w.id=m.warehouse_id
	LEFT JOIN stock_movements r ON r.id=m.reversal_of LEFT JOIN users us ON us.id=m.user_id WHERE 1`

const moveCols = `SELECT m.id,m.doc_date,m.created_at,m.product_id,p.code,p.name,u.name AS unit_name,m.warehouse_id,w.name AS warehouse_name,m.kind,COALESCE(r.kind,m.kind) AS base_kind,
	m.qty,m.value,max(m.qty,0) AS in_qty,max(-m.qty,0) AS out_qty,max(m.value,0) AS in_value,max(-m.value,0) AS out_value,m.lot_no,m.expiry_date,m.reason,m.source_type,m.source_id,m.reversal_of,
	EXISTS(SELECT 1 FROM stock_movements z WHERE z.reversal_of=m.id) AS reversed,COALESCE(us.full_name,'') AS user_name`

func movements(c *core.Ctx) (any, error) {
	wf, wArgs := warehouseFilter(c)
	pf, pArgs := productFilter(c)
	df, dArgs, err := dateFilter(c, "m.doc_date")
	if err != nil {
		return nil, err
	}
	where, args := wf+pf+df, joinArgs(wArgs, pArgs, dArgs)
	if k := c.Q("kind"); k == "transfer" {
		where += " AND COALESCE(r.kind,m.kind) IN('transfer_in','transfer_out')"
	} else if k != "" {
		where, args = where+" AND COALESCE(r.kind,m.kind)=?", append(args, k)
	}
	sums, err := c.Tx.Row("SELECT COUNT(*) AS total,SUM(max(m.qty,0)) AS in_qty,SUM(max(-m.qty,0)) AS out_qty,SUM(max(m.value,0)) AS in_value,SUM(max(-m.value,0)) AS out_value,SUM(m.qty) AS qty,SUM(m.value) AS value"+moveFrom+where, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(moveCols+moveFrom+where+" ORDER BY m.doc_date DESC,m.id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	hideCost(c, append(rows, sums), "value", "in_value", "out_value")
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, addRefs(c, rows)
}

// kardex lists every movement of one product with a running balance. Without ?to= the closing equals the balance table.
func kardex(c *core.Ctx) (any, error) {
	id := c.QInt("product_id")
	p, err := c.Tx.Row("SELECT p.id,p.code,p.name,p.model,u.name AS unit_name,p.min_stock,p.is_service FROM products p JOIN units u ON u.id=p.unit_id WHERE p.id=?", id)
	if err == core.ErrNotFound {
		return nil, core.Errf("کالا را انتخاب کنید.")
	}
	if err != nil {
		return nil, err
	}
	wf, wArgs := warehouseFilter(c)
	df, dArgs, err := dateFilter(c, "m.doc_date")
	if err != nil {
		return nil, err
	}
	open := core.M{"qty": int64(0), "value": int64(0)}
	if from := c.Q("from"); from != "" {
		if open, err = c.Tx.Row("SELECT COALESCE(SUM(m.qty),0) AS qty,COALESCE(SUM(m.value),0) AS value FROM stock_movements m JOIN warehouses w ON w.id=m.warehouse_id WHERE m.product_id=? AND m.doc_date<?"+wf, joinArgs([]any{id, from}, wArgs)...); err != nil {
			return nil, err
		}
	}
	rows, err := c.Tx.Rows(moveCols+moveFrom+" AND m.product_id=?"+wf+df+" ORDER BY m.doc_date,m.id", joinArgs([]any{id}, wArgs, dArgs)...)
	if err != nil {
		return nil, err
	}
	qty, value := core.I(open, "qty"), core.I(open, "value")
	sums := core.M{"in_qty": int64(0), "out_qty": int64(0), "in_value": int64(0), "out_value": int64(0)}
	for _, r := range rows {
		qty, value = qty+core.I(r, "qty"), value+core.I(r, "value")
		r["balance_qty"], r["balance_value"] = qty, value
		for k := range sums {
			sums[k] = core.I(sums, k) + core.I(r, k)
		}
	}
	out := core.M{"product": p, "opening_qty": open["qty"], "opening_value": open["value"], "rows": rows, "total": len(rows), "sums": sums, "closing_qty": qty, "closing_value": value}
	hideCost(c, append(rows, sums, out), "value", "in_value", "out_value", "balance_value", "opening_value", "closing_value")
	return out, addRefs(c, rows)
}

// turnover gives opening, in, out and closing of every product for a period.
func turnover(c *core.Ctx) (any, error) {
	wf, wArgs := warehouseFilter(c)
	if wf == "" { // for the whole shop a transfer is neither in nor out
		wf = " AND COALESCE(r.kind,m.kind) NOT IN('transfer_in','transfer_out')"
	}
	pf, pArgs := productFilter(c)
	from, to := c.Q("from"), c.Q("to")
	if _, _, err := dateFilter(c, "x"); err != nil {
		return nil, err
	}
	if to == "" {
		to = c.Today()
	}
	q := `WITH x AS (SELECT p.id AS product_id,p.code,p.name,u.name AS unit_name,COALESCE(SUM(CASE WHEN m.doc_date<?1 THEN m.qty END),0) AS opening_qty,COALESCE(SUM(CASE WHEN m.doc_date<?1 THEN m.value END),0) AS opening_value,
		COALESCE(SUM(CASE WHEN m.doc_date>=?1 AND ` + inbound + ` THEN m.qty END),0) AS in_qty,COALESCE(SUM(CASE WHEN m.doc_date>=?1 AND ` + inbound + ` THEN m.value END),0) AS in_value,
		-COALESCE(SUM(CASE WHEN m.doc_date>=?1 AND NOT ` + inbound + ` THEN m.qty END),0) AS out_qty,-COALESCE(SUM(CASE WHEN m.doc_date>=?1 AND NOT ` + inbound + ` THEN m.value END),0) AS out_value,
		SUM(m.qty) AS closing_qty,SUM(m.value) AS closing_value` + moveFrom + " AND m.doc_date<=?" + wf + pf + ` GROUP BY p.id HAVING opening_qty<>0 OR in_qty<>0 OR out_qty<>0 OR in_value<>0 OR out_value<>0 OR opening_value<>0)`
	args := joinArgs([]any{from, to}, wArgs, pArgs)
	cols := []string{"opening_qty", "in_qty", "out_qty", "closing_qty", "opening_value", "in_value", "out_value", "closing_value"}
	sel := " SELECT COUNT(*) AS total"
	for _, k := range cols {
		sel += ",SUM(" + k + ") AS " + k
	}
	sums, err := c.Tx.Row(q+sel+" FROM x", args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(q+" SELECT * FROM x"+orderBy(c, append([]string{"code", "name"}, cols...), "name COLLATE FA")+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	hideCost(c, append(rows, sums), cols[4:]...)
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, err
}

// productInfo is what an entry form needs to know about a product in one warehouse.
func productInfo(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	w := c.QInt("warehouse_id")
	if w > 0 {
		b, err := c.Tx.Int("SELECT branch_id FROM warehouses WHERE id=?", w)
		if err != nil {
			return nil, err
		}
		if err := c.CheckBranch(b); err != nil {
			return nil, err
		}
	}
	out, err := c.Tx.Row("SELECT p.id AS product_id,p.code,p.name,u.name AS unit_name,p.track_serial,p.track_expiry,p.min_stock FROM products p JOIN units u ON u.id=p.unit_id WHERE p.id=?", id)
	if err != nil {
		return nil, err
	}
	wf, wArgs := warehouseFilter(c)
	for key, q := range map[string]string{
		"by_warehouse": "SELECT w.id,w.name,b.qty,b.value FROM stock_balances b JOIN warehouses w ON w.id=b.warehouse_id WHERE b.product_id=? AND b.qty<>0" + wf + " ORDER BY w.id",
		"lots": `SELECT l.lot_no,l.mfg_date,l.expiry_date,SUM(l.qty_left) AS qty FROM stock_layers l JOIN warehouses w ON w.id=l.warehouse_id WHERE l.product_id=? AND l.qty_left>0` + wf +
			" GROUP BY 1,2,3 ORDER BY l.expiry_date='',l.expiry_date,MIN(l.id)",
		"serials": "SELECT s.serial FROM product_serials s JOIN warehouses w ON w.id=s.warehouse_id WHERE s.product_id=? AND s.status='in_stock'" + wf + " ORDER BY s.serial",
	} {
		rows, err := c.Tx.Rows(q, joinArgs([]any{id}, wArgs)...)
		if err != nil {
			return nil, err
		}
		hideCost(c, rows, "value")
		out[key] = rows
	}
	units, err := c.Tx.Rows("SELECT u.name,pu.factor FROM product_units pu JOIN units u ON u.id=pu.unit_id WHERE pu.product_id=? ORDER BY pu.factor", id)
	if err != nil {
		return nil, err
	}
	out["units"] = append([]core.M{{"name": out["unit_name"], "factor": 1000}}, units...)
	var qty int64
	for _, r := range out["by_warehouse"].([]core.M) {
		qty += core.I(r, "qty")
	}
	out["qty"] = qty
	if out["consigned_out"], err = consignedOut(c, id, w, 0); err != nil {
		return nil, err
	}
	if out["unit_cost"], err = unitCost(c, id, w); err != nil {
		return nil, err
	}
	hideCost(c, []core.M{out}, "unit_cost")
	return out, nil
}
