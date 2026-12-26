package sales

import (
	"encoding/json"
	"fmt"

	"tebyar/internal/core"
)

// line is one invoice row while it is being worked out.
type line struct {
	in                 itemIn
	name               string
	service, expiry    bool
	base, factor, qty  int64 // base unit id; base thousandths per unit; quantity in base thousandths
	defPrice, defRate  int64
	stock              int64 // left in the warehouse for this row
	id, cost, taxRate  int64
	hintQty, hintValue int64
	serialsJSON        string
	auto               bool  // no discount was typed
	off                int64 // the automatic discount
	rule               rule  // that gave it; zero when it is the normal rate
	rate               any   // the automatic discount as a rate, for display; nil when it is an amount
}

type pay struct {
	core.PayPart
	receipt int64 // the existing receipt this part keeps
	usable  int64 // what is left of it for this invoice
}

// doc is one invoice on its way from the page to the books.
type doc struct {
	c           *core.Ctx
	in          saleIn
	id          int64
	old         M // nil for a new invoice
	oldItems    []M
	was         *undone // nil unless a posted invoice is edited
	number      string
	branch      int64
	customer    M
	balance     int64 // of the customer, without this invoice
	level       int64
	levelLocked bool
	unit        int64
	lines       []*line
	calc        Calc
	pays        []pay
	stale       []M // own receipts that no longer match
	credits     []credit
	creditTotal int64
	plan        []Installment
	warnings    []warning
}

func (d *doc) status() string {
	if d.in.Draft {
		return "draft"
	}
	return "posted"
}

func (d *doc) title() string {
	if d.in.Draft {
		return "پیش‌فاکتور " + d.number
	}
	return "فاکتور فروش " + d.number
}

func (d *doc) warn(key, text string) { d.warnings = append(d.warnings, warning{key, text}) }

