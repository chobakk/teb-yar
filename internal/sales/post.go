package sales

import (
	"fmt"

	"tebyar/internal/core"
)

// post stores the prepared invoice and, unless it is a draft, puts it in the books.
func (d *doc) post() error {
	steps := []func() error{d.saveRow, d.saveItems}
	if !d.in.Draft {
		steps = append(steps, d.moveStock, d.postLedger, d.saveReceipts, d.checkCash, d.settle, d.saveInstallments, d.savePoints)
	}
	for _, f := range steps {
		if err := f(); err != nil {
			return err
		}
	}
	return nil
}

func (d *doc) newNumber() error {
	if d.old != nil && core.S(d.old, "status") == d.status() {
		return nil
	}
	seq, pattern := "sale", d.c.Setting("sale_number_format")
	if d.in.Draft {
		seq, pattern = "sale_draft", "D-{seq}"
	}
	for range 10000 { // numbers used under an earlier pattern are skipped
		n, err := d.c.DocNumber(seq, pattern, d.in.DocDate)
		if err != nil {
			return err
		}
		used, err := d.c.Tx.Int("SELECT COUNT(*) FROM sales WHERE number=?", n)
		if err != nil {
			return err
		}
		if used == 0 {
			d.number = n
			return nil
		}
	}
	return core.Errf("شمارهٔ فاکتور ساخته نشد. الگوی شماره را در تنظیمات عوض کنید.")
}

func (d *doc) saveRow() error {
	c, k := d.c, d.calc
	if err := d.newNumber(); err != nil {
		return err
	}
	if d.in.DueDate != "" && !core.ValidDate(d.in.DueDate) {
		return core.Errf("تاریخ سررسید درست نیست.")
	}
	seller := nullID(d.in.SellerID)
	if seller == nil {
		if seller = c.UserID(); d.old != nil {
			seller = d.old["seller_id"]
		}
	}
	m := M{"number": d.number, "doc_date": d.in.DocDate, "customer_id": nullID(d.in.CustomerID), "branch_id": d.branch, "warehouse_id": d.in.WarehouseID, "seller_id": seller, "price_level_id": nullID(d.level),
		"gross": k.Gross, "item_discount": k.ItemDiscount, "invoice_discount": k.InvoiceDiscount, "tax": k.Tax, "extra": k.Extra, "installment_fee": k.Fee, "total": k.Total, "cost": 0,
		"is_installment": d.in.Installment != nil, "due_date": d.in.DueDate, "status": d.status(), "note": d.in.Note, "updated_at": c.Stamp()}
	if d.old == nil {
		m["doc_time"], m["user_id"], m["created_at"] = c.Now.Format("15:04"), c.UserID(), c.Stamp()
		id, err := c.Tx.Insert("sales", m)
		d.id = id
		return err
	}
	if core.S(d.old, "status") == "draft" && !d.in.Draft {
		m["doc_time"] = c.Now.Format("15:04")
	}
	m["version"] = core.I(d.old, "version") + 1
	return c.Tx.Update("sales", d.id, m)
}

func (d *doc) saveItems() error {
	c := d.c
	for i, l := range d.lines {
		r := d.calc.Lines[i]
		id, err := c.Tx.Insert("sale_items", M{"sale_id": d.id, "line_no": i + 1, "product_id": l.in.ProductID, "unit_id": l.in.UnitID, "unit_factor": l.factor, "unit_qty": l.in.UnitQty, "qty": l.qty, "price": r.Price, "gross": r.Gross,
			"discount": r.Discount, "invoice_discount": r.InvoiceDiscount, "tax_rate": r.TaxRate, "tax": r.Tax, "net": r.Net, "lot_no": l.in.LotNo, "serials": l.serialsJSON, "note": l.in.Note,
			"discount_auto": l.auto, "discount_rule_id": l.savedRule()})
		if err != nil {
			return err
		}
		l.id = id
	}
	for _, it := range d.oldItems {
		// A voided return still points at its row; the row it returned is gone, so it now points at the invoice's first one.
		if _, err := c.Tx.Exec("UPDATE sales_return_items SET sale_item_id=? WHERE sale_item_id=?", d.lines[0].id, it["id"]); err != nil {
			return err
		}
		if _, err := c.Tx.Exec("DELETE FROM sale_items WHERE id=?", it["id"]); err != nil {
			return err
		}
	}
	return nil
}

