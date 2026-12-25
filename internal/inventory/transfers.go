package inventory

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

type transferInput struct {
	Date    string `json:"doc_date"`
	From    int64  `json:"from_warehouse_id"`
	To      int64  `json:"to_warehouse_id"`
	Note    string `json:"note"`
	Reason  string `json:"reason"`
	Version int64  `json:"version"`
	Items   []item `json:"items"`
}

func (in *transferInput) check(c *core.Ctx) error {
	if _, err := c.CheckDate(in.Date); err != nil {
		return err
	}
	if _, err := c.WarehouseBranch(in.From); err != nil {
		return err
	}
	// Goods may be sent to a warehouse of another branch.
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM warehouses WHERE id=? AND active=1", in.To); err != nil || n == 0 {
		return core.Errf("انبار مقصد را انتخاب کنید.")
	}
	if in.From == in.To {
		return core.Errf("انبار مبدأ و مقصد باید متفاوت باشند.")
	}
	if len(in.Items) == 0 {
		return core.Errf("دست‌کم یک کالا به حواله اضافه کنید.")
	}
	in.Note = strings.TrimSpace(in.Note)
	for i := range in.Items {
		in.Items[i].clean()
		if in.Items[i].Qty <= 0 {
			return core.Errf("ردیف %d: تعداد را وارد کنید.", i+1)
		}
	}
	return nil
}

func (in *transferInput) store(c *core.Ctx, id int64) error {
	for i := range in.Items {
		it := &in.Items[i]
		if it.same {
			continue
		}
		row := core.M{"transfer_id": id, "product_id": it.ProductID, "qty": it.Qty, "lot_no": it.Lot, "serials": it.serialsJSON()}
		var err error
		if it.ID == 0 {
			it.ID, err = c.Tx.Insert("transfer_items", row)
		} else {
			err = c.Tx.Update("transfer_items", it.ID, row)
		}
		if err != nil {
			return err
		}
		m := core.StockMove{Date: in.Date, ProductID: it.ProductID, WarehouseID: in.From, Qty: it.Qty, SourceType: "transfer", SourceID: id, LineID: it.ID, Lot: it.Lot, Serials: it.Serials}
		if it.old != nil && core.I(it.old, "product_id") == it.ProductID {
			m.HintQty, m.HintValue = core.I(it.old, "qty"), core.I(it.old, "value")
		}
		value, err := c.StockTransfer(m, in.To)
		if err != nil {
			return err
		}
		if err := c.Tx.Update("transfer_items", it.ID, core.M{"value": value}); err != nil {
			return err
		}
	}
	return nil
}

func transferDesc(number int64) string {
	return fmt.Sprintf("انتقال کالا بین شعبه‌ها، حوالهٔ %d", number)
}

func createTransfer(c *core.Ctx) (any, error) {
	var in transferInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := in.check(c); err != nil {
		return nil, err
	}
	match(in.Items, nil)
	number, err := c.Next("transfer")
	if err != nil {
		return nil, err
	}
	id, err := c.Tx.Insert("transfers", core.M{"number": number, "doc_date": in.Date, "from_warehouse_id": in.From, "to_warehouse_id": in.To, "note": in.Note, "user_id": c.UserID(), "created_at": c.Stamp()})
	if err != nil {
		return nil, err
	}
	c.Audit("create", "transfer", id, fmt.Sprintf("ثبت حوالهٔ انتقال شمارهٔ %d", number), nil, in)
	if err := in.store(c, id); err != nil {
		return nil, err
	}
	return core.M{"id": id, "number": number}, c.PostTransfer(id, transferDesc(number))
}

const transferFrom = ` FROM transfers d JOIN warehouses f ON f.id=d.from_warehouse_id JOIN warehouses t ON t.id=d.to_warehouse_id JOIN branches fb ON fb.id=f.branch_id JOIN branches tb ON tb.id=t.branch_id
	LEFT JOIN users u ON u.id=d.user_id WHERE 1`

const transferCols = "SELECT d.*,f.name AS from_name,t.name AS to_name,f.branch_id AS from_branch_id,t.branch_id AS to_branch_id,fb.name AS from_branch,tb.name AS to_branch,COALESCE(u.full_name,'') AS user_name"

// transferRow loads a transfer. Both ends may see it; only the sending branch may change it.
func transferRow(c *core.Ctx, write bool) (core.M, []core.M, error) {
	id, err := c.ID()
	if err != nil {
		return nil, nil, err
	}
	d, err := c.Tx.Row(transferCols+transferFrom+" AND d.id=?", id)
	if err != nil {
		return nil, nil, err
	}
	if err := c.CheckBranch(core.I(d, "from_branch_id")); err != nil && (write || c.CheckBranch(core.I(d, "to_branch_id")) != nil) {
		return nil, nil, err
	}
	if d["version"], err = version(c, "transfer", id); err != nil {
		return nil, nil, err
	}
	items, err := c.Tx.Rows("SELECT "+itemCols+" FROM transfer_items i JOIN products p ON p.id=i.product_id JOIN units u ON u.id=p.unit_id WHERE i.transfer_id=? ORDER BY i.id", id)
	return d, items, err
}

