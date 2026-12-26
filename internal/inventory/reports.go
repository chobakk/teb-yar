package inventory

import (
	"sort"
	"time"

	"tebyar/internal/core"
)

func daysBetween(from, to string) int64 {
	a, _ := time.Parse("2006-01-02", from)
	b, _ := time.Parse("2006-01-02", to)
	return int64(b.Sub(a).Hours() / 24)
}

// stagnant lists goods that have been in stock and unsold for at least N days, with the money locked in them.
func stagnant(c *core.Ctx) (any, error) {
	n, err := days(c, "days", c.SettingInt("stagnant_days"))
	if err != nil {
		return nil, err
	}
	cutoff := core.AddDays(c.Today(), -int(n))
	wf, wArgs := warehouseFilter(c)
	sf, sArgs := c.BranchSQL("s.branch_id")
	pf, pArgs := productFilter(c)
	rows, err := c.Tx.Rows(`WITH x AS (SELECT p.id AS product_id,p.code,p.name,u.name AS unit_name,COALESCE(g.name,'') AS category_name,SUM(b.qty) AS qty,SUM(b.value) AS value,
		COALESCE((SELECT MAX(s.doc_date) FROM sale_items si JOIN sales s ON s.id=si.sale_id AND s.status='posted' WHERE si.product_id=p.id`+sf+`),'') AS last_sale,
		COALESCE((SELECT MIN(l.doc_date) FROM stock_layers l JOIN warehouses w ON w.id=l.warehouse_id WHERE l.product_id=p.id AND l.qty_left>0`+wf+`),'') AS in_since
		FROM products p JOIN units u ON u.id=p.unit_id LEFT JOIN product_categories g ON g.id=p.category_id JOIN stock_balances b ON b.product_id=p.id AND b.qty>0 JOIN warehouses w ON w.id=b.warehouse_id
		WHERE 1`+wf+pf+` GROUP BY p.id) SELECT * FROM x WHERE last_sale<=? AND in_since<=? ORDER BY value DESC,name COLLATE FA`, joinArgs(sArgs, wArgs, wArgs, pArgs, []any{cutoff, cutoff})...)
	if err != nil {
		return nil, err
	}
	sums := core.M{"value": int64(0)}
	for _, r := range rows {
		r["idle_days"] = daysBetween(max(core.S(r, "last_sale"), core.S(r, "in_since")), c.Today())
		if core.S(r, "last_sale") != "" {
			r["idle_days"] = daysBetween(core.S(r, "last_sale"), c.Today())
		}
		sums["value"] = core.I(sums, "value") + core.I(r, "value")
	}
	hideCost(c, append(rows, sums), "value")
	return core.M{"rows": rows, "total": len(rows), "sums": sums, "days": n}, nil
}

// expiry lists batches in stock that have expired or expire within N days.
func expiry(c *core.Ctx) (any, error) {
	n, err := days(c, "days", c.SettingInt("alert_expiry_days"))
	if err != nil {
		return nil, err
	}
	wf, wArgs := warehouseFilter(c)
	pf, pArgs := productFilter(c)
	today := c.Today()
	until := core.AddDays(today, int(n))
	if c.Q("state") == "expired" {
		until = core.AddDays(today, -1)
	}
	rows, err := c.Tx.Rows(`SELECT p.id AS product_id,p.code,p.name,u.name AS unit_name,w.id AS warehouse_id,w.name AS warehouse_name,l.lot_no,MIN(l.mfg_date) AS mfg_date,l.expiry_date,SUM(l.qty_left) AS qty,
		b.qty AS stock_qty,b.value AS stock_value FROM stock_layers l JOIN products p ON p.id=l.product_id JOIN units u ON u.id=p.unit_id JOIN warehouses w ON w.id=l.warehouse_id
		JOIN stock_balances b ON b.product_id=l.product_id AND b.warehouse_id=l.warehouse_id
		WHERE l.qty_left>0 AND l.expiry_date<>'' AND l.expiry_date<=?`+wf+pf+" GROUP BY p.id,w.id,l.lot_no,l.expiry_date ORDER BY l.expiry_date,p.name COLLATE FA", joinArgs([]any{until}, wArgs, pArgs)...)
	if err != nil {
		return nil, err
	}
	var expired int64
	sums := core.M{"value": int64(0)}
	for _, r := range rows {
		r["value"] = core.MulDiv(core.I(r, "stock_value"), core.I(r, "qty"), core.I(r, "stock_qty"))
		delete(r, "stock_value")
		delete(r, "stock_qty")
		r["days_left"] = daysBetween(today, core.S(r, "expiry_date"))
		r["state"] = "soon"
		if core.S(r, "expiry_date") < today {
			r["state"] = "expired"
			expired++
		}
		sums["value"] = core.I(sums, "value") + core.I(r, "value")
	}
	hideCost(c, append(rows, sums), "value")
	return core.M{"rows": rows, "total": len(rows), "sums": sums, "expired": expired, "days": n}, nil
}

