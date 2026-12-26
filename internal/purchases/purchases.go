// Package purchases covers purchase invoices, purchase orders and returns to suppliers.
package purchases

import (
	"encoding/json"
	"slices"
	"strings"

	"tebyar/internal/core"
)

type M = core.M

func Register(a *core.App) {
	a.Handle("GET /api/purchases", "purchases.view", list)
	a.Handle("POST /api/purchases/quote", "purchases.create|purchases.edit", quote)
	a.Handle("GET /api/purchases/prices", "purchases.view", comparePrices)
	a.Handle("GET /api/purchases/dues", "purchases.view", dues)
	a.Handle("GET /api/purchases/credits", "purchases.view", creditOf)
	a.Handle("GET /api/purchases/{id}", "purchases.view", detail)
	a.Handle("POST /api/purchases", "purchases.create", create)
	a.Handle("PUT /api/purchases/{id}", "purchases.edit", edit)
	a.Handle("POST /api/purchases/{id}/void", "purchases.void", void)
	a.Handle("POST /api/purchases/{id}/payments", "purchases.create|purchases.edit", payLater)
	registerReturns(a)
	registerOrders(a)
}

type item struct {
	ID        int64           `json:"id"` // set on lines kept from the stored document
	ProductID int64           `json:"product_id"`
	UnitID    int64           `json:"unit_id"`
	UnitQty   int64           `json:"unit_qty"`
	Price     int64           `json:"price"`
	Discount  int64           `json:"discount"`
	TaxRate   int64           `json:"tax_rate"`
	LotNo     string          `json:"lot_no"`
	MfgDate   string          `json:"mfg_date"`
	Expiry    string          `json:"expiry_date"`
	Serials   []string        `json:"serials"`
	Prices    map[int64]int64 `json:"prices"` // new sale prices by price level; 1 = retail
}

type input struct {
	DocDate           string         `json:"doc_date"`
	SupplierID        int64          `json:"supplier_id"`
	SupplierInvoiceNo string         `json:"supplier_invoice_no"`
	OrderID           int64          `json:"order_id"`
	WarehouseID       int64          `json:"warehouse_id"`
	InvoiceDiscount   int64          `json:"invoice_discount"`
	Freight           int64          `json:"freight"`
	OtherCost         int64          `json:"other_cost"`
	DueDate           string         `json:"due_date"`
	Note              string         `json:"note"`
	Items             []item         `json:"items"`
	Payments          []core.PayPart `json:"payments"`
	UseCredit         int64          `json:"use_credit"` // at most this much of the supplier's prepayments and credit
	ConfirmDuplicate  bool           `json:"confirm_duplicate"`
	Reason            string         `json:"reason"`
	Version           int64          `json:"version"`
}

