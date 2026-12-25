package purchases

import (
	"slices"
	"strings"

	"tebyar/internal/core"
)

// returnedSQL is the quantity of purchase item i that posted returns have sent back.
const returnedSQL = "(SELECT COALESCE(SUM(ri.qty),0) FROM purchase_return_items ri JOIN purchase_returns pr ON pr.id=ri.return_id AND pr.status='posted' WHERE ri.purchase_item_id=i.id)"

func registerReturns(a *core.App) {
	a.Handle("GET /api/purchase-returns", "purchases.view", listReturns)
	a.Handle("GET /api/purchase-returns/{id}", "purchases.view", detailReturn)
	a.Handle("POST /api/purchase-returns/quote", "purchases.return", quoteReturn)
	a.Handle("POST /api/purchase-returns", "purchases.return", func(c *core.Ctx) (any, error) { return saveReturn(c, 0) })
	a.Handle("PUT /api/purchase-returns/{id}", "purchases.return", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return saveReturn(c, id)
	})
	a.Handle("POST /api/purchase-returns/{id}/void", "purchases.return", voidReturn)
}

type returnItem struct {
	PurchaseItemID int64    `json:"purchase_item_id"`
	Qty            int64    `json:"qty"` // thousandths of the base unit
	Serials        []string `json:"serials"`

	row      M // the purchase line
	net, tax int64
}

type returnInput struct {
	ID          int64          `json:"id"` // quote only: the return being edited
	PurchaseID  int64          `json:"purchase_id"`
	DocDate     string         `json:"doc_date"`
	WarehouseID int64          `json:"warehouse_id"`
	Reason      string         `json:"reason"`
	Items       []returnItem   `json:"items"`
	Refunds     []core.PayPart `json:"refunds"` // money the supplier gives back now
}

// priceReturn checks the quantities and works out what the supplier owes for them; self is the return being edited.
func priceReturn(c *core.Ctx, in *returnInput, self int64) (net, tax int64, err error) {
	var items []returnItem
	seen := map[int64]bool{}
	for _, it := range in.Items {
		if it.Qty == 0 {
			continue
		}
		r, err := c.Tx.Row(`SELECT i.*,x.name AS product_name,x.is_service,COALESCE(b.qty,0) AS returned,COALESCE(b.net,0) AS returned_net,COALESCE(b.tax,0) AS returned_tax
			FROM purchase_items i JOIN products x ON x.id=i.product_id
			LEFT JOIN (SELECT ri.purchase_item_id,SUM(ri.qty) AS qty,SUM(ri.net) AS net,SUM(ri.tax) AS tax FROM purchase_return_items ri JOIN purchase_returns pr ON pr.id=ri.return_id AND pr.status='posted' AND pr.id<>? GROUP BY 1) b ON b.purchase_item_id=i.id
			WHERE i.id=? AND i.purchase_id=?`, self, it.PurchaseItemID, in.PurchaseID)
		if err != nil {
			return 0, 0, err
		}
		if seen[it.PurchaseItemID] {
			return 0, 0, core.Errf("«%s» دو بار در برگشت آمده است.", core.S(r, "product_name"))
		}
		seen[it.PurchaseItemID] = true
		qty, before := core.I(r, "qty"), core.I(r, "returned")
		if it.Qty < 0 || it.Qty > qty-before {
			return 0, 0, core.Errf("از «%s» حداکثر %s قابل برگشت است.", core.S(r, "product_name"), core.QtyText(qty-before))
		}
		// What is due up to here minus what earlier returns gave, so that returning everything in parts adds up to exactly
		// the whole line, also when the price was edited in between.
		share := func(k string) int64 {
			return max(core.MulDiv(core.I(r, k), before+it.Qty, qty)-core.I(r, "returned_"+k), 0)
		}
		it.row, it.net, it.tax = r, share("net"), share("tax")
		it.Serials = cleanSerials(it.Serials)
		have := parseSerials(r)
		for _, s := range it.Serials {
			if !slices.Contains(have, s) {
				return 0, 0, core.Errf("سریال %s در این خرید نیست.", s)
			}
		}
		net, tax = net+it.net, tax+it.tax
		items = append(items, it)
	}
	in.Items = items
	return net, tax, nil
}

func quoteReturn(c *core.Ctx) (any, error) {
	var in returnInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := c.Need("products.cost"); err != nil {
		return nil, err
	}
	p, err := load(c, in.PurchaseID)
	if err != nil {
		return nil, err
	}
	net, tax, err := priceReturn(c, &in, in.ID)
	if err != nil {
		return nil, err
	}
	rem, err := c.Remaining("purchase", core.I(p, "id"))
	if err != nil {
		return nil, err
	}
	own, err := c.Tx.Int("SELECT SUM(amount) FROM allocations WHERE doc_type='purchase' AND doc_id=? AND by_type='purchase_return' AND by_id=?", p["id"], in.ID)
	if err != nil {
		return nil, err
	}
	rem += own
	total := net + tax
	return M{"net": net, "tax": tax, "total": total, "remaining": rem, "settles": min(total, rem), "free": total - min(total, rem)}, nil
}

