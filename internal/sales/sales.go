// Package sales holds invoices, pre-invoices and sales returns with everything they post:
// stock, ledger, receipts, installments and loyalty points.
package sales

import (
	"errors"
	"strings"

	"tebyar/internal/core"
)

type M = core.M

func Register(a *core.App) {
	a.Handle("GET /api/sales", "sales.view", list)
	a.Handle("GET /api/sales/{id}", "sales.view", getSale)
	a.Handle("GET /api/sales/batches", "sales.create|sales.edit", batches)
	a.Handle("POST /api/sales/quote", "sales.create|sales.edit", quote)
	a.Handle("POST /api/sales", "sales.create", func(c *core.Ctx) (any, error) {
		var in saleIn
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		return save(c, 0, in)
	})
	a.Handle("PUT /api/sales/{id}", "sales.create|sales.edit", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		var in saleIn
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		return save(c, id, in)
	})
	a.Handle("POST /api/sales/{id}/void", "sales.void|sales.create", voidSale)
	registerReturns(a)
	registerRules(a)
}

type itemIn struct {
	ID           int64    `json:"id"` // edit only: the saved row this line came from, so that it keeps its automatic discount
	ProductID    int64    `json:"product_id"`
	UnitID       int64    `json:"unit_id"`
	UnitQty      int64    `json:"unit_qty"`
	Price        *int64   `json:"price"`         // null = the customer's normal price
	Discount     *int64   `json:"discount"`      // both null = the automatic discount
	DiscountRate *int64   `json:"discount_rate"` // wins over discount
	LotNo        string   `json:"lot_no"`
	Serials      []string `json:"serials"`
	Note         string   `json:"note"`
}

type installmentIn struct {
	Count    int           `json:"count"`
	FirstDue string        `json:"first_due"`
	Interval int           `json:"interval_months"`
	Fee      int64         `json:"fee"`
	FeeRate  *int64        `json:"fee_rate"`
	Rows     []Installment `json:"rows"` // set when the plan was edited by hand
}

type saleIn struct {
	ID           int64           `json:"id"` // quote only: the invoice being edited
	Check        bool            `json:"check"`
	Draft        bool            `json:"draft"`
	DocDate      string          `json:"doc_date"`
	CustomerID   int64           `json:"customer_id"`
	WarehouseID  int64           `json:"warehouse_id"`
	SellerID     int64           `json:"seller_id"`
	PriceLevelID int64           `json:"price_level_id"`
	Items        []itemIn        `json:"items"`
	Discount     int64           `json:"invoice_discount"` // without the value of redeemed points
	DiscountRate *int64          `json:"invoice_discount_rate"`
	RedeemPoints int64           `json:"redeem_points"`
	Extra        int64           `json:"extra"`
	Payments     *[]core.PayPart `json:"payments"`   // absent in an edit = keep the receipts as they are
	UseCredit    *bool           `json:"use_credit"` // absent in an edit = keep what was settled before
	Installment  *installmentIn  `json:"installment"`
	DueDate      string          `json:"due_date"`
	Note         string          `json:"note"`
	Confirm      []string        `json:"confirm"` // keys of the warnings the user accepted
	Reason       string          `json:"reason"`
	Version      int64           `json:"version"`
}

type warning struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

var errDry = errors.New("dry run")

// quote computes an invoice without storing it. With check it also goes through the whole posting and takes it back,
// so the page learns about every error and warning before the real save.
func quote(c *core.Ctx) (any, error) {
	var in saleIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var out M
	err := c.Try(func() error {
		d, err := prepare(c, in.ID, in)
		if err != nil {
			return err
		}
		if in.Check {
			if err := d.post(); err != nil {
				return err
			}
		}
		out = d.quote()
		return errDry
	})
	if err != nil && err != errDry {
		return nil, err
	}
	return out, nil
}