// line is an input line together with its product and amounts.
type line struct {
	item
	calcLine
	name        string
	factor, qty int64 // qty in thousandths of the base unit
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func cleanSerials(list []string) []string {
	out := []string{}
	for _, s := range list {
		if s = strings.ToUpper(core.Norm(s)); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func jsonText(v any) string { b, _ := json.Marshal(v); return string(b) }

func parseSerials(r M) []string {
	list := []string{}
	json.Unmarshal([]byte(core.S(r, "serials")), &list)
	return list
}

// prepare looks up the products and works out all amounts. old holds the stored lines by id when a document is edited.
func prepare(c *core.Ctx, in *input, old map[int64]M) ([]line, totals, error) {
	var t totals
	if len(in.Items) == 0 {
		return nil, t, core.Errf("دست‌کم یک کالا به فاکتور اضافه کنید.")
	}
	lines := make([]line, len(in.Items))
	calc := make([]calcLine, len(in.Items))
	for i, it := range in.Items {
		p, err := c.Tx.Row("SELECT id,name,unit_id,is_service,active FROM products WHERE id=?", it.ProductID)
		if err == core.ErrNotFound {
			return nil, t, core.Errf("کالای ردیف %d پیدا نشد.", i+1)
		}
		if err != nil {
			return nil, t, err
		}
		o := old[it.ID]
		if o != nil && core.I(o, "product_id") != it.ProductID {
			o = nil
		}
		if core.I(p, "active") == 0 && o == nil {
			return nil, t, core.Errf("کالای «%s» غیرفعال است.", core.S(p, "name"))
		}
		if it.UnitID == 0 {
			it.UnitID = core.I(p, "unit_id")
		}
		factor := int64(1000)
		if o != nil && core.I(o, "unit_id") == it.UnitID {
			factor = core.I(o, "unit_factor") // the carton size at the time of the purchase
		} else if it.UnitID != core.I(p, "unit_id") {
			if factor, err = c.Tx.Int("SELECT factor FROM product_units WHERE product_id=? AND unit_id=?", it.ProductID, it.UnitID); err != nil {
				return nil, t, err
			}
			if factor == 0 {
				return nil, t, core.Errf("این واحد برای «%s» تعریف نشده است.", core.S(p, "name"))
			}
		}
		if it.UnitQty > maxProduct/factor {
			return nil, t, core.Errf("تعداد «%s» بیش از اندازه بزرگ است.", core.S(p, "name"))
		}
		it.LotNo = strings.TrimSpace(it.LotNo)
		it.Serials = cleanSerials(it.Serials)
		lines[i] = line{item: it, name: core.S(p, "name"), factor: factor, qty: core.MulDiv(it.UnitQty, factor, 1000)}
		calc[i] = calcLine{UnitQty: it.UnitQty, Price: it.Price, Discount: it.Discount, TaxRate: it.TaxRate, Service: core.I(p, "is_service") == 1}
	}
	t, err := calculate(calc, in.InvoiceDiscount, in.Freight, in.OtherCost)
	for i := range lines {
		lines[i].calcLine = calc[i]
		if err == nil && lines[i].qty <= 0 {
			err = core.Errf("تعداد «%s» خیلی کم است.", lines[i].name)
		}
	}
	return lines, t, err
}

func quote(c *core.Ctx) (any, error) {
	var in struct {
		input
		ID int64 `json:"id"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	old, err := c.Tx.Rows("SELECT * FROM purchase_items WHERE purchase_id=?", in.ID)
	if err != nil {
		return nil, err
	}
	lines, t, err := prepare(c, &in.input, byID(old))
	if err != nil {
		return nil, err
	}
	dup, err := duplicate(c, in.SupplierID, in.SupplierInvoiceNo, in.ID)
	if err != nil {
		return nil, err
	}
	items := make([]M, len(lines))
	for i, l := range lines {
		items[i] = M{"qty": l.qty, "gross": l.Gross, "discount": l.calcLine.Discount, "invoice_discount": l.InvoiceDiscount, "net": l.Net, "tax": l.Tax, "extra_cost": l.ExtraCost, "value": l.Value, "unit_cost": core.MulDiv(l.Value, 1000, l.qty)}
	}
	return M{"items": items, "totals": t, "duplicate": dup}, nil
}

func byID(rows []M) map[int64]M {
	m := map[int64]M{}
	for _, r := range rows {
		m[core.I(r, "id")] = r
	}
	return m
}

// invoiceNo makes supplier invoice numbers comparable: Latin digits, no stray spaces, upper case.
func invoiceNo(s string) string { return strings.ToUpper(core.Norm(s)) }

// duplicate finds another live purchase from the supplier with the same invoice number; nil when there is none.
func duplicate(c *core.Ctx, supplier int64, no string, self int64) (any, error) {
	r, err := c.Tx.Row("SELECT id,number,doc_date FROM purchases WHERE supplier_id=? AND supplier_invoice_no<>'' AND supplier_invoice_no=? AND status='posted' AND id<>?", supplier, invoiceNo(no), self)
	if err == core.ErrNotFound {
		return nil, nil
	}
	return r, err
}

// checkHeader validates the header, fills the due date and returns the branch.
func checkHeader(c *core.Ctx, in *input, self int64, oldSupplier int64) (int64, error) {
	if _, err := c.CheckDate(in.DocDate); err != nil {
		return 0, err
	}
	s, err := c.Tx.Row("SELECT name,active,payment_days FROM suppliers WHERE id=?", in.SupplierID)
	if err == core.ErrNotFound {
		return 0, core.Errf("تأمین‌کننده را انتخاب کنید.")
	}
	if err != nil {
		return 0, err
	}
	if core.I(s, "active") == 0 && in.SupplierID != oldSupplier {
		return 0, core.Errf("تأمین‌کنندهٔ «%s» غیرفعال است.", core.S(s, "name"))
	}
	if in.DueDate == "" {
		in.DueDate = core.AddDays(in.DocDate, int(core.I(s, "payment_days")))
	}
	if !core.ValidDate(in.DueDate) || in.DueDate < in.DocDate {
		return 0, core.Errf("سررسید پرداخت نمی‌تواند قبل از تاریخ خرید باشد.")
	}
	in.SupplierInvoiceNo = invoiceNo(in.SupplierInvoiceNo)
	if !in.ConfirmDuplicate {
		d, err := duplicate(c, in.SupplierID, in.SupplierInvoiceNo, self)
		if err != nil {
			return 0, err
		}
		if d != nil {
			return 0, &core.UserError{Status: 409, Msg: "فاکتور شمارهٔ " + in.SupplierInvoiceNo + " این تأمین‌کننده قبلاً در خرید شمارهٔ " + core.S(d.(M), "number") + " ثبت شده است."}
		}
	}
	if in.OrderID != 0 {
		o, err := c.Tx.Row("SELECT number,supplier_id,status FROM purchase_orders WHERE id=?", in.OrderID)
		if err != nil {
			return 0, err
		}
		if core.I(o, "supplier_id") != in.SupplierID {
			return 0, core.Errf("تأمین‌کنندهٔ خرید با سفارش شمارهٔ %d یکی نیست.", core.I(o, "number"))
		}
		if core.S(o, "status") == "cancelled" && self == 0 {
			return 0, core.Errf("سفارش شمارهٔ %d لغو شده است.", core.I(o, "number"))
		}
	}
	for _, it := range in.Items {
		if it.MfgDate != "" && it.Expiry != "" && it.Expiry < it.MfgDate {
			return 0, core.Errf("تاریخ انقضا نمی‌تواند قبل از تاریخ تولید باشد.")
		}
	}
	return c.WarehouseBranch(in.WarehouseID)
}

// freeNumber takes numbers from next until one is not used in table: the pattern and the next number are settings, so a
// number may come up again.
func freeNumber(c *core.Ctx, table string, next func() (any, error)) (any, error) {
	for {
		n, err := next()
		if err != nil {
			return nil, err
		}
		if used, err := c.Tx.Int("SELECT COUNT(*) FROM "+table+" WHERE number=?", n); err != nil || used == 0 {
			return n, err
		}
	}
}

func header(c *core.Ctx, in *input, t totals, branch int64) M {
	return M{"supplier_invoice_no": in.SupplierInvoiceNo, "doc_date": in.DocDate, "supplier_id": in.SupplierID, "order_id": nullID(in.OrderID), "branch_id": branch, "warehouse_id": in.WarehouseID,
		"gross": t.Gross, "item_discount": t.ItemDiscount, "invoice_discount": t.InvoiceDiscount, "tax": t.Tax, "freight": t.Freight, "other_cost": t.OtherCost, "total": t.Total,
		"due_date": in.DueDate, "note": strings.TrimSpace(in.Note), "updated_at": c.Stamp()}
}

func create(c *core.Ctx) (any, error) {
	var in input
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	branch, err := checkHeader(c, &in, 0, 0)
	if err != nil {
		return nil, err
	}
	lines, t, err := prepare(c, &in, nil)
	if err != nil {
		return nil, err
	}
	m := header(c, &in, t, branch)
	if m["number"], err = freeNumber(c, "purchases", func() (any, error) {
		return c.DocNumber("purchase", c.Setting("purchase_number_format"), in.DocDate)
	}); err != nil {
		return nil, err
	}
	m["user_id"], m["created_at"] = c.UserID(), c.Stamp()
	id, err := c.Tx.Insert("purchases", m)
	if err != nil {
		return nil, err
	}
	if err := store(c, id, &in, lines, nil, nil); err != nil {
		return nil, err
	}
	snap, err := snapshot(c, id)
	if err != nil {
		return nil, err
	}
	c.Audit("create", "purchase", id, "ثبت خرید شمارهٔ "+core.S(m, "number"), nil, snap)
	return M{"id": id, "number": m["number"]}, nil
}

// load returns a posted purchase the user may change.
func load(c *core.Ctx, id int64) (M, error) {
	p, err := c.Tx.Row("SELECT * FROM purchases WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(p, "branch_id")); err != nil {
		return nil, err
	}
	if core.S(p, "status") != "posted" {
		return nil, core.Errf("خرید شمارهٔ %s باطل شده است و تغییر نمی‌کند.", core.S(p, "number"))
	}
	return p, nil
}

func snapshot(c *core.Ctx, id int64) (M, error) {
	p, err := c.Tx.Row("SELECT p.*,s.name AS supplier_name,w.name AS warehouse_name FROM purchases p JOIN suppliers s ON s.id=p.supplier_id JOIN warehouses w ON w.id=p.warehouse_id WHERE p.id=?", id)
	if err != nil {
		return nil, err
	}
	p["items"], err = c.Tx.Rows("SELECT i.*,x.name AS product_name,u.name AS unit_name FROM purchase_items i JOIN products x ON x.id=i.product_id JOIN units u ON u.id=i.unit_id WHERE i.purchase_id=? ORDER BY i.line_no", id)
	return p, err
}

var errStale = &core.UserError{Status: 409, Msg: "این سند همین حالا جای دیگری تغییر کرده است؛ صفحه را دوباره باز کنید."}

func edit(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in input
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := c.Need("products.cost"); err != nil { // without it the form cannot show the prices it would save
		return nil, err
	}
	p, err := load(c, id)
	if err != nil {
		return nil, err
	}
	if in.Version != 0 && in.Version != core.I(p, "version") {
		return nil, errStale
	}
	oldSupplier := core.I(p, "supplier_id")
	branch, err := checkHeader(c, &in, id, oldSupplier)
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Rows("SELECT i.*,x.name AS product_name,"+returnedSQL+" AS returned FROM purchase_items i JOIN products x ON x.id=i.product_id WHERE i.purchase_id=?", id)
	if err != nil {
		return nil, err
	}
	lines, t, err := prepare(c, &in, byID(old))
	if err != nil {
		return nil, err
	}
	if err := checkReturned(c, id, old, lines, in.SupplierID != oldSupplier); err != nil {
		return nil, err
	}
	before, err := snapshot(c, id)
	if err != nil {
		return nil, err
	}
	if err := c.SaveVersion("purchase", id, core.I(p, "version"), before, in.Reason); err != nil {
		return nil, err
	}
	if err := c.ReverseDoc("purchase", id, "ویرایش", core.ReverseOpts{SkipStock: true}); err != nil {
		return nil, err
	}
	if in.SupplierID != oldSupplier { // the old supplier's credit cannot settle the new supplier's invoice
		if err := release(c, p, core.I(p, "total")); err != nil {
			return nil, err
		}
	}
	m := header(c, &in, t, branch)
	m["version"] = core.I(p, "version") + 1
	if err := c.Tx.Update("purchases", id, m); err != nil {
		return nil, err
	}
	if in.SupplierID != oldSupplier {
		if err := movePayments(c, id, in.SupplierID); err != nil {
			return nil, err
		}
	}
	if err := store(c, id, &in, lines, p, old); err != nil {
		return nil, err
	}
	after, err := snapshot(c, id)
	if err != nil {
		return nil, err
	}
	c.Audit("edit", "purchase", id, "ویرایش خرید شمارهٔ "+core.S(p, "number"), before, after)
	return M{"id": id, "number": p["number"], "version": m["version"]}, nil
}

// checkReturned refuses changes that contradict goods already returned to the supplier.
func checkReturned(c *core.Ctx, id int64, old []M, lines []line, newSupplier bool) error {
	kept := map[int64]line{}
	for _, l := range lines {
		if _, twice := kept[l.ID]; twice && l.ID != 0 {
			return core.Errf("یک ردیف دو بار فرستاده شده است؛ صفحه را دوباره باز کنید.")
		}
		kept[l.ID] = l
	}
	ids := byID(old)
	for i, l := range lines {
		if l.ID != 0 && ids[l.ID] == nil {
			return core.Errf("ردیف %d مال این فاکتور نیست؛ صفحه را دوباره باز کنید.", i+1)
		}
	}
	for _, o := range old {
		r := core.I(o, "returned")
		if r == 0 {
			continue
		}
		name := core.S(o, "product_name")
		if newSupplier {
			return core.Errf("بخشی از این خرید برگشت داده شده است؛ برای عوض کردن تأمین‌کننده اول برگشت‌ها را باطل کنید.")
		}
		l, ok := kept[core.I(o, "id")]
		if !ok || l.ProductID != core.I(o, "product_id") {
			return core.Errf("بخشی از «%s» به تأمین‌کننده برگشت داده شده است و این ردیف حذف یا عوض نمی‌شود.", name)
		}
		if l.qty < r {
			return core.Errf("از «%s» تعداد %s برگشت داده شده است؛ تعداد خرید نمی‌تواند کمتر از آن باشد.", name, core.QtyText(r))
		}
	}
	return nil
}

// store saves the lines, moves the stock, posts the ledger and settles the invoice. was and old are the header and
// lines before an edit.
func store(c *core.Ctx, id int64, in *input, lines []line, was M, old []M) error {
	if err := moveStock(c, id, in, lines, was, old); err != nil {
		return err
	}
	p, err := c.Tx.Row("SELECT * FROM purchases WHERE id=?", id)
	if err != nil {
		return err
	}
	var goods, services int64
	products := []int64{}
	for _, l := range lines {
		products = append(products, l.ProductID)
		if l.Service {
			services += l.Value
		} else {
			goods += l.Value
		}
	}
	sup := core.Party{Type: "supplier", ID: in.SupplierID}
	if _, err := c.Post(core.Entry{Date: in.DocDate, Desc: "خرید شمارهٔ " + core.S(p, "number"), SourceType: "purchase", SourceID: id, BranchID: core.I(p, "branch_id"),
		Lines: []core.Line{core.Dr("inventory", goods), core.Dr("exp_misc", services), core.Dr("vat_in", core.I(p, "tax")), core.Cr("ap", core.I(p, "total"), sup)}}); err != nil {
		return err
	}
	if was != nil {
		if err := resettle(c, p); err != nil {
			return err
		}
	}
	if in.UseCredit > 0 {
		if err := applyCredit(c, p, in.UseCredit, false); err != nil {
			return err
		}
	}
	date := in.DocDate
	if was != nil {
		date = c.Today()
	}
	if err := pay(c, p, in.Payments, date); err != nil {
		return err
	}
	for _, l := range lines {
		if err := setSalePrices(c, l, core.S(p, "number")); err != nil {
			return err
		}
	}
	orders := []int64{in.OrderID, core.I(was, "order_id")}
	for _, o := range old {
		products = append(products, core.I(o, "product_id"))
	}
	return afterChange(c, products, orders, core.S(p, "number"))
}

// afterChange refreshes what is derived from the posted purchases: last purchase prices and order progress.
func afterChange(c *core.Ctx, products, orders []int64, number string) error {
	slices.Sort(products)
	for _, p := range slices.Compact(products) {
		if err := refreshPurchasePrice(c, p, number); err != nil {
			return err
		}
	}
	slices.Sort(orders)
	for _, o := range slices.Compact(orders) {
		if err := syncOrder(c, o); err != nil {
			return err
		}
	}
	return nil
}

func moveStock(c *core.Ctx, id int64, in *input, lines []line, was M, old []M) error {
	oldByID, kept := byID(old), map[int64]line{}
	for _, l := range lines {
		kept[l.ID] = l
	}
	// First take back everything that changes and is still untouched, so that a serial may move from one line to another.
	live := map[int64]int64{} // line id -> inbound movement that is still valid
	for _, o := range old {
		lid := core.I(o, "id")
		mv, err := c.Tx.Row(`SELECT m.id,l.qty_in-l.qty_left AS used FROM stock_movements m JOIN stock_layers l ON l.movement_id=m.id
			WHERE m.source_type='purchase' AND m.source_id=? AND m.line_id=? AND m.kind='purchase' AND NOT EXISTS(SELECT 1 FROM stock_movements r WHERE r.reversal_of=m.id)`, id, lid)
		if err == core.ErrNotFound {
			continue // a service
		}
		if err != nil {
			return err
		}
		l, stays := kept[lid]
		stays = stays && !l.Service
		if stays && (sameGoods(o, l) && core.S(was, "doc_date") == in.DocDate && core.I(was, "warehouse_id") == in.WarehouseID || core.I(mv, "used") > 0) {
			live[lid] = core.I(mv, "id")
			continue
		}
		if err := c.StockReverse(core.I(mv, "id"), "", "ویرایش خرید"); err != nil {
			return err
		}
	}
	var first int64
	for i, l := range lines {
		m := M{"purchase_id": id, "line_no": i + 1, "product_id": l.ProductID, "unit_id": l.UnitID, "unit_factor": l.factor, "unit_qty": l.item.UnitQty, "qty": l.qty, "price": l.item.Price, "gross": l.Gross, "discount": l.item.Discount,
			"invoice_discount": l.InvoiceDiscount, "tax_rate": l.item.TaxRate, "tax": l.Tax, "net": l.Net, "extra_cost": l.ExtraCost, "value": l.Value, "lot_no": l.LotNo, "mfg_date": l.MfgDate, "expiry_date": l.Expiry, "serials": jsonText(l.Serials)}
		var err error
		lid := l.ID
		if lid == 0 {
			lid, err = c.Tx.Insert("purchase_items", m)
		} else {
			err = c.Tx.Update("purchase_items", lid, m)
		}
		if err != nil {
			return err
		}
		if i == 0 {
			first = lid
		}
		if l.Service {
			continue
		}
		mv := core.StockMove{Date: in.DocDate, Kind: "purchase", ProductID: l.ProductID, WarehouseID: in.WarehouseID, Qty: l.qty, Value: l.Value, SourceType: "purchase", SourceID: id, LineID: lid, Lot: l.LotNo, Mfg: l.MfgDate, Expiry: l.Expiry, Serials: l.Serials}
		if live[lid] == 0 {
			_, err = c.StockIn(mv)
		} else if !sameGoods(oldByID[lid], l) || core.I(was, "warehouse_id") != in.WarehouseID || core.S(was, "doc_date") != in.DocDate {
			_, err = c.StockReplaceIn(live[lid], mv)
		}
		if err != nil {
			return err
		}
	}
	for _, o := range old {
		if _, ok := kept[core.I(o, "id")]; ok {
			continue
		}
		// A voided return may still point at this line; its own row keeps product, quantity and amounts.
		if _, err := c.Tx.Exec("UPDATE purchase_return_items SET purchase_item_id=? WHERE purchase_item_id=?", first, o["id"]); err != nil {
			return err
		}
		if _, err := c.Tx.Exec("DELETE FROM purchase_items WHERE id=?", o["id"]); err != nil {
			return err
		}
	}
	return nil
}

func sameGoods(o M, l line) bool {
	return core.I(o, "product_id") == l.ProductID && core.I(o, "qty") == l.qty && core.I(o, "value") == l.Value && core.S(o, "lot_no") == l.LotNo &&
		core.S(o, "mfg_date") == l.MfgDate && core.S(o, "expiry_date") == l.Expiry && slices.Equal(parseSerials(o), l.Serials)
}

func logPrice(c *core.Ctx, product int64, field string, old, price int64, reason string) error {
	_, err := c.Tx.Insert("price_history", M{"product_id": product, "field": field, "old_price": old, "new_price": price, "at": c.Stamp(), "user_id": c.UserID(), "reason": reason})
	return err
}

func setSalePrices(c *core.Ctx, l line, number string) error {
	for level, price := range l.Prices {
		if price <= 0 {
			return core.Errf("قیمت فروش «%s» باید بیشتر از صفر باشد.", l.name)
		}
		if err := c.Need("products.edit"); err != nil {
			return err
		}
		field := "sale_price"
		q, args := "SELECT sale_price FROM products WHERE id=?", []any{l.ProductID}
		if level != 1 {
			field = "level:" + core.JSONInt(level)
			q, args = "SELECT price FROM product_prices WHERE product_id=? AND level_id=?", []any{l.ProductID, level}
		}
		old, err := c.Tx.Int(q, args...)
		if err != nil {
			return err
		}
		if old == price {
			continue
		}
		if level == 1 {
			err = c.Tx.Update("products", l.ProductID, M{"sale_price": price, "updated_at": c.Stamp()})
		} else {
			_, err = c.Tx.Exec("INSERT INTO product_prices(product_id,level_id,price) VALUES(?,?,?) ON CONFLICT(product_id,level_id) DO UPDATE SET price=excluded.price", l.ProductID, level, price)
		}
		if err != nil {
			return err
		}
		if err := logPrice(c, l.ProductID, field, old, price, "خرید شمارهٔ "+number); err != nil {
			return err
		}
	}
	return nil
}

// refreshPurchasePrice sets the product's purchase price to the net unit price of its latest posted purchase.
func refreshPurchasePrice(c *core.Ctx, product int64, number string) error {
	r, err := c.Tx.Row(`SELECT i.net,i.qty,x.purchase_price FROM purchase_items i JOIN purchases p ON p.id=i.purchase_id AND p.status='posted' JOIN products x ON x.id=i.product_id
		WHERE i.product_id=? AND i.net>0 ORDER BY p.doc_date DESC,p.id DESC,i.line_no DESC LIMIT 1`, product)
	if err == core.ErrNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	price, old := core.MulDiv(core.I(r, "net"), 1000, core.I(r, "qty")), core.I(r, "purchase_price")
	if price == old {
		return nil
	}
	if err := c.Tx.Update("products", product, M{"purchase_price": price, "updated_at": c.Stamp()}); err != nil {
		return err
	}
	return logPrice(c, product, "purchase_price", old, price, "خرید شمارهٔ "+number)
}

func void(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct{ Reason, Payments string } // payments: "void" cancels this purchase's own payments, else they stay as credit
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Reason) == "" {
		return nil, core.Errf("دلیل ابطال را بنویسید.")
	}
	p, err := load(c, id)
	if err != nil {
		return nil, err
	}
	number := core.S(p, "number")
	if n, err := c.Tx.Int("SELECT number FROM purchase_returns WHERE purchase_id=? AND status='posted' LIMIT 1", id); err != nil || n != 0 {
		if err == nil {
			err = core.Errf("برای این خرید برگشت شمارهٔ %d ثبت شده است؛ اول آن برگشت را باطل کنید.", n)
		}
		return nil, err
	}
	before, err := snapshot(c, id)
	if err != nil {
		return nil, err
	}
	if err := c.SaveVersion("purchase", id, core.I(p, "version"), before, in.Reason); err != nil {
		return nil, err
	}
	if err := release(c, p, core.I(p, "total")); err != nil {
		return nil, err
	}
	if in.Payments == "void" {
		if err := c.Need("treasury.edit"); err != nil {
			return nil, err
		}
		if err := voidOwn(c, "payment", "purchase", id, in.Reason); err != nil {
			return nil, err
		}
	}
	if err := c.ReverseDoc("purchase", id, in.Reason, core.ReverseOpts{}); err != nil {
		return nil, err
	}
	if err := c.Tx.Update("purchases", id, M{"status": "void", "void_reason": in.Reason, "updated_at": c.Stamp()}); err != nil {
		return nil, err
	}
	products := []int64{}
	for _, i := range before["items"].([]M) {
		products = append(products, core.I(i, "product_id"))
	}
	c.Audit("void", "purchase", id, "ابطال خرید شمارهٔ "+number+": "+in.Reason, before, nil)
	return nil, afterChange(c, products, []int64{core.I(p, "order_id")}, number)
}