// reorder suggests what to buy: sales of the next ?cover= days at the pace of the last ?days= days, plus the minimum
// stock, less what is in stock and on order, rounded up to whole units.
func reorder(c *core.Ctx) (any, error) {
	n, err := days(c, "days", 30)
	if err != nil {
		return nil, err
	}
	cover, err := days(c, "cover", 30)
	if err != nil {
		return nil, err
	}
	wf, wArgs := warehouseFilter(c)
	pf, pArgs := productFilter(c)
	if s := c.QInt("supplier_id"); s > 0 {
		pf, pArgs = pf+" AND pu.supplier_id=?", append(pArgs, s)
	}
	since := core.AddDays(c.Today(), -int(n))
	rows, err := c.Tx.Rows(`SELECT p.id AS product_id,p.code,p.name,u.name AS unit_name,p.min_stock,
		(SELECT COALESCE(SUM(b.qty),0) FROM stock_balances b JOIN warehouses w ON w.id=b.warehouse_id WHERE b.product_id=p.id`+wf+`) AS qty,
		(SELECT COALESCE(SUM(si.qty),0) FROM sale_items si JOIN sales s ON s.id=si.sale_id JOIN warehouses w ON w.id=s.warehouse_id WHERE si.product_id=p.id AND s.status='posted' AND s.doc_date>?`+wf+`)
		-(SELECT COALESCE(SUM(ri.qty),0) FROM sales_return_items ri JOIN sales_returns s ON s.id=ri.return_id JOIN warehouses w ON w.id=s.warehouse_id WHERE ri.product_id=p.id AND s.status='posted' AND s.doc_date>?`+wf+`) AS sold,
		(SELECT COALESCE(SUM(max(oi.qty-oi.received_qty,0)),0) FROM purchase_order_items oi JOIN purchase_orders o ON o.id=oi.order_id WHERE oi.product_id=p.id AND o.status IN('open','partial')) AS on_order,
		pu.supplier_id AS last_supplier_id,COALESCE(su.name,'') AS last_supplier,pu.doc_date AS last_purchase_date,pi.price AS last_price,pi.unit_factor
		FROM products p JOIN units u ON u.id=p.unit_id
		LEFT JOIN purchase_items pi ON pi.id=(SELECT x.id FROM purchase_items x JOIN purchases y ON y.id=x.purchase_id AND y.status='posted' WHERE x.product_id=p.id ORDER BY y.doc_date DESC,x.id DESC LIMIT 1)
		LEFT JOIN purchases pu ON pu.id=pi.purchase_id LEFT JOIN suppliers su ON su.id=pu.supplier_id
		WHERE p.active=1 AND p.is_service=0`+pf+" ORDER BY p.name COLLATE FA", joinArgs(wArgs, []any{since}, wArgs, []any{since}, wArgs, pArgs)...)
	if err != nil {
		return nil, err
	}
	list := []core.M{}
	for _, r := range rows {
		sold, qty := max(core.I(r, "sold"), 0), core.I(r, "qty")
		need := core.MulDiv(sold, cover, n) + core.I(r, "min_stock") - qty - core.I(r, "on_order")
		suggest := (max(need, 0) + 999) / 1000 * 1000
		if suggest == 0 && c.Q("all") != "1" {
			continue
		}
		r["sold"], r["daily_sales"], r["suggest_qty"], r["days_of_cover"] = sold, core.MulDiv(sold, 1, n), suggest, nil
		if sold > 0 {
			r["days_of_cover"] = core.MulDiv(qty, n, sold)
		}
		if r["last_price"] != nil {
			r["last_price"] = core.MulDiv(core.I(r, "last_price"), 1000, core.I(r, "unit_factor"))
		} else if r["last_price"], err = c.Tx.Int("SELECT purchase_price FROM products WHERE id=?", r["product_id"]); err != nil {
			return nil, err
		}
		delete(r, "unit_factor")
		r["value"] = core.LineAmount(core.I(r, "last_price"), suggest)
		list = append(list, r)
	}
	sort.SliceStable(list, func(i, j int) bool { return urgency(list[i]) < urgency(list[j]) })
	hideCost(c, list, "last_price", "value")
	return core.M{"rows": list, "total": len(list), "days": n, "cover": cover}, nil
}

