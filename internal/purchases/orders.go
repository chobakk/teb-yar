package purchases

import (
	"strings"

	"tebyar/internal/core"
)

func registerOrders(a *core.App) {
	a.Handle("GET /api/purchase-orders", "purchases.view", listOrders)
	a.Handle("GET /api/purchase-orders/{id}", "purchases.view", detailOrder)
	a.Handle("POST /api/purchase-orders", "purchases.create", func(c *core.Ctx) (any, error) { return saveOrder(c, 0) })
	a.Handle("PUT /api/purchase-orders/{id}", "purchases.edit", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return saveOrder(c, id)
	})
	a.Handle("POST /api/purchase-orders/{id}/cancel", "purchases.edit", cancelOrder)
}

func loadOrder(c *core.Ctx, id int64) (M, error) {
	o, err := c.Tx.Row("SELECT * FROM purchase_orders WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if core.S(o, "status") == "cancelled" {
		return nil, core.Errf("سفارش شمارهٔ %d لغو شده است.", core.I(o, "number"))
	}
	o["items"], err = c.Tx.Rows("SELECT i.*,x.name AS product_name FROM purchase_order_items i JOIN products x ON x.id=i.product_id WHERE i.order_id=? ORDER BY i.id", id)
	return o, err
}

func saveOrder(c *core.Ctx, id int64) (any, error) {
	var in struct {
		SupplierID   int64  `json:"supplier_id"`
		DocDate      string `json:"doc_date"`
		ExpectedDate string `json:"expected_date"`
		Note         string `json:"note"`
		Reason       string `json:"reason"`
		Items        []struct {
			ProductID int64 `json:"product_id"`
			Qty       int64 `json:"qty"`   // thousandths of the base unit
			Price     int64 `json:"price"` // per base unit
		} `json:"items"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var old M
	var err error
	if id != 0 {
		if err := c.Need("products.cost"); err != nil {
			return nil, err
		}
		if old, err = loadOrder(c, id); err != nil {
			return nil, err
		}
	}
	if !core.ValidDate(in.DocDate) || in.DocDate > c.Today() {
		return nil, core.Errf("تاریخ سفارش درست نیست.")
	}
	if in.ExpectedDate != "" && (!core.ValidDate(in.ExpectedDate) || in.ExpectedDate < in.DocDate) {
		return nil, core.Errf("تاریخ تحویل نمی‌تواند قبل از تاریخ سفارش باشد.")
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM suppliers WHERE id=? AND (active=1 OR id=?)", in.SupplierID, core.I(old, "supplier_id")); err != nil || n == 0 {
		if err == nil {
			err = core.Errf("تأمین‌کننده را انتخاب کنید.")
		}
		return nil, err
	}
	if len(in.Items) == 0 {
		return nil, core.Errf("دست‌کم یک کالا به سفارش اضافه کنید.")
	}
	var total int64
	ordered := map[int64]bool{}
	for i, it := range in.Items {
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM products WHERE id=?", it.ProductID); err != nil || n == 0 {
			if err == nil {
				err = core.Errf("کالای ردیف %d پیدا نشد.", i+1)
			}
			return nil, err
		}
		if it.Qty <= 0 || it.Price < 0 || it.Price > maxProduct/it.Qty {
			return nil, core.Errf("تعداد یا قیمت ردیف %d درست نیست.", i+1)
		}
		ordered[it.ProductID] = true
		total += core.LineAmount(it.Price, it.Qty)
	}
	m := M{"supplier_id": in.SupplierID, "doc_date": in.DocDate, "expected_date": in.ExpectedDate, "note": strings.TrimSpace(in.Note), "total": total}
	if old == nil {
		if m["number"], err = freeNumber(c, "purchase_orders", func() (any, error) { return c.Next("purchase_order") }); err != nil {
			return nil, err
		}
		m["user_id"], m["created_at"] = c.UserID(), c.Stamp()
		if id, err = c.Tx.Insert("purchase_orders", m); err != nil {
			return nil, err
		}
	} else {
		m["number"] = old["number"]
		if err := checkReceived(c, id, old, in.SupplierID, ordered); err != nil {
			return nil, err
		}
		if err := saveOrderVersion(c, old, in.Reason); err != nil {
			return nil, err
		}
		if err := c.Tx.Update("purchase_orders", id, m); err != nil {
			return nil, err
		}
		if _, err := c.Tx.Exec("DELETE FROM purchase_order_items WHERE order_id=?", id); err != nil {
			return nil, err
		}
	}
	for _, it := range in.Items {
		if _, err := c.Tx.Insert("purchase_order_items", M{"order_id": id, "product_id": it.ProductID, "qty": it.Qty, "price": it.Price}); err != nil {
			return nil, err
		}
	}
	if err := syncOrder(c, id); err != nil {
		return nil, err
	}
	now, err := loadOrder(c, id)
	if err != nil {
		return nil, err
	}
	action, verb := "create", "ثبت"
	if old != nil {
		action, verb = "edit", "ویرایش"
	}
	c.Audit(action, "purchase_order", id, verb+" سفارش خرید شمارهٔ "+core.JSONInt(core.I(now, "number")), old, now)
	return M{"id": id, "number": m["number"]}, nil
}

// checkReceived keeps an order in line with the purchases already made from it.
func checkReceived(c *core.Ctx, id int64, old M, supplier int64, ordered map[int64]bool) error {
	n, err := c.Tx.Int("SELECT COUNT(*) FROM purchases WHERE order_id=? AND status='posted'", id)
	if err != nil {
		return err
	}
	if n > 0 && supplier != core.I(old, "supplier_id") {
		return core.Errf("از این سفارش خرید ثبت شده است؛ تأمین‌کننده را نمی‌توان عوض کرد.")
	}
	for _, i := range old["items"].([]M) {
		if core.I(i, "received_qty") > 0 && !ordered[core.I(i, "product_id")] {
			return core.Errf("بخشی از «%s» دریافت شده است و از سفارش حذف نمی‌شود.", core.S(i, "product_name"))
		}
	}
	return nil
}

func saveOrderVersion(c *core.Ctx, o M, reason string) error {
	id := core.I(o, "id")
	n, err := c.Tx.Int("SELECT COUNT(*) FROM document_versions WHERE doc_type='purchase_order' AND doc_id=?", id)
	if err != nil {
		return err
	}
	return c.SaveVersion("purchase_order", id, n+1, o, reason)
}

func cancelOrder(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct{ Reason string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, core.Errf("دلیل لغو را بنویسید.")
	}
	o, err := loadOrder(c, id)
	if err != nil {
		return nil, err
	}
	if core.S(o, "status") == "received" {
		return nil, core.Errf("این سفارش کامل دریافت شده است و لغو نمی‌شود.")
	}
	if err := saveOrderVersion(c, o, in.Reason); err != nil {
		return nil, err
	}
	c.Audit("cancel", "purchase_order", id, "لغو سفارش خرید شمارهٔ "+core.JSONInt(core.I(o, "number"))+": "+in.Reason, o, nil)
	return nil, c.Tx.Update("purchase_orders", id, M{"status": "cancelled"})
}

// syncOrder recomputes what has been received from the order's posted purchases and the order's status.
func syncOrder(c *core.Ctx, id int64) error {
	if id == 0 {
		return nil
	}
	got := map[int64]int64{}
	rows, err := c.Tx.Rows("SELECT i.product_id,SUM(i.qty) AS qty FROM purchase_items i JOIN purchases p ON p.id=i.purchase_id AND p.status='posted' WHERE p.order_id=? GROUP BY 1", id)
	if err != nil {
		return err
	}
	for _, r := range rows {
		got[core.I(r, "product_id")] = core.I(r, "qty")
	}
	items, err := c.Tx.Rows("SELECT id,product_id,qty FROM purchase_order_items WHERE order_id=? ORDER BY id DESC", id)
	if err != nil {
		return err
	}
	// Earlier lines of a product fill up first, the last one also takes any surplus.
	before := map[int64]int64{}
	for _, i := range items {
		before[core.I(i, "product_id")] += core.I(i, "qty")
	}
	last := map[int64]bool{}
	some, all := false, true
	for _, i := range items {
		p, qty := core.I(i, "product_id"), core.I(i, "qty")
		before[p] -= qty
		n := max(0, got[p]-before[p])
		if last[p] {
			n = min(n, qty)
		}
		last[p] = true
		some, all = some || n > 0, all && n >= qty
		if err := c.Tx.Update("purchase_order_items", core.I(i, "id"), M{"received_qty": n}); err != nil {
			return err
		}
	}
	status := "open"
	if all {
		status = "received"
	} else if some {
		status = "partial"
	}
	_, err = c.Tx.Exec("UPDATE purchase_orders SET status=? WHERE id=? AND status<>'cancelled'", status, id)
	return err
}