func getTransfer(c *core.Ctx) (any, error) {
	d, items, err := transferRow(c, false)
	if err != nil {
		return nil, err
	}
	parseSerials(items)
	hideCost(c, items, "value")
	d["items"], d["can_edit"] = items, c.CheckBranch(core.I(d, "from_branch_id")) == nil
	if core.S(d, "status") == "void" {
		d["void_reason"], err = lastReason(c, "transfer", core.I(d, "id"))
	}
	return d, err
}

func updateTransfer(c *core.Ctx) (any, error) {
	d, stored, err := transferRow(c, true)
	if err != nil {
		return nil, err
	}
	var in transferInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	id, number := core.I(d, "id"), core.I(d, "number")
	if core.S(d, "status") != "posted" {
		return nil, core.Errf("حوالهٔ باطل‌شده ویرایش نمی‌شود.")
	}
	if err := checkVersion(in.Version, core.I(d, "version")); err != nil {
		return nil, err
	}
	if err := in.check(c); err != nil {
		return nil, err
	}
	before := core.M{"document": d, "items": stored}
	if err := c.SaveVersion("transfer", id, core.I(d, "version"), before, in.Reason); err != nil {
		return nil, err
	}
	moved := in.Date != core.S(d, "doc_date") || in.From != core.I(d, "from_warehouse_id") || in.To != core.I(d, "to_warehouse_id")
	removed := match(in.Items, stored)
	undo := removed
	for i := range in.Items {
		it := &in.Items[i]
		if it.old == nil {
			continue
		}
		it.same = !moved && core.I(it.old, "product_id") == it.ProductID && core.I(it.old, "qty") == it.Qty && core.S(it.old, "lot_no") == it.Lot && core.S(it.old, "serials") == it.serialsJSON()
		if !it.same {
			undo = append(undo, it.old)
		}
	}
	for _, o := range undo {
		if err := reverseLine(c, "transfer", id, core.I(o, "id"), "ویرایش سند"); err != nil {
			return nil, err
		}
	}
	for _, o := range removed {
		if _, err := c.Tx.Exec("DELETE FROM transfer_items WHERE id=?", o["id"]); err != nil {
			return nil, err
		}
	}
	if err := in.store(c, id); err != nil {
		return nil, err
	}
	if err := c.PostTransfer(id, transferDesc(number)); err != nil {
		return nil, err
	}
	c.Audit("edit", "transfer", id, fmt.Sprintf("ویرایش حوالهٔ انتقال شمارهٔ %d", number), before, in)
	return core.M{"id": id, "number": number}, c.Tx.Update("transfers", id, core.M{"doc_date": in.Date, "from_warehouse_id": in.From, "to_warehouse_id": in.To, "note": in.Note})
}

func voidTransfer(c *core.Ctx) (any, error) {
	d, stored, err := transferRow(c, true)
	if err != nil {
		return nil, err
	}
	reason, err := needReason(c)
	if err != nil {
		return nil, err
	}
	id := core.I(d, "id")
	if core.S(d, "status") != "posted" {
		return nil, core.Errf("این حواله قبلاً باطل شده است.")
	}
	if err := c.SaveVersion("transfer", id, core.I(d, "version"), core.M{"document": d, "items": stored}, reason); err != nil {
		return nil, err
	}
	if err := c.ReverseDoc("transfer", id, reason, core.ReverseOpts{}); err != nil {
		return nil, err
	}
	if err := c.PostTransfer(id, transferDesc(core.I(d, "number"))); err != nil {
		return nil, err
	}
	c.Audit("void", "transfer", id, fmt.Sprintf("ابطال حوالهٔ انتقال شمارهٔ %d: %s", core.I(d, "number"), reason), d, nil)
	return nil, c.Tx.Update("transfers", id, core.M{"status": "void"})
}

func listTransfers(c *core.Ctx) (any, error) {
	where, args, err := dateFilter(c, "d.doc_date")
	if err != nil {
		return nil, err
	}
	if s, a := c.BranchSQL("f.branch_id"); s != "" {
		where, args = where+" AND (f.branch_id=? OR t.branch_id=?)", append(args, a[0], a[0])
	}
	if w := c.QInt("warehouse_id"); w > 0 {
		where, args = where+" AND (f.id=? OR t.id=?)", append(args, w, w)
	}
	if s := c.Q("status"); s != "" {
		where, args = where+" AND d.status=?", append(args, s)
	}
	if q := core.Norm(c.Q("q")); q != "" {
		like, lArgs := core.SearchLike("p.search", q)
		where += " AND (d.number=? OR d.note LIKE ? OR EXISTS(SELECT 1 FROM transfer_items i JOIN products p ON p.id=i.product_id WHERE i.transfer_id=d.id" + like + "))"
		args = append(append(args, q, "%"+c.Q("q")+"%"), lArgs...)
	}
	const value = "(SELECT COALESCE(SUM(value),0) FROM transfer_items i WHERE i.transfer_id=d.id)"
	sums, err := c.Tx.Row("SELECT COUNT(*) AS total,SUM(CASE WHEN d.status='posted' THEN "+value+" END) AS value"+transferFrom+where, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(transferCols+",(SELECT COUNT(*) FROM transfer_items i WHERE i.transfer_id=d.id) AS items,"+value+" AS value"+transferFrom+where+orderBy(c, []string{"doc_date", "number", "value"}, "d.doc_date DESC,d.id DESC")+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	hideCost(c, append(rows, sums), "value")
	return core.M{"rows": rows, "total": sums["total"], "sums": sums}, err
}
