package inventory

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

const countSource = "stock_count"

// countRow loads a stock count of the user's branch and checks its status when one is wanted.
func countRow(c *core.Ctx, status string) (core.M, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	d, err := c.Tx.Row("SELECT d.*,w.name AS warehouse_name,w.branch_id,COALESCE(u.full_name,'') AS user_name FROM stock_counts d JOIN warehouses w ON w.id=d.warehouse_id LEFT JOIN users u ON u.id=d.user_id WHERE d.id=?", id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(d, "branch_id")); err != nil {
		return nil, err
	}
	if status == "open" && core.S(d, "status") != "open" {
		return nil, core.Errf("این انبارگردانی باز نیست و تغییر نمی‌کند.")
	}
	if status == "posted" && core.S(d, "status") != "posted" {
		return nil, core.Errf("این انبارگردانی ثبت نهایی نشده است.")
	}
	return d, nil
}

// countItems lists the lines. While a count is open, system_qty is the balance at the moment the line was counted and
// live_qty the balance now; the difference is counted_qty - system_qty, so goods moved in between do not disturb it.
func countItems(c *core.Ctx, d core.M, products ...int64) ([]core.M, error) {
	where, args := "", []any{d["id"]}
	if len(products) > 0 {
		where = " AND i.product_id IN(?" + strings.Repeat(",?", len(products)-1) + ")"
		for _, p := range products {
			args = append(args, p)
		}
	}
	rows, err := c.Tx.Rows("SELECT "+itemCols+`,COALESCE(g.name,'') AS category_name,COALESCE(b.qty,0) AS live_qty,COALESCE(b.value,0) AS live_value,p.purchase_price FROM stock_count_items i
		JOIN stock_counts s ON s.id=i.count_id JOIN products p ON p.id=i.product_id JOIN units u ON u.id=p.unit_id LEFT JOIN product_categories g ON g.id=p.category_id
		LEFT JOIN stock_balances b ON b.product_id=i.product_id AND b.warehouse_id=s.warehouse_id WHERE i.count_id=?`+where+" ORDER BY p.name COLLATE FA,i.id", args...)
	if err != nil {
		return nil, err
	}
	open := core.S(d, "status") == "open"
	for _, r := range rows {
		cost := core.MulDiv(core.I(r, "live_value"), 1000, core.I(r, "live_qty"))
		if cost == 0 {
			cost = core.I(r, "purchase_price")
		}
		r["diff_qty"] = nil
		if r["counted_qty"] != nil {
			r["diff_qty"] = core.I(r, "counted_qty") - core.I(r, "system_qty")
			if open {
				r["diff_value"] = core.LineAmount(cost, core.I(r, "diff_qty"))
			}
		}
		r["changed"] = open && r["counted_qty"] != nil && core.I(r, "live_qty") != core.I(r, "system_qty")
		if !open {
			delete(r, "live_qty")
		}
		delete(r, "live_value")
		delete(r, "purchase_price")
	}
	hideCost(c, rows, "diff_value")
	return rows, nil
}

func getCount(c *core.Ctx) (any, error) {
	d, err := countRow(c, "")
	if err != nil {
		return nil, err
	}
	if d["items"], err = countItems(c, d); err != nil {
		return nil, err
	}
	if core.S(d, "status") == "void" {
		d["void_reason"], err = lastReason(c, countSource, core.I(d, "id"))
	}
	return d, err
}

// freeProducts refuses products that are being counted in another open count of the same warehouse:
// both counts would correct the same difference.
func freeProducts(c *core.Ctx, countID, warehouseID int64) error {
	r, err := c.Tx.Row(`SELECT p.name,o.number FROM stock_count_items i JOIN stock_count_items x ON x.product_id=i.product_id AND x.count_id<>i.count_id
		JOIN stock_counts o ON o.id=x.count_id AND o.status='open' AND o.warehouse_id=? JOIN products p ON p.id=i.product_id WHERE i.count_id=? LIMIT 1`, warehouseID, countID)
	if err == core.ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	return core.Errf("«%s» در انبارگردانی باز شمارهٔ %d هم هست. اول آن را ثبت نهایی یا لغو کنید.", core.S(r, "name"), core.I(r, "number"))
}

