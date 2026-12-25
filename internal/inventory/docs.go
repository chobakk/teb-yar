package inventory

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

const docSource = "stock_document"

type docInput struct {
	Kind        string `json:"kind"`
	Date        string `json:"doc_date"`
	WarehouseID int64  `json:"warehouse_id"`
	Reason      string `json:"reason"`
	Note        string `json:"note"`
	EditReason  string `json:"edit_reason"`
	Version     int64  `json:"version"`
	Items       []item `json:"items"`
}

// out tells whether a line of this kind takes goods out of stock.
func out(kind string, qty int64) bool { return kind == "issue" || kind == "waste" || qty < 0 }

func abs(n int64) int64 { return max(n, -n) }

func (in *docInput) check(c *core.Ctx) (branch int64, err error) {
	title := docTitles[in.Kind]
	if title == "" {
		return 0, core.Errf("نوع سند انبار درست نیست.")
	}
	if _, err := c.CheckDate(in.Date); err != nil {
		return 0, err
	}
	if branch, err = c.WarehouseBranch(in.WarehouseID); err != nil {
		return 0, err
	}
	in.Reason, in.Note = strings.TrimSpace(in.Reason), strings.TrimSpace(in.Note)
	if in.Reason == "" && in.Kind != "opening" && in.Kind != "receipt" {
		return 0, core.Errf("دلیل «%s» را بنویسید.", title)
	}
	if len(in.Items) == 0 {
		return 0, core.Errf("دست‌کم یک کالا به سند اضافه کنید.")
	}
	for i := range in.Items {
		it := &in.Items[i]
		it.clean()
		if it.Qty == 0 || it.Qty < 0 && in.Kind != "adjust" {
			return 0, core.Errf("ردیف %d: تعداد را وارد کنید.", i+1)
		}
		if it.UnitCost != nil && *it.UnitCost < 0 {
			return 0, core.Errf("ردیف %d: بهای واحد نمی‌تواند منفی باشد.", i+1)
		}
	}
	return branch, nil
}

// price settles the cost of inbound lines and finds the lines whose stock stays as it is.
func (in *docInput) price(c *core.Ctx, moved bool) error {
	for i := range in.Items {
		it, o := &in.Items[i], in.Items[i].old
		sameProduct := o != nil && core.I(o, "product_id") == it.ProductID
		sameGoods := sameProduct && core.I(o, "qty") == it.Qty
		if out(in.Kind, it.Qty) {
			it.UnitCost = new(int64)
		} else {
			if !c.Can("products.cost") {
				it.UnitCost = nil
			}
			if it.UnitCost == nil && sameProduct {
				n := core.I(o, "unit_cost")
				it.UnitCost = &n
			}
			if it.UnitCost == nil {
				n, err := unitCost(c, it.ProductID, in.WarehouseID)
				if err != nil {
					return err
				}
				it.UnitCost = &n
			}
			it.value = core.LineAmount(*it.UnitCost, it.Qty)
			if sameGoods && core.I(o, "unit_cost") == *it.UnitCost {
				it.value = core.I(o, "value") // the stored value may differ from price x quantity by a rounding
			}
			sameGoods = sameGoods && core.I(o, "value") == it.value
		}
		it.same = !moved && sameGoods && core.S(o, "lot_no") == it.Lot && core.S(o, "mfg_date") == it.Mfg && core.S(o, "expiry_date") == it.Expiry && core.S(o, "serials") == it.serialsJSON()
		if it.same {
			n := core.I(o, "unit_cost")
			it.UnitCost, it.value = &n, core.I(o, "value")
		}
	}
	return nil
}