func (d *doc) moveStock() error {
	c := d.c
	policy := c.Setting("price_edit_below_cost")
	var total int64
	for i, l := range d.lines {
		if l.service {
			continue
		}
		var err error
		_, l.cost, err = c.StockOut(core.StockMove{Date: d.in.DocDate, Kind: "sale", ProductID: l.in.ProductID, WarehouseID: d.in.WarehouseID, Qty: l.qty, SourceType: "sale", SourceID: d.id, LineID: l.id,
			Lot: l.in.LotNo, Serials: l.in.Serials, HintQty: l.hintQty, HintValue: l.hintValue})
		if err != nil {
			return rowErr(i, err)
		}
		if err := c.Tx.Update("sale_items", l.id, M{"cost": l.cost}); err != nil {
			return err
		}
		total += l.cost
		if d.calc.Lines[i].Net >= l.cost || policy == "allow" {
			continue
		}
		if policy == "block" {
			return core.Errf("ردیف %d: «%s» با این قیمت و تخفیف زیر قیمت خرید است و فروخته نمی‌شود.", i+1, l.name)
		}
		d.warn("below_cost", fmt.Sprintf("«%s» با این قیمت و تخفیف زیر قیمت خرید فروخته می‌شود.", l.name))
	}
	return c.Tx.Update("sales", d.id, M{"cost": total})
}

func (d *doc) postLedger() error {
	k := d.calc
	desc := d.title()
	if d.customer != nil {
		desc += " - " + core.S(d.customer, "name")
	}
	var cost int64
	for _, l := range d.lines {
		cost += l.cost
	}
	_, err := d.c.Post(core.Entry{Date: d.in.DocDate, Desc: desc, SourceType: "sale", SourceID: d.id, BranchID: d.branch, Lines: []core.Line{
		core.Dr("ar", k.Total, party(d.in.CustomerID)),
		core.Dr("sales_discount", k.ItemDiscount+k.InvoiceDiscount),
		core.Cr("sales", k.Gross),
		core.Cr("vat_out", k.Tax),
		core.Cr("sales_extra", k.Extra),
		core.Cr("installment_income", k.Fee),
		core.Dr("cogs", cost),
		core.Cr("inventory", cost),
	}})
	return err
}

func (d *doc) saveReceipts() error {
	c := d.c
	for _, r := range d.stale {
		if err := c.VoidMoney("receipt", core.I(r, "id"), "ویرایش "+d.title()); err != nil {
			return err
		}
	}
	shift := core.I(d.old, "shift_id")
	for _, p := range d.pays {
		if p.receipt != 0 {
			if err := c.Allocate("sale", d.id, "receipt", p.receipt, p.usable); err != nil {
				return err
			}
			continue
		}
		if p.Method == "check" && d.in.CustomerID == 0 {
			return core.Errf("برای گرفتن چک، مشتری را انتخاب کنید تا معلوم باشد چک از چه کسی است.")
		}
		if p.Method == "cash" {
			open, err := c.Tx.Int("SELECT id FROM cash_shifts WHERE cashbox_id=? AND closed_at=''", p.FundID)
			if err != nil {
				return err
			}
			if open == 0 && c.Setting("require_shift") == "1" {
				return core.Errf("شیفت این صندوق باز نیست. اول شیفت را باز کنید و بعد فروش نقدی را ثبت کنید.")
			}
			if shift == 0 {
				shift = open
			}
		}
		_, err := c.CreateReceipt(core.MoneyDoc{Date: d.in.DocDate, Party: party(d.in.CustomerID), Description: d.title(), SourceType: "sale", SourceID: d.id, BranchID: d.branch, Part: p.PayPart, AllocType: "sale", AllocID: d.id})
		if err != nil {
			return err
		}
	}
	if shift == 0 { // paid by card or on credit: the shift this user has open, if any
		var err error
		if shift, err = c.Tx.Int("SELECT id FROM cash_shifts WHERE user_id=? AND closed_at='' ORDER BY id DESC LIMIT 1", c.UserID()); err != nil {
			return err
		}
	}
	return c.Tx.Update("sales", d.id, M{"shift_id": nullID(shift)})
}