func save(c *core.Ctx, id int64, in saleIn) (any, error) {
	d, err := prepare(c, id, in)
	if err != nil {
		return nil, err
	}
	if err := d.post(); err != nil {
		return nil, err
	}
	var open []string
	for _, w := range d.warnings {
		if !contains(in.Confirm, w.Key) {
			open = append(open, w.Text)
		}
	}
	if len(open) > 0 {
		return nil, &core.UserError{Status: 409, Msg: strings.Join(open, " ") + " برای ادامه، این مورد را تأیید کنید."}
	}
	before := any(nil)
	action, text := "create", "ثبت "+d.title()
	if id != 0 {
		action, text, before = "edit", "ویرایش "+d.title(), M{"total": d.old["total"], "customer_id": d.old["customer_id"], "number": d.old["number"], "doc_date": d.old["doc_date"]}
	}
	c.Audit(action, "sale", d.id, text+" به مبلغ "+money(c, d.calc.Total), before, M{"total": d.calc.Total, "customer_id": in.CustomerID, "number": d.number, "doc_date": d.in.DocDate})
	paid, err := c.Tx.Row("SELECT paid,remaining FROM v_sale_balance WHERE sale_id=?", d.id)
	if err != nil {
		return nil, err
	}
	return M{"id": d.id, "number": d.number, "total": d.calc.Total, "paid": paid["paid"], "remaining": paid["remaining"], "status": d.status()}, nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func money(c *core.Ctx, rial int64) string {
	unit := " ریال"
	if c.Setting("currency") != "rial" {
		rial, unit = core.MulDiv(rial, 1, 10), " تومان"
	}
	s := core.JSONInt(rial)
	for i := len(s) - 3; i > 0 && s[i-1] != '-'; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + unit
}

// roundUnit is 10 when the shop works in whole tomans: an invoice must then be payable to the last rial.
func roundUnit(c *core.Ctx) int64 {
	if c.Setting("currency") != "rial" && c.Setting("decimals") == "0" {
		return 10
	}
	return 1
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

func party(customer int64) core.Party {
	if customer == 0 {
		return core.Party{}
	}
	return core.Party{Type: "customer", ID: customer}
}

// voidSale cancels an invoice. With refund the money received with it is given back; otherwise it stays as the customer's credit.
func voidSale(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct {
		Reason string `json:"reason"`
		Refund bool   `json:"refund"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	s, err := loadSale(c, id)
	if err != nil {
		return nil, err
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		return nil, core.Errf("دلیل ابطال را بنویسید.")
	}
	what := map[string]string{"draft": "پیش‌فاکتور ", "posted": "فاکتور فروش "}[core.S(s, "status")]
	switch core.S(s, "status") {
	case "void":
		return nil, core.Errf("این فاکتور قبلاً باطل شده است.")
	case "posted":
		if err := c.Need("sales.void"); err != nil {
			return nil, err
		}
		u, err := undo(c, s, in.Reason)
		if err != nil {
			return nil, err
		}
		if in.Refund || s["customer_id"] == nil {
			for _, r := range u.receipts {
				if err := c.VoidMoney("receipt", core.I(r, "id"), in.Reason); err != nil {
					return nil, err
				}
			}
			if err := cashOK(c, u.receipts); err != nil {
				return nil, err
			}
		}
		if _, err := c.Tx.Exec("UPDATE installments SET status='void' WHERE sale_id=?", id); err != nil {
			return nil, err
		}
	}
	c.Audit("void", "sale", id, "ابطال "+what+core.S(s, "number")+": "+in.Reason, M{"status": s["status"], "total": s["total"]}, M{"status": "void"})
	return M{"id": id}, c.Tx.Update("sales", id, M{"status": "void", "void_reason": in.Reason, "version": core.I(s, "version") + 1, "updated_at": c.Stamp()})
}

func loadSale(c *core.Ctx, id int64) (M, error) {
	s, err := c.Tx.Row("SELECT * FROM sales WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	return s, c.CheckBranch(core.I(s, "branch_id"))
}