// store moves the goods and saves the lines. It returns the value that came in and went out, and whether stock changed.
func (in *docInput) store(c *core.Ctx, id int64, removed []core.M) (total [2]int64, changed bool, err error) {
	// Goods that had gone out come back first, so that lines of the same document cannot block each other.
	undoIn := []int64{}
	replace := map[int64]int64{}
	undo := func(o core.M, next *item) error {
		changed = true
		line := core.I(o, "id")
		if out(in.Kind, core.I(o, "qty")) {
			return reverseLine(c, docSource, id, line, "ویرایش سند")
		}
		if next != nil && !out(in.Kind, next.Qty) && next.ProductID == core.I(o, "product_id") {
			ids, err := liveMoves(c, docSource, id, line)
			if err == nil && len(ids) == 1 {
				replace[line] = ids[0]
				return nil
			}
			if err != nil {
				return err
			}
		}
		undoIn = append(undoIn, line)
		return nil
	}
	for _, o := range removed {
		if err = undo(o, nil); err != nil {
			return
		}
	}
	for i := range in.Items {
		if it := &in.Items[i]; it.old != nil && !it.same {
			if err = undo(it.old, it); err != nil {
				return
			}
		}
	}
	for _, line := range undoIn {
		if err = reverseLine(c, docSource, id, line, "ویرایش سند"); err != nil {
			return
		}
	}
	for _, takeOut := range []bool{false, true} {
		for i := range in.Items {
			it := &in.Items[i]
			if out(in.Kind, it.Qty) != takeOut {
				continue
			}
			if err = in.move(c, id, it, takeOut, replace[it.ID]); err != nil {
				return
			}
			changed = changed || !it.same
			if takeOut {
				total[1] += abs(it.value)
			} else {
				total[0] += it.value
			}
		}
	}
	for _, o := range removed {
		if _, err = c.Tx.Exec("DELETE FROM stock_document_items WHERE id=?", o["id"]); err != nil {
			return
		}
	}
	return
}

// move writes one line and its stock movement. replace is the inbound movement to correct, if any.
func (in *docInput) move(c *core.Ctx, id int64, it *item, takeOut bool, replace int64) (err error) {
	row := core.M{"document_id": id, "product_id": it.ProductID, "qty": it.Qty, "unit_cost": *it.UnitCost, "value": it.value, "lot_no": it.Lot, "mfg_date": it.Mfg, "expiry_date": it.Expiry, "serials": it.serialsJSON(), "note": it.Note}
	if it.ID == 0 {
		if it.ID, err = c.Tx.Insert("stock_document_items", row); err != nil {
			return err
		}
	} else if err = c.Tx.Update("stock_document_items", it.ID, row); err != nil {
		return err
	}
	if it.same {
		return nil
	}
	m := core.StockMove{Date: in.Date, Kind: in.Kind, ProductID: it.ProductID, WarehouseID: in.WarehouseID, Qty: abs(it.Qty), Value: it.value, SourceType: docSource, SourceID: id, LineID: it.ID,
		Lot: it.Lot, Mfg: it.Mfg, Expiry: it.Expiry, Serials: it.Serials, Reason: in.Reason}
	if !takeOut {
		if replace != 0 {
			_, err = c.StockReplaceIn(replace, m)
		} else {
			_, err = c.StockIn(m)
		}
		return err
	}
	if o := it.old; o != nil && core.I(o, "product_id") == it.ProductID && out(in.Kind, core.I(o, "qty")) {
		m.HintQty, m.HintValue = abs(core.I(o, "qty")), abs(core.I(o, "value"))
	}
	_, cost, err := c.StockOut(m)
	if err != nil {
		return err
	}
	it.value = cost
	if it.Qty < 0 {
		it.value = -cost
	}
	return c.Tx.Update("stock_document_items", it.ID, core.M{"value": it.value, "unit_cost": core.MulDiv(cost, 1000, m.Qty)})
}

func (in *docInput) post(c *core.Ctx, id, number, branch int64, total [2]int64) error {
	plus := map[string]string{"opening": "opening"}[in.Kind]
	if plus == "" {
		plus = "stock_over"
	}
	minus := map[string]string{"issue": "stock_issue", "waste": "waste", "adjust": "stock_short"}[in.Kind]
	lines := []core.Line{core.Dr("inventory", total[0]), core.Cr(plus, total[0])}
	if minus != "" {
		lines = append(lines, core.Dr(minus, total[1]), core.Cr("inventory", total[1]))
	}
	desc := fmt.Sprintf("%s شمارهٔ %d", docTitles[in.Kind], number)
	if in.Reason != "" {
		desc += ": " + in.Reason
	}
	_, err := c.Post(core.Entry{Date: in.Date, Desc: desc, SourceType: docSource, SourceID: id, BranchID: branch, Lines: lines})
	return err
}