func (d *doc) checkCash() error { return cashOK(d.c, d.stale) }

// cashOK makes sure that the receipts taken back leave no cash box negative.
func cashOK(c *core.Ctx, receipts []M) error {
	for _, r := range receipts {
		if err := c.CashOK("receipt", core.I(r, "id")); err != nil {
			return err
		}
	}
	return nil
}

// settle applies the customer's credit and checks what is left unpaid, or paid too much.
func (d *doc) settle() error {
	c := d.c
	if d.calc.CreditUsed > 0 {
		if err := d.useCredits(d.calc.CreditUsed); err != nil {
			return err
		}
	}
	left := d.calc.Remaining
	if left < 0 {
		if d.in.CustomerID == 0 {
			return core.Errf("مبلغ دریافتی %s بیشتر از فاکتور است. مبلغ را اصلاح کنید یا مشتری را انتخاب کنید.", money(c, -left))
		}
		d.warn("overpay", fmt.Sprintf("مبلغ دریافتی %s بیشتر از فاکتور است و به بستانکاری مشتری اضافه می‌شود.", money(c, -left)))
		return nil
	}
	if left == 0 {
		return nil
	}
	if d.in.CustomerID == 0 {
		return core.Errf("%s از مبلغ فاکتور پرداخت نشده است. برای فروش نسیه مشتری را انتخاب کنید.", money(c, left))
	}
	if d.was != nil && core.I(d.old, "customer_id") == d.in.CustomerID && left <= d.oldRemaining() {
		return nil // the edit adds no debt
	}
	if !c.Can("sales.credit") {
		return core.Errf("%s از مبلغ فاکتور پرداخت نشده است و شما اجازهٔ فروش نسیه ندارید.", money(c, left))
	}
	limit, debt := core.I(d.customer, "credit_limit"), d.balance+d.calc.Total-d.calc.Paid
	if limit > 0 && debt > limit {
		text := fmt.Sprintf("بدهی «%s» با این فاکتور %s می‌شود و از سقف اعتبار (%s) بیشتر است.", core.S(d.customer, "name"), money(c, debt), money(c, limit))
		if !c.Can("sales.void") {
			return core.Errf("%s بخشی از مبلغ را دریافت کنید یا از مدیر بخواهید.", text)
		}
		d.warn("credit_limit", text)
	}
	return nil
}

// oldRemaining is what the invoice still had unpaid before this edit.
func (d *doc) oldRemaining() int64 {
	left := core.I(d.old, "total")
	for _, n := range d.was.settled {
		left -= n
	}
	for _, r := range d.was.receipts {
		left -= core.I(r, "amount")
	}
	return left
}

func (d *doc) saveInstallments() error {
	if d.old != nil {
		if _, err := d.c.Tx.Exec("DELETE FROM installments WHERE sale_id=?", d.id); err != nil {
			return err
		}
	}
	for i, r := range d.plan {
		if _, err := d.c.Tx.Insert("installments", M{"sale_id": d.id, "customer_id": d.in.CustomerID, "seq": i + 1, "due_date": r.DueDate, "amount": r.Amount}); err != nil {
			return err
		}
	}
	return nil
}

func (d *doc) savePoints() error {
	c := d.c
	if d.in.CustomerID == 0 || c.Setting("loyalty_enabled") != "1" {
		return nil
	}
	if err := addPoints(c, d.in.CustomerID, -d.in.RedeemPoints, "استفاده از امتیاز در "+d.title(), "sale_redeem", d.id); err != nil {
		return err
	}
	var net int64
	for _, l := range d.calc.Lines {
		net += l.Net
	}
	per := c.SettingInt("loyalty_rial_per_point")
	if per <= 0 {
		return nil
	}
	return addPoints(c, d.in.CustomerID, net/per, "امتیاز "+d.title(), "sale", d.id)
}