// prepare reads the input, takes an old posted version back and works out every number. It stores nothing of the new version.
func prepare(c *core.Ctx, id int64, in saleIn) (*doc, error) {
	if in.Draft { // a pre-invoice has prices only; how it is paid is decided when it becomes an invoice
		in.Installment, in.RedeemPoints = nil, 0
	}
	d := &doc{c: c, in: in, id: id, unit: roundUnit(c)}
	if id != 0 {
		if err := d.open(); err != nil {
			return nil, err
		}
	}
	if d.in.DocDate == "" {
		d.in.DocDate = c.Today()
	}
	if _, err := c.CheckDate(d.in.DocDate); err != nil {
		return nil, err
	}
	var err error
	if d.branch, err = c.WarehouseBranch(d.in.WarehouseID); err != nil {
		return nil, err
	}
	for _, f := range []func() error{d.loadCustomer, d.loadLines, d.loadPays, d.compute} {
		if err := f(); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d *doc) open() (err error) {
	c := d.c
	if d.old, err = loadSale(c, d.id); err != nil {
		return err
	}
	d.number = core.S(d.old, "number")
	posted := core.S(d.old, "status") == "posted"
	switch {
	case core.S(d.old, "status") == "void":
		return core.Errf("فاکتور باطل‌شده ویرایش نمی‌شود. می‌توانید از آن کپی بگیرید.")
	case d.in.Version != 0 && d.in.Version != core.I(d.old, "version"):
		return core.Errf("این فاکتور همین حالا در جای دیگری تغییر کرده است. صفحه را دوباره باز کنید.")
	case posted && d.in.Draft:
		return core.Errf("فاکتور ثبت‌شده را نمی‌توان پیش‌فاکتور کرد.")
	case posted:
		if err := c.Need("sales.edit"); err != nil {
			return err
		}
	}
	if d.oldItems, err = c.Tx.Rows("SELECT * FROM sale_items WHERE sale_id=? ORDER BY line_no", d.id); err != nil {
		return err
	}
	if posted {
		d.was, err = undo(c, d.old, d.in.Reason)
	}
	return err
}

func (d *doc) loadCustomer() (err error) {
	if d.in.CustomerID == 0 {
		d.level = d.in.PriceLevelID
		return nil
	}
	d.customer, err = d.c.Tx.Row("SELECT t.*,g.discount_rate AS group_discount_rate,g.price_level_id AS group_price_level_id FROM customers t LEFT JOIN customer_groups g ON g.id=t.group_id WHERE t.id=?", d.in.CustomerID)
	if err != nil {
		return core.Errf("مشتری انتخاب‌شده پیدا نشد.")
	}
	if core.I(d.customer, "active") == 0 && core.I(d.old, "customer_id") != d.in.CustomerID {
		return core.Errf("مشتری «%s» غیرفعال است.", core.S(d.customer, "name"))
	}
	d.level = d.in.PriceLevelID
	for _, k := range []string{"group_price_level_id", "price_level_id"} { // the customer's own level wins
		if v := core.I(d.customer, k); v != 0 {
			d.level, d.levelLocked = v, true
		}
	}
	d.balance, err = d.c.PartyBalance(party(d.in.CustomerID))
	if d.was != nil && err == nil {
		for _, r := range d.was.receipts {
			if core.I(r, "party_id") == d.in.CustomerID {
				d.balance += core.I(r, "amount")
			}
		}
	}
	return err
}

func (d *doc) loadLines() error {
	if len(d.in.Items) == 0 {
		return core.Errf("هنوز کالایی در فاکتور نیست.")
	}
	left := map[int64]int64{}
	pool := map[int64][2]int64{} // product -> quantity and cost it left the warehouse with before this edit
	if d.was != nil && core.I(d.old, "warehouse_id") == d.in.WarehouseID {
		for _, it := range d.oldItems {
			v := pool[core.I(it, "product_id")]
			pool[core.I(it, "product_id")] = [2]int64{v[0] + core.I(it, "qty"), v[1] + core.I(it, "cost")}
		}
	}
	taken := map[int64]int64{} // stock layer -> used by earlier rows
	for i, in := range d.in.Items {
		l, err := d.loadLine(in)
		if err != nil {
			return rowErr(i, err)
		}
		d.lines = append(d.lines, l)
		if l.service {
			continue
		}
		stock, seen := left[in.ProductID]
		if !seen {
			if stock, _, err = d.c.StockBalance(in.ProductID, d.in.WarehouseID); err != nil {
				return err
			}
		}
		l.stock, left[in.ProductID] = stock, stock-l.qty
		if v := pool[in.ProductID]; v[0] > 0 {
			l.hintQty = min(v[0], l.qty)
			l.hintValue = core.MulDiv(v[1], l.hintQty, v[0])
			pool[in.ProductID] = [2]int64{v[0] - l.hintQty, v[1] - l.hintValue}
		}
		if l.expiry && !d.in.Draft {
			if err := d.checkExpiry(l, taken); err != nil {
				return err
			}
		}
	}
	return nil
}

func rowErr(i int, err error) error {
	if u, ok := err.(*core.UserError); ok {
		return &core.UserError{Status: u.Status, Msg: fmt.Sprintf("ردیف %d: %s", i+1, u.Msg)}
	}
	return err
}

func (d *doc) loadLine(in itemIn) (*line, error) {
	c := d.c
	p, err := c.Tx.Row("SELECT * FROM products WHERE id=?", in.ProductID)
	if err != nil {
		return nil, core.Errf("کالای انتخاب‌شده پیدا نشد.")
	}
	l := &line{in: in, name: core.S(p, "name"), service: core.I(p, "is_service") == 1, expiry: core.I(p, "track_expiry") == 1, base: core.I(p, "unit_id"), factor: 1000}
	var old, was M // the same product and unit in the version being edited; the very row, if its discount was automatic
	for _, it := range d.oldItems {
		if core.I(it, "id") == in.ID && core.I(it, "product_id") == in.ProductID && core.I(it, "discount_auto") == 1 {
			was = it
		}
		if core.I(it, "product_id") == in.ProductID && (old == nil || core.I(it, "unit_id") == in.UnitID) {
			old = it
		}
	}
	if core.I(p, "active") == 0 && old == nil {
		return nil, core.Errf("کالای «%s» غیرفعال است.", l.name)
	}
	if in.UnitID == 0 {
		l.in.UnitID = l.base
	} else if in.UnitID != l.base {
		if l.factor, err = c.Tx.Int("SELECT factor FROM product_units WHERE product_id=? AND unit_id=?", in.ProductID, in.UnitID); err != nil {
			return nil, err
		}
		if l.factor == 0 && core.I(old, "unit_id") == in.UnitID {
			l.factor = core.I(old, "unit_factor")
		}
		if l.factor == 0 {
			return nil, core.Errf("این واحد برای «%s» تعریف نشده است.", l.name)
		}
	}
	if in.UnitQty <= 0 || in.UnitQty > 1_000_000_000 {
		return nil, core.Errf("تعداد «%s» را درست وارد کنید.", l.name)
	}
	if l.qty = core.MulDiv(in.UnitQty, l.factor, 1000); l.qty <= 0 || l.qty > 1_000_000_000_000 {
		return nil, core.Errf("تعداد «%s» را درست وارد کنید.", l.name)
	}
	if l.in.Serials == nil {
		l.in.Serials = []string{}
	}
	b, _ := json.Marshal(l.in.Serials)
	l.serialsJSON = string(b)

	base := core.I(p, "sale_price")
	if d.level > 1 {
		v, err := c.Tx.Int("SELECT price FROM product_prices WHERE product_id=? AND level_id=?", in.ProductID, d.level)
		if err != nil {
			return nil, err
		}
		if v > 0 {
			base = v
		}
	}
	l.defPrice = share(base, l.factor, 1000, d.unit)
	l.defRate = max(core.I(p, "discount_rate"), core.I(d.customer, "discount_rate"), core.I(d.customer, "group_discount_rate"))
	k := Line{Price: l.defPrice, UnitQty: in.UnitQty}
	if in.Price != nil {
		k.Price = *in.Price
		same := old != nil && core.I(old, "unit_id") == l.in.UnitID && core.I(old, "price") == k.Price
		if k.Price != l.defPrice && !same && !c.Can("sales.price") {
			return nil, core.Errf("شما اجازهٔ تغییر قیمت «%s» را ندارید.", l.name)
		}
	}
	if err := d.autoDiscount(l, p, was, k.Price); err != nil {
		return nil, err
	}
	switch {
	case in.DiscountRate != nil:
		k.Rate = in.DiscountRate
	case in.Discount != nil:
		k.Discount = *in.Discount
	default:
		l.auto, k.Discount = true, l.off
	}
	if !l.auto && !c.Can("sales.discount") {
		gross := core.LineAmount(k.Price, k.UnitQty)
		want, allowed := k.Discount, l.off
		if k.Rate != nil {
			want = core.Rate(gross, *k.Rate)
		}
		// What a rule gave belongs to its quantity: it is no permission to give the same share on another one.
		if old != nil && (old["discount_rule_id"] == nil || core.I(old, "unit_qty") == in.UnitQty) {
			allowed = max(allowed, core.MulDiv(core.I(old, "discount"), gross, core.I(old, "gross")))
		}
		if want > allowed+d.unit {
			return nil, core.Errf("شما اجازهٔ تخفیف دادن روی «%s» را ندارید.", l.name)
		}
	}
	if c.Setting("tax_enabled") == "1" {
		k.TaxRate = c.SettingInt("tax_rate")
		if p["tax_rate"] != nil {
			k.TaxRate = core.I(p, "tax_rate")
		}
	}
	if d.was != nil && old != nil {
		k.TaxRate = core.I(old, "tax_rate") // an edit keeps the tax rate the invoice was issued with
	}
	d.calc.Lines = append(d.calc.Lines, k)
	return l, nil
}

// checkExpiry warns before expired goods are sold. When no batch was chosen and the oldest one has expired,
// the first good batch that covers the row is taken instead.
func (d *doc) checkExpiry(l *line, taken map[int64]int64) error {
	layers, err := d.c.Tx.Rows("SELECT id,lot_no,expiry_date,qty_left FROM stock_layers WHERE product_id=? AND warehouse_id=? AND qty_left>0 ORDER BY expiry_date,id", l.in.ProductID, d.in.WarehouseID)
	if err != nil {
		return err
	}
	walk := func(lot string, note bool) (expired bool) {
		need := l.qty
		for _, y := range layers {
			free := core.I(y, "qty_left") - taken[core.I(y, "id")]
			if need == 0 || free <= 0 || lot != "" && core.S(y, "lot_no") != lot {
				continue
			}
			n := min(need, free)
			need -= n
			expired = expired || core.S(y, "expiry_date") < d.in.DocDate
			if note {
				taken[core.I(y, "id")] += n
			}
		}
		return expired || need > 0
	}
	if l.in.LotNo == "" && walk("", false) {
		for _, y := range layers {
			if lot := core.S(y, "lot_no"); lot != "" && !walk(lot, false) {
				l.in.LotNo = lot
				break
			}
		}
	}
	if walk(l.in.LotNo, true) && l.stock >= l.qty {
		d.warn("expired", fmt.Sprintf("تاریخ مصرف «%s» گذشته است.", l.name))
	}
	return nil
}

// loadPays pairs the wanted payments with the receipts the invoice already has.
func (d *doc) loadPays() error {
	var own []M
	if d.was != nil {
		own = d.was.receipts
	}
	free := func(r M) (int64, error) { // a receipt may also have settled another invoice
		if s := core.S(r, "check_status"); s == "bounced" || s == "void" {
			return 0, nil
		}
		n, err := d.c.Tx.Int("SELECT SUM(amount) FROM allocations WHERE by_type='receipt' AND by_id=?", r["id"])
		return core.I(r, "amount") - n, err
	}
	keep := func(r M) error {
		n, err := free(r)
		d.pays = append(d.pays, pay{PayPart: partOf(r), receipt: core.I(r, "id"), usable: n})
		return err
	}
	if d.in.Draft {
		if d.in.Payments != nil && len(*d.in.Payments) > 0 {
			return core.Errf("برای پیش‌فاکتور دریافتی ثبت نمی‌شود. آن را به فاکتور تبدیل کنید یا بیعانه بگیرید.")
		}
		return nil
	}
	if d.in.Payments == nil {
		for _, r := range own {
			if d.fits(r) {
				if err := keep(r); err != nil {
					return err
				}
				continue
			}
			d.stale = append(d.stale, r)
			d.pays = append(d.pays, pay{PayPart: partOf(r), usable: core.I(r, "amount")})
		}
		return nil
	}
	used := map[int64]bool{}
next:
	for _, w := range *d.in.Payments {
		if w.Amount == 0 {
			continue
		}
		if w.Amount < 0 || w.Amount > maxAmount {
			return core.Errf("مبلغ دریافتی درست نیست.")
		}
		for _, r := range own {
			if !used[core.I(r, "id")] && d.fits(r) && samePart(w, partOf(r)) {
				used[core.I(r, "id")] = true
				if err := keep(r); err != nil {
					return err
				}
				continue next
			}
		}
		d.pays = append(d.pays, pay{PayPart: w, usable: w.Amount})
	}
	for _, r := range own {
		if !used[core.I(r, "id")] {
			d.stale = append(d.stale, r)
		}
	}
	return nil
}

// fits tells whether a receipt can stay as it is: same customer, and the date did not move with the invoice.
// A cheque that has been worked on keeps its own date.
func (d *doc) fits(r M) bool {
	moved := core.S(r, "doc_date") == core.S(d.old, "doc_date") && d.in.DocDate != core.S(d.old, "doc_date")
	busy := core.S(r, "method") == "check" && core.S(r, "check_status") != "open"
	return core.I(r, "party_id") == d.in.CustomerID && (!moved || busy)
}

func partOf(r M) core.PayPart {
	p := core.PayPart{Method: core.S(r, "method"), FundType: core.S(r, "fund_type"), FundID: core.I(r, "fund_id"), Amount: core.I(r, "amount"), TrackingNo: core.S(r, "tracking_no")}
	if p.Method == "check" {
		p.Check = &core.CheckInput{Number: core.S(r, "check_number"), SayadID: core.S(r, "sayad_id"), IssueDate: core.S(r, "issue_date"), DueDate: core.S(r, "check_due"),
			BankName: core.S(r, "bank_name"), BankBranch: core.S(r, "bank_branch"), OwnerName: core.S(r, "owner_name")}
	}
	return p
}

func samePart(a, b core.PayPart) bool {
	if a.Method != b.Method || a.Amount != b.Amount || a.TrackingNo != b.TrackingNo {
		return false
	}
	if a.Method != "check" {
		return a.FundID == b.FundID
	}
	if a.Check == nil {
		return false
	}
	x, y := *a.Check, *b.Check
	if x.IssueDate == "" {
		x.IssueDate = y.IssueDate
	}
	return x == y
}

func (d *doc) compute() (err error) {
	k := &d.calc
	k.RoundUnit, k.Discount, k.Rate, k.Extra = d.unit, d.in.Discount, d.in.DiscountRate, d.in.Extra
	if d.in.RedeemPoints != 0 {
		if err := d.checkRedeem(); err != nil {
			return err
		}
		k.Points = d.in.RedeemPoints * d.c.SettingInt("loyalty_point_value")
	}
	for _, p := range d.pays {
		k.Paid += p.usable
	}
	if d.in.CustomerID != 0 && !d.in.Draft {
		var prev map[string]int64
		if d.was != nil {
			prev = d.was.settled
		}
		more := d.in.UseCredit != nil && *d.in.UseCredit
		if d.credits, d.creditTotal, err = credits(d.c, d.in.CustomerID, d.id, d.balance, prev, true); err != nil {
			return err
		}
		k.Credit = d.creditTotal
		if !more {
			d.credits, k.Credit, err = nil, 0, nil
			if d.in.UseCredit == nil {
				d.credits, k.Credit, err = credits(d.c, d.in.CustomerID, d.id, d.balance, prev, false)
			}
		}
		if err != nil {
			return err
		}
	}
	if p := d.in.Installment; p != nil {
		k.Fee, k.FeeRate = p.Fee, p.FeeRate
	}
	if err := k.Run(); err != nil {
		return err
	}
	if k.Discount > 0 && !d.c.Can("sales.discount") && k.Discount > d.oldDiscount() {
		return core.Errf("شما اجازهٔ تخفیف دادن روی فاکتور را ندارید.")
	}
	if d.in.Installment != nil {
		return d.makePlan()
	}
	return nil
}

// oldDiscount is the discount the edited invoice already had, without the value of points.
func (d *doc) oldDiscount() int64 { return core.I(d.old, "invoice_discount") }

func (d *doc) checkRedeem() error {
	have := core.I(d.customer, "points")
	switch {
	case d.in.CustomerID == 0:
		return core.Errf("برای استفاده از امتیاز، مشتری را انتخاب کنید.")
	case d.c.Setting("loyalty_enabled") != "1":
		return core.Errf("باشگاه مشتریان فعال نیست.")
	case d.in.RedeemPoints < 0 || d.in.RedeemPoints > have:
		return core.Errf("این مشتری %d امتیاز دارد.", max(have, 0))
	}
	return nil
}

func (d *doc) makePlan() (err error) {
	in := d.in.Installment
	if d.in.CustomerID == 0 {
		return core.Errf("برای فروش قسطی مشتری را انتخاب کنید.")
	}
	if d.calc.Remaining <= 0 {
		return core.Errf("مبلغی برای قسط‌بندی نمانده است. پیش‌پرداخت باید کمتر از مبلغ فاکتور باشد.")
	}
	if len(in.Rows) > 0 {
		d.plan = in.Rows
		return checkPlan(in.Rows, d.calc.Remaining, d.in.DocDate)
	}
	if d.plan, err = Plan(d.calc.Remaining, in.Count, in.FirstDue, in.Interval, d.unit); err != nil {
		return err
	}
	return checkPlan(d.plan, d.calc.Remaining, d.in.DocDate)
}

// quote is the answer for the page.
func (d *doc) quote() M {
	k := d.calc
	items := []M{}
	for i, l := range d.lines {
		r := k.Lines[i]
		m := M{"product_id": l.in.ProductID, "unit_id": l.in.UnitID, "price": r.Price, "default_price": l.defPrice, "gross": r.Gross, "discount": r.Discount,
			"invoice_discount": r.InvoiceDiscount, "net": r.Net, "tax_rate": r.TaxRate, "tax": r.Tax, "total": r.Gross - r.Discount, "lot_no": l.in.LotNo, "qty": l.qty, "service": l.service}
		if l.auto {
			m["discount_rate"], m["discount_rule"] = l.rate, l.rule.name
		}
		if !l.service {
			m["stock"], m["short"] = l.stock, l.stock < l.qty
		}
		items = append(items, m)
	}
	out := M{"items": items, "gross": k.Gross, "item_discount": k.ItemDiscount, "invoice_discount": k.InvoiceDiscount, "points_value": k.Points, "tax": k.Tax, "extra": k.Extra, "installment_fee": k.Fee,
		"total": k.Total, "paid": k.Paid, "credit_used": k.CreditUsed, "remaining": k.Remaining, "price_level_id": nullID(d.level), "price_level_locked": d.levelLocked, "warnings": d.warnings, "plan": d.plan}
	if d.warnings == nil {
		out["warnings"] = []warning{}
	}
	if d.customer != nil {
		out["customer"] = M{"id": d.in.CustomerID, "name": d.customer["name"], "balance": d.balance, "credit_available": d.creditTotal, "credit_limit": d.customer["credit_limit"], "points": d.customer["points"]}
	}
	return out
}