func createDoc(c *core.Ctx) (any, error) {
	var in docInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	branch, err := in.check(c)
	if err != nil {
		return nil, err
	}
	match(in.Items, nil)
	if err := in.price(c, false); err != nil {
		return nil, err
	}
	number, err := c.Next("stock_" + in.Kind)
	if err != nil {
		return nil, err
	}
	id, err := c.Tx.Insert("stock_documents", core.M{"number": number, "kind": in.Kind, "doc_date": in.Date, "warehouse_id": in.WarehouseID, "reason": in.Reason, "note": in.Note, "user_id": c.UserID(), "created_at": c.Stamp()})
	if err != nil {
		return nil, err
	}
	total, _, err := in.store(c, id, nil)
	if err != nil {
		return nil, err
	}
	if err := in.post(c, id, number, branch, total); err != nil {
		return nil, err
	}
	c.Audit("create", docSource, id, fmt.Sprintf("ثبت %s شمارهٔ %d", docTitles[in.Kind], number), nil, in)
	return core.M{"id": id, "number": number}, nil
}

// docRow loads a document the user may see.
func docRow(c *core.Ctx) (core.M, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	d, err := c.Tx.Row(`SELECT d.*,w.name AS warehouse_name,w.branch_id,b.name AS branch_name,COALESCE(u.full_name,'') AS user_name FROM stock_documents d JOIN warehouses w ON w.id=d.warehouse_id
		JOIN branches b ON b.id=w.branch_id LEFT JOIN users u ON u.id=d.user_id WHERE d.id=?`, id)
	if err != nil {
		return nil, err
	}
	return d, c.CheckBranch(core.I(d, "branch_id"))
}

const itemCols = "i.*,p.code,p.name,p.track_serial,p.track_expiry,u.name AS unit_name,(SELECT barcode FROM product_barcodes b WHERE b.product_id=p.id LIMIT 1) AS barcode"

func docItems(c *core.Ctx, id int64) ([]core.M, error) {
	return c.Tx.Rows("SELECT "+itemCols+" FROM stock_document_items i JOIN products p ON p.id=i.product_id JOIN units u ON u.id=p.unit_id WHERE i.document_id=? ORDER BY i.id", id)
}

func getDoc(c *core.Ctx) (any, error) {
	d, err := docRow(c)
	if err != nil {
		return nil, err
	}
	items, err := docItems(c, core.I(d, "id"))
	if err != nil {
		return nil, err
	}
	parseSerials(items)
	hideCost(c, items, "unit_cost", "value")
	d["items"], d["title"] = items, docTitles[core.S(d, "kind")]
	if core.S(d, "status") == "void" {
		d["void_reason"], err = lastReason(c, docSource, core.I(d, "id"))
	}
	return d, err
}