func loadReturn(c *core.Ctx, id int64) (M, error) {
	r, err := c.Tx.Row("SELECT * FROM purchase_returns WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(r, "branch_id")); err != nil {
		return nil, err
	}
	if core.S(r, "status") != "posted" {
		return nil, core.Errf("برگشت شمارهٔ %d باطل شده است و تغییر نمی‌کند.", core.I(r, "number"))
	}
	r["items"], err = c.Tx.Rows("SELECT i.*,x.name AS product_name FROM purchase_return_items i JOIN products x ON x.id=i.product_id WHERE i.return_id=? ORDER BY i.id", id)
	return r, err
}

// undoReturn takes back everything a return did; its row stays.
func undoReturn(c *core.Ctx, r M, reason string) error {
	id := core.I(r, "id")
	n, err := c.Tx.Int("SELECT COUNT(*) FROM document_versions WHERE doc_type='purchase_return' AND doc_id=?", id)
	if err != nil {
		return err
	}
	if err := c.SaveVersion("purchase_return", id, n+1, r, reason); err != nil {
		return err
	}
	if _, err := c.Tx.Exec("DELETE FROM allocations WHERE by_type='purchase_return' AND by_id=?", id); err != nil {
		return err
	}
	if err := voidOwn(c, "receipt", "purchase_return", id, reason); err != nil {
		return err
	}
	return c.ReverseDoc("purchase_return", id, reason, core.ReverseOpts{})
}

// refundsOK makes sure that the refunds taken back leave no cash box negative.
func refundsOK(c *core.Ctx, id int64) error {
	rows, err := c.Tx.Rows("SELECT id FROM receipts WHERE source_type='purchase_return' AND source_id=?", id)
	for _, r := range rows {
		if err := c.CashOK("receipt", core.I(r, "id")); err != nil {
			return err
		}
	}
	return err
}

func saveReturn(c *core.Ctx, id int64) (any, error) {
	var in returnInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var old M
	var err error
	if id != 0 {
		if old, err = loadReturn(c, id); err != nil {
			return nil, err
		}
		in.PurchaseID = core.I(old, "purchase_id")
	}
	p, err := load(c, in.PurchaseID)
	if err != nil {
		return nil, err
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		return nil, core.Errf("دلیل برگشت را بنویسید.")
	}
	if _, err := c.CheckDate(in.DocDate); err != nil {
		return nil, err
	}
	if in.DocDate < core.S(p, "doc_date") {
		return nil, core.Errf("تاریخ برگشت نمی‌تواند قبل از تاریخ خرید باشد.")
	}
	if in.WarehouseID == 0 {
		in.WarehouseID = core.I(p, "warehouse_id")
	}
	if _, err := c.WarehouseBranch(in.WarehouseID); err != nil {
		return nil, err
	}
	net, tax, err := priceReturn(c, &in, id)
	if err != nil {
		return nil, err
	}
	if len(in.Items) == 0 {
		return nil, core.Errf("تعداد کالای برگشتی را وارد کنید.")
	}
	m := M{"purchase_id": in.PurchaseID, "doc_date": in.DocDate, "supplier_id": p["supplier_id"], "branch_id": p["branch_id"], "warehouse_id": in.WarehouseID, "net": net, "tax": tax, "total": net + tax, "reason": in.Reason}
	if id != 0 {
		if err := undoReturn(c, old, "ویرایش"); err != nil {
			return nil, err
		}
		if _, err := c.Tx.Exec("DELETE FROM purchase_return_items WHERE return_id=?", id); err != nil {
			return nil, err
		}
		m["number"] = old["number"]
		err = c.Tx.Update("purchase_returns", id, m)
	} else {
		if m["number"], err = freeNumber(c, "purchase_returns", func() (any, error) { return c.Next("purchase_return") }); err != nil {
			return nil, err
		}
		m["user_id"], m["created_at"] = c.UserID(), c.Stamp()
		id, err = c.Tx.Insert("purchase_returns", m)
	}
	if err != nil {
		return nil, err
	}
	m["id"] = id
	if err := postReturn(c, p, m, &in, old); err != nil {
		return nil, err
	}
	if err := refundsOK(c, id); err != nil {
		return nil, err
	}
	now, err := loadReturn(c, id)
	if err != nil {
		return nil, err
	}
	action, verb := "create", "ثبت"
	if old != nil {
		action, verb = "edit", "ویرایش"
	}
	summary := verb + " برگشت شمارهٔ " + core.JSONInt(core.I(now, "number")) + " از خرید شمارهٔ " + core.S(p, "number")
	c.Audit(action, "purchase_return", id, summary, old, now)
	c.Audit("return", "purchase", in.PurchaseID, summary, nil, nil)
	return M{"id": id, "number": m["number"]}, nil
}