// urgency sorts by days of cover; goods without recent sales come last.
func urgency(r core.M) int64 {
	if r["days_of_cover"] == nil {
		return 1 << 40
	}
	return core.I(r, "days_of_cover")
}

// serials finds serial numbers and tells the whole story of each: bought from, moved, sold to.
func serials(c *core.Ctx) (any, error) {
	q := core.Norm(c.Q("q"))
	if len([]rune(q)) < 2 {
		return nil, core.Errf("دست‌کم دو نویسه از شمارهٔ سریال را بنویسید.")
	}
	where, args := core.SearchLike("s.serial", q)
	if s, a := c.BranchSQL("w2.branch_id"); s != "" {
		where += " AND EXISTS(SELECT 1 FROM serial_moves sm JOIN stock_movements m ON m.id=sm.movement_id JOIN warehouses w2 ON w2.id=m.warehouse_id WHERE sm.serial_id=s.id" + s + ")"
		args = append(args, a...)
	}
	rows, err := c.Tx.Rows(`SELECT s.id,s.serial,s.status,s.product_id,p.code,p.name,CASE WHEN s.status='in_stock' THEN w.name ELSE '' END AS warehouse_name FROM product_serials s JOIN products p ON p.id=s.product_id
		LEFT JOIN warehouses w ON w.id=s.warehouse_id WHERE 1`+where+" ORDER BY s.serial LIMIT 50", args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		moves, err := c.Tx.Rows(`SELECT m.id,m.doc_date,m.kind,m.qty>0 AS incoming,m.source_type,m.source_id,w.name AS warehouse_name,EXISTS(SELECT 1 FROM stock_movements z WHERE z.reversal_of=m.id) AS reversed
			FROM serial_moves sm JOIN stock_movements m ON m.id=sm.movement_id JOIN warehouses w ON w.id=m.warehouse_id WHERE sm.serial_id=? ORDER BY m.id`, r["id"])
		if err != nil {
			return nil, err
		}
		if err := addRefs(c, moves); err != nil {
			return nil, err
		}
		r["moves"] = moves
		for _, m := range moves { // the last valid purchase and, when it is out, the last valid sale
			if core.I(m, "reversed") == 1 {
				continue
			}
			switch core.S(m, "kind") {
			case "purchase":
				r["purchase"] = m
			case "sale":
				if core.S(r, "status") == "out" {
					r["sale"] = m
				}
			}
		}
	}
	return core.M{"rows": rows, "total": len(rows)}, nil
}