func updateDoc(c *core.Ctx) (any, error) {
	d, err := docRow(c)
	if err != nil {
		return nil, err
	}
	var in docInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	id, number, ver := core.I(d, "id"), core.I(d, "number"), core.I(d, "version")
	if core.S(d, "status") != "posted" {
		return nil, core.Errf("سند باطل‌شده ویرایش نمی‌شود.")
	}
	if err := checkVersion(in.Version, ver); err != nil {
		return nil, err
	}
	in.Kind = core.S(d, "kind")
	branch, err := in.check(c)
	if err != nil {
		return nil, err
	}
	stored, err := docItems(c, id)
	if err != nil {
		return nil, err
	}
	before := core.M{"document": d, "items": stored}
	if err := c.SaveVersion(docSource, id, ver, before, in.EditReason); err != nil {
		return nil, err
	}
	removed := match(in.Items, stored)
	moved := in.Date != core.S(d, "doc_date") || in.WarehouseID != core.I(d, "warehouse_id")
	if err := in.price(c, moved); err != nil {
		return nil, err
	}
	total, changed, err := in.store(c, id, removed)
	if err != nil {
		return nil, err
	}
	if changed {
		if err := c.ReverseDoc(docSource, id, "ویرایش سند", core.ReverseOpts{SkipStock: true}); err != nil {
			return nil, err
		}
		if err := in.post(c, id, number, branch, total); err != nil {
			return nil, err
		}
	}
	if err := c.Tx.Update("stock_documents", id, core.M{"doc_date": in.Date, "warehouse_id": in.WarehouseID, "reason": in.Reason, "note": in.Note, "version": ver + 1}); err != nil {
		return nil, err
	}
	c.Audit("edit", docSource, id, fmt.Sprintf("ویرایش %s شمارهٔ %d", docTitles[in.Kind], number), before, in)
	return core.M{"id": id, "number": number}, nil
}

func voidDoc(c *core.Ctx) (any, error) {
	d, err := docRow(c)
	if err != nil {
		return nil, err
	}
	reason, err := needReason(c)
	if err != nil {
		return nil, err
	}
	id := core.I(d, "id")
	if core.S(d, "status") != "posted" {
		return nil, core.Errf("این سند قبلاً باطل شده است.")
	}
	stored, err := docItems(c, id)
	if err != nil {
		return nil, err
	}
	if err := c.SaveVersion(docSource, id, core.I(d, "version"), core.M{"document": d, "items": stored}, reason); err != nil {
		return nil, err
	}
	if err := c.ReverseDoc(docSource, id, reason, core.ReverseOpts{}); err != nil {
		return nil, err
	}
	c.Audit("void", docSource, id, fmt.Sprintf("ابطال %s شمارهٔ %d: %s", docTitles[core.S(d, "kind")], core.I(d, "number"), reason), d, nil)
	return nil, c.Tx.Update("stock_documents", id, core.M{"status": "void", "version": core.I(d, "version") + 1})
}

func listDocs(c *core.Ctx) (any, error) {
	wf, args := warehouseFilter(c)
	df, dArgs, err := dateFilter(c, "d.doc_date")
	if err != nil {
		return nil, err
	}
	where, args := wf+df, append(args, dArgs...)
	for _, k := range []string{"kind", "status"} {
		if v := c.Q(k); v != "" {
			where, args = where+" AND d."+k+"=?", append(args, v)
		}
	}
	if q := core.Norm(c.Q("q")); q != "" {
		like, lArgs := core.SearchLike("p.search", q)
		where += " AND (d.number=? OR d.reason LIKE ? OR d.note LIKE ? OR EXISTS(SELECT 1 FROM stock_document_items i JOIN products p ON p.id=i.product_id WHERE i.document_id=d.id" + like + "))"
		args = append(append(args, q, "%"+c.Q("q")+"%", "%"+c.Q("q")+"%"), lArgs...)
	}
	from := " FROM stock_documents d JOIN warehouses w ON w.id=d.warehouse_id LEFT JOIN users u ON u.id=d.user_id WHERE 1" + where
	const value = "(SELECT COALESCE(SUM(value),0) FROM stock_document_items i WHERE i.document_id=d.id)"
	sums, err := c.Tx.Row("SELECT COUNT(*) AS total,SUM(CASE WHEN d.status='posted' THEN "+value+" END) AS value"+from, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT d.id,d.number,d.kind,d.doc_date,d.reason,d.note,d.status,w.name AS warehouse_name,COALESCE(u.full_name,'') AS user_name,
		(SELECT COUNT(*) FROM stock_document_items i WHERE i.document_id=d.id) AS items,`+value+" AS value"+from+orderBy(c, []string{"doc_date", "number", "value"}, "d.doc_date DESC,d.id DESC")+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	hideCost(c, append(rows, sums), "value")
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, err
}