// postReturn moves the goods out, posts the ledger, then settles: first the invoice, the rest as refund or credit.
func postReturn(c *core.Ctx, p, r M, in *returnInput, old M) error {
	id, sup := core.I(r, "id"), core.Party{Type: "supplier", ID: core.I(p, "supplier_id")}
	was := map[int64]M{}
	if old != nil && core.I(old, "warehouse_id") == in.WarehouseID {
		for _, o := range old["items"].([]M) {
			was[core.I(o, "purchase_item_id")] = o
		}
	}
	var cost, services, goods int64
	for _, it := range in.Items {
		lid, err := c.Tx.Insert("purchase_return_items", M{"return_id": id, "purchase_item_id": it.PurchaseItemID, "product_id": it.row["product_id"], "qty": it.Qty, "net": it.net, "tax": it.tax, "serials": jsonText(it.Serials)})
		if err != nil {
			return err
		}
		if core.I(it.row, "is_service") == 1 {
			services += it.net
			continue
		}
		o := was[it.PurchaseItemID]
		_, v, err := c.StockOut(core.StockMove{Date: in.DocDate, Kind: "purchase_return", ProductID: core.I(it.row, "product_id"), WarehouseID: in.WarehouseID, Qty: it.Qty, SourceType: "purchase_return", SourceID: id, LineID: lid,
			Lot: core.S(it.row, "lot_no"), Serials: it.Serials, Reason: in.Reason, HintQty: core.I(o, "qty"), HintValue: core.I(o, "cost")})
		if err != nil {
			return err
		}
		if err := c.Tx.Update("purchase_return_items", lid, M{"cost": v}); err != nil {
			return err
		}
		goods, cost = goods+it.net, cost+v
	}
	if _, err := c.Post(core.Entry{Date: in.DocDate, Desc: "برگشت از خرید شمارهٔ " + core.S(p, "number"), SourceType: "purchase_return", SourceID: id, BranchID: core.I(p, "branch_id"),
		Lines: []core.Line{core.Dr("ap", core.I(r, "total"), sup), core.Cr("vat_in", core.I(r, "tax")), core.Cr("exp_misc", services), core.Cr("inventory", cost), core.Cr("inv_variance", goods-cost)}}); err != nil {
		return err
	}
	rem, err := c.Remaining("purchase", core.I(p, "id"))
	if err != nil {
		return err
	}
	total := core.I(r, "total")
	if err := c.Allocate("purchase", core.I(p, "id"), "purchase_return", id, total); err != nil {
		return err
	}
	refund, err := receiveRefund(c, p, id, in, total-min(total, rem), sup)
	if err != nil {
		return err
	}
	return c.Tx.Update("purchase_returns", id, M{"cost": cost, "refund": refund})
}

func receiveRefund(c *core.Ctx, p M, id int64, in *returnInput, free int64, sup core.Party) (int64, error) {
	if len(in.Refunds) == 0 {
		return 0, nil
	}
	if err := c.Need("treasury.create"); err != nil {
		return 0, err
	}
	var sum int64
	for _, x := range in.Refunds {
		sum += x.Amount
	}
	if sum > free {
		return 0, core.Errf("مبلغ دریافتی از تأمین‌کننده بیشتر از طلب این برگشت است.")
	}
	for _, x := range in.Refunds {
		if _, err := c.CreateReceipt(core.MoneyDoc{Date: in.DocDate, Party: sup, Description: "بابت برگشت از خرید شمارهٔ " + core.S(p, "number"), SourceType: "purchase_return", SourceID: id, BranchID: core.I(p, "branch_id"), Part: x}); err != nil {
			return 0, err
		}
	}
	return sum, nil
}

func voidReturn(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct{ Reason string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, core.Errf("دلیل ابطال را بنویسید.")
	}
	r, err := loadReturn(c, id)
	if err != nil {
		return nil, err
	}
	if err := undoReturn(c, r, in.Reason); err != nil {
		return nil, err
	}
	if err := refundsOK(c, id); err != nil {
		return nil, err
	}
	summary := "ابطال برگشت شمارهٔ " + core.JSONInt(core.I(r, "number")) + ": " + in.Reason
	c.Audit("void", "purchase_return", id, summary, r, nil)
	c.Audit("return", "purchase", core.I(r, "purchase_id"), summary, nil, nil)
	return nil, c.Tx.Update("purchase_returns", id, M{"status": "void"})
}