func openCount(c *core.Ctx) (any, error) {
	var in struct {
		WarehouseID int64   `json:"warehouse_id"`
		Scope       string  `json:"scope"` // all, category, products
		CategoryID  int64   `json:"category_id"`
		ProductIDs  []int64 `json:"product_ids"`
		Note        string  `json:"note"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if _, err := c.WarehouseBranch(in.WarehouseID); err != nil {
		return nil, err
	}
	where, args := " AND b.product_id IS NOT NULL", []any{} // products that have ever been in this warehouse
	switch in.Scope {
	case "", "all":
	case "category":
		if in.CategoryID == 0 {
			return nil, core.Errf("دستهٔ کالا را انتخاب کنید.")
		}
		where, args = where+categoryTree, append(args, in.CategoryID)
	case "products":
		if len(in.ProductIDs) == 0 {
			return nil, core.Errf("دست‌کم یک کالا را انتخاب کنید.")
		}
		where = " AND p.id IN(?" + strings.Repeat(",?", len(in.ProductIDs)-1) + ")"
		for _, p := range in.ProductIDs {
			args = append(args, p)
		}
	default:
		return nil, core.Errf("محدودهٔ شمارش درست نیست.")
	}
	number, err := c.Next(countSource)
	if err != nil {
		return nil, err
	}
	id, err := c.Tx.Insert("stock_counts", core.M{"number": number, "doc_date": c.Today(), "warehouse_id": in.WarehouseID, "note": strings.TrimSpace(in.Note), "user_id": c.UserID(), "created_at": c.Stamp()})
	if err != nil {
		return nil, err
	}
	if _, err := c.Tx.Exec(`INSERT INTO stock_count_items(count_id,product_id,system_qty) SELECT ?,p.id,COALESCE(b.qty,0) FROM products p LEFT JOIN stock_balances b ON b.product_id=p.id AND b.warehouse_id=?
		WHERE p.is_service=0 AND (p.active=1 OR COALESCE(b.qty,0)>0)`+where, joinArgs([]any{id, in.WarehouseID}, args)...); err != nil {
		return nil, err
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM stock_count_items WHERE count_id=?", id)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, core.Errf("در این محدوده کالایی برای شمارش نیست. گزینهٔ «کالاهای انتخابی» را بزنید.")
	}
	if err := freeProducts(c, id, in.WarehouseID); err != nil {
		return nil, err
	}
	c.Audit("create", countSource, id, fmt.Sprintf("شروع انبارگردانی شمارهٔ %d با %d کالا", number, n), nil, in)
	return core.M{"id": id, "number": number, "items": n}, nil
}

// saveCount stores part of the counted quantities. Every line sent is taken as counted just now.
func saveCount(c *core.Ctx) (any, error) {
	d, err := countRow(c, "open")
	if err != nil {
		return nil, err
	}
	var in struct {
		Note  *string `json:"note"`
		Items []struct {
			ProductID int64  `json:"product_id"`
			Counted   *int64 `json:"counted_qty"`
		} `json:"items"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	id, warehouse := core.I(d, "id"), core.I(d, "warehouse_id")
	if in.Note != nil {
		if err := c.Tx.Update("stock_counts", id, core.M{"note": strings.TrimSpace(*in.Note)}); err != nil {
			return nil, err
		}
	}
	var products []int64
	before, after := core.M{}, core.M{}
	for _, it := range in.Items {
		p, err := c.Tx.Row("SELECT name,is_service FROM products WHERE id=?", it.ProductID)
		if err != nil {
			return nil, err
		}
		if core.I(p, "is_service") == 1 {
			return nil, core.Errf("«%s» خدمات است و شمارش نمی‌شود.", core.S(p, "name"))
		}
		if it.Counted != nil && *it.Counted < 0 {
			return nil, core.Errf("تعداد شمارش‌شدهٔ «%s» نمی‌تواند منفی باشد.", core.S(p, "name"))
		}
		live, _, err := c.StockBalance(it.ProductID, warehouse)
		if err != nil {
			return nil, err
		}
		old, err := c.Tx.Row("SELECT counted_qty FROM stock_count_items WHERE count_id=? AND product_id=?", id, it.ProductID)
		if err != nil && err != core.ErrNotFound {
			return nil, err
		}
		before[core.S(p, "name")], after[core.S(p, "name")] = old["counted_qty"], it.Counted
		if _, err := c.Tx.Exec("INSERT INTO stock_count_items(count_id,product_id,system_qty,counted_qty) VALUES(?,?,?,?) ON CONFLICT(count_id,product_id) DO UPDATE SET system_qty=excluded.system_qty,counted_qty=excluded.counted_qty", id, it.ProductID, live, it.Counted); err != nil {
			return nil, err
		}
		products = append(products, it.ProductID)
	}
	c.Audit("edit", countSource, id, fmt.Sprintf("نوشتن شمارش %d کالا در انبارگردانی %d", len(products), core.I(d, "number")), before, after)
	if len(products) == 0 {
		return core.M{"items": []core.M{}}, nil
	}
	if err := freeProducts(c, id, warehouse); err != nil {
		return nil, err
	}
	rows, err := countItems(c, d, products...)
	return core.M{"items": rows}, err
}

// extra completes a line whose goods need a serial or an expiry date.
type extra struct {
	ProductID int64    `json:"product_id"`
	Serials   []string `json:"serials"`
	Lot       string   `json:"lot_no"`
	Mfg       string   `json:"mfg_date"`
	Expiry    string   `json:"expiry_date"`
}

func postCount(c *core.Ctx) (any, error) {
	d, err := countRow(c, "open")
	if err != nil {
		return nil, err
	}
	var in struct {
		Date  string  `json:"doc_date"`
		Extra []extra `json:"extra"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Date == "" {
		in.Date = c.Today()
	}
	if _, err := c.CheckDate(in.Date); err != nil {
		return nil, err
	}
	branch, err := c.WarehouseBranch(core.I(d, "warehouse_id"))
	if err != nil {
		return nil, err
	}
	more := map[int64]extra{}
	for _, e := range in.Extra {
		more[e.ProductID] = e
	}
	id := core.I(d, "id")
	items, err := countItems(c, d)
	if err != nil {
		return nil, err
	}
	ver, err := version(c, countSource, id)
	if err != nil {
		return nil, err
	}
	if err := c.SaveVersion(countSource, id, ver, core.M{"document": d, "items": items}, "ثبت نهایی"); err != nil {
		return nil, err
	}
	var over, short, counted int64
	changed := []core.M{}
	for _, r := range items {
		if r["counted_qty"] == nil {
			continue
		}
		counted++
		if r["changed"] == true {
			changed = append(changed, core.M{"product_id": r["product_id"], "name": r["name"], "system_qty": r["system_qty"], "live_qty": r["live_qty"]})
		}
		value, err := postCountLine(c, d, in.Date, r, more[core.I(r, "product_id")])
		if err != nil {
			return nil, err
		}
		if value > 0 {
			over += value
		} else {
			short -= value
		}
	}
	if counted == 0 {
		return nil, core.Errf("هنوز هیچ کالایی شمرده نشده است.")
	}
	number := core.I(d, "number")
	if _, err := c.Post(core.Entry{Date: in.Date, Desc: fmt.Sprintf("کسری و اضافهٔ انبارگردانی شمارهٔ %d", number), SourceType: countSource, SourceID: id, BranchID: branch,
		Lines: []core.Line{core.Dr("inventory", over), core.Cr("stock_over", over), core.Dr("stock_short", short), core.Cr("inventory", short)}}); err != nil {
		return nil, err
	}
	c.Audit("post", countSource, id, fmt.Sprintf("ثبت نهایی انبارگردانی شمارهٔ %d", number), nil, core.M{"over": over, "short": short, "changed": changed})
	return core.M{"id": id, "counted": counted, "changed": changed}, c.Tx.Update("stock_counts", id, core.M{"status": "posted", "doc_date": in.Date, "posted_at": c.Stamp()})
}

// postCountLine books the difference found at counting time against the balance of now and returns its signed value.
func postCountLine(c *core.Ctx, d core.M, date string, r core.M, e extra) (value int64, err error) {
	live := core.I(r, "live_qty")
	diff := max(core.I(r, "diff_qty"), -live)
	m := core.StockMove{Date: date, Kind: "count", ProductID: core.I(r, "product_id"), WarehouseID: core.I(d, "warehouse_id"), Qty: abs(diff), SourceType: countSource, SourceID: core.I(d, "id"), LineID: core.I(r, "id"),
		Serials: e.Serials, Lot: strings.TrimSpace(e.Lot), Mfg: e.Mfg, Expiry: e.Expiry, Reason: "انبارگردانی"}
	switch {
	case diff > 0:
		if m.Lot == "" && m.Expiry == "" { // found goods join the newest batch of this warehouse
			l, err := c.Tx.Row("SELECT lot_no,mfg_date,expiry_date FROM stock_layers WHERE product_id=? AND warehouse_id=? ORDER BY id DESC LIMIT 1", m.ProductID, m.WarehouseID)
			if err != nil && err != core.ErrNotFound {
				return 0, err
			}
			m.Lot, m.Mfg, m.Expiry = core.S(l, "lot_no"), core.S(l, "mfg_date"), core.S(l, "expiry_date")
		}
		cost, err := unitCost(c, m.ProductID, m.WarehouseID)
		if err != nil {
			return 0, err
		}
		m.Value = core.LineAmount(cost, diff)
		value = m.Value
		if _, err := c.StockIn(m); err != nil {
			return 0, err
		}
	case diff < 0:
		_, cost, err := c.StockOut(m)
		if err != nil {
			return 0, err
		}
		value = -cost
	}
	return value, c.Tx.Update("stock_count_items", m.LineID, core.M{"system_qty": live, "counted_qty": live + diff, "diff_value": value})
}

// undoCount takes a posted count back and returns its lines as they were posted.
func undoCount(c *core.Ctx, d core.M, reason string) ([]core.M, error) {
	id := core.I(d, "id")
	items, err := countItems(c, d)
	if err != nil {
		return nil, err
	}
	ver, err := version(c, countSource, id)
	if err != nil {
		return nil, err
	}
	if err := c.SaveVersion(countSource, id, ver, core.M{"document": d, "items": items}, reason); err != nil {
		return nil, err
	}
	return items, c.ReverseDoc(countSource, id, reason, core.ReverseOpts{})
}

// reopenCount undoes the corrections and opens the count again with the same differences, so that it can be corrected.
func reopenCount(c *core.Ctx) (any, error) {
	d, err := countRow(c, "posted")
	if err != nil {
		return nil, err
	}
	reason, err := needReason(c)
	if err != nil {
		return nil, err
	}
	items, err := undoCount(c, d, reason)
	if err != nil {
		return nil, err
	}
	for _, r := range items {
		live, _, err := c.StockBalance(core.I(r, "product_id"), core.I(d, "warehouse_id"))
		if err != nil {
			return nil, err
		}
		m := core.M{"system_qty": live, "diff_value": 0}
		if r["counted_qty"] != nil {
			m["counted_qty"] = max(live+core.I(r, "diff_qty"), 0)
		}
		if err := c.Tx.Update("stock_count_items", core.I(r, "id"), m); err != nil {
			return nil, err
		}
	}
	id := core.I(d, "id")
	if err := freeProducts(c, id, core.I(d, "warehouse_id")); err != nil {
		return nil, err
	}
	c.Audit("edit", countSource, id, fmt.Sprintf("باز کردن دوبارهٔ انبارگردانی شمارهٔ %d: %s", core.I(d, "number"), reason), d, nil)
	return nil, c.Tx.Update("stock_counts", id, core.M{"status": "open", "posted_at": ""})
}

func voidCount(c *core.Ctx) (any, error) {
	d, err := countRow(c, "")
	if err != nil {
		return nil, err
	}
	reason, err := needReason(c)
	if err != nil {
		return nil, err
	}
	switch core.S(d, "status") {
	case "void":
		return nil, core.Errf("این انبارگردانی قبلاً باطل شده است.")
	default: // an open count has moved nothing yet
		if _, err := undoCount(c, d, reason); err != nil {
			return nil, err
		}
	}
	c.Audit("void", countSource, core.I(d, "id"), fmt.Sprintf("ابطال انبارگردانی شمارهٔ %d: %s", core.I(d, "number"), reason), d, nil)
	return nil, c.Tx.Update("stock_counts", core.I(d, "id"), core.M{"status": "void"})
}

func listCounts(c *core.Ctx) (any, error) {
	wf, wArgs := warehouseFilter(c)
	df, dArgs, err := dateFilter(c, "d.doc_date")
	if err != nil {
		return nil, err
	}
	where, args := wf+df, joinArgs(wArgs, dArgs)
	if s := c.Q("status"); s != "" {
		where, args = where+" AND d.status=?", append(args, s)
	}
	from := " FROM stock_counts d JOIN warehouses w ON w.id=d.warehouse_id LEFT JOIN users u ON u.id=d.user_id WHERE 1" + where
	total, err := c.Tx.Int("SELECT COUNT(*)"+from, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT d.*,w.name AS warehouse_name,COALESCE(u.full_name,'') AS user_name,(SELECT COUNT(*) FROM stock_count_items i WHERE i.count_id=d.id) AS items,
		(SELECT COUNT(*) FROM stock_count_items i WHERE i.count_id=d.id AND counted_qty IS NOT NULL) AS counted,
		(SELECT COALESCE(SUM(max(-diff_value,0)),0) FROM stock_count_items i WHERE i.count_id=d.id) AS short_value,
		(SELECT COALESCE(SUM(max(diff_value,0)),0) FROM stock_count_items i WHERE i.count_id=d.id) AS over_value`+from+" ORDER BY d.id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	hideCost(c, rows, "short_value", "over_value")
	return core.M{"rows": rows, "total": total}, err
}

// countDifferences reports the shortages and overages of posted counts.
func countDifferences(c *core.Ctx) (any, error) {
	wf, wArgs := warehouseFilter(c)
	pf, pArgs := productFilter(c)
	df, dArgs, err := dateFilter(c, "d.doc_date")
	if err != nil {
		return nil, err
	}
	where := map[string]string{"short": " AND i.counted_qty<i.system_qty", "over": " AND i.counted_qty>i.system_qty"}[c.Q("side")]
	from := ` FROM stock_count_items i JOIN stock_counts d ON d.id=i.count_id AND d.status='posted' JOIN warehouses w ON w.id=d.warehouse_id JOIN products p ON p.id=i.product_id JOIN units u ON u.id=p.unit_id
		WHERE i.counted_qty<>i.system_qty` + where + wf + pf + df
	args := joinArgs(wArgs, pArgs, dArgs)
	sums, err := c.Tx.Row("SELECT COUNT(*) AS total,SUM(max(i.system_qty-i.counted_qty,0)) AS short_qty,SUM(max(i.counted_qty-i.system_qty,0)) AS over_qty,SUM(max(-i.diff_value,0)) AS short_value,SUM(max(i.diff_value,0)) AS over_value"+from, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT i.id,d.id AS count_id,d.number,d.doc_date,w.name AS warehouse_name,i.product_id,p.code,p.name,u.name AS unit_name,i.system_qty,i.counted_qty,
		max(i.system_qty-i.counted_qty,0) AS short_qty,max(i.counted_qty-i.system_qty,0) AS over_qty,max(-i.diff_value,0) AS short_value,max(i.diff_value,0) AS over_value`+from+" ORDER BY d.id DESC,p.name COLLATE FA LIMIT ? OFFSET ?", append(args, limit, offset)...)
	hideCost(c, append(rows, sums), "short_value", "over_value")
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, err
}
