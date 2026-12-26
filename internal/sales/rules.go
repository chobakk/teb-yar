package sales

import (
	"strings"

	"tebyar/internal/core"
)

func registerRules(a *core.App) {
	a.Handle("GET /api/discount-rules", "products.view", listRules)
	a.Handle("POST /api/discount-rules", "products.edit", saveRule)
	a.Handle("PUT /api/discount-rules/{id}", "products.edit", saveRule)
	a.Handle("DELETE /api/discount-rules/{id}", "products.delete", removeRule)
}

// rule is what a discount rule gives on a line it covers.
type rule struct {
	id           int64
	name, kind   string
	rate, amount int64 // percent: basis points; amount: rial off each base unit
	buy, free    int64 // free: base thousandths
}

func ruleOf(r M) rule {
	return rule{core.I(r, "id"), core.S(r, "name"), core.S(r, "kind"), core.I(r, "discount_rate"), core.I(r, "amount"), core.I(r, "buy_qty"), core.I(r, "free_qty")}
}

// off is the discount on a line of gross rial for qty base thousandths.
func (r rule) off(gross, qty, unit int64) int64 {
	var n int64
	switch r.kind {
	case "percent":
		n = share(gross, r.rate, 10000, unit)
	case "amount":
		n = share(r.amount, qty, 1000, unit)
	case "free": // of every full set of buy+free the free part is not paid
		n = share(gross, qty/(r.buy+r.free)*r.free, qty, unit)
	}
	return min(n, gross)
}

// best picks the one discount that is best for the customer: the normal rate or a single rule, never both.
func best(rules []rule, rate, gross, qty, unit int64) (rule, int64) {
	won, off := rule{}, share(gross, rate, 10000, unit)
	for _, r := range rules {
		if n := r.off(gross, qty, unit); n > off {
			won, off = r, n
		}
	}
	return won, off
}

// autoDiscount works out what the line gets when no discount is typed. was is the saved row it came from:
// unchanged, it keeps the discount it was saved with, whatever became of the rule since.
func (d *doc) autoDiscount(l *line, p, was M, price int64) error {
	c := d.c
	if was != nil && core.I(was, "unit_id") == l.in.UnitID && core.I(was, "unit_qty") == l.in.UnitQty && core.I(was, "price") == price {
		l.off, l.rate = core.I(was, "discount"), int64(0)
		if was["discount_rule_id"] != nil {
			r, err := c.Tx.Row("SELECT * FROM discount_rules WHERE id=?", was["discount_rule_id"])
			if err != nil {
				return err
			}
			l.rule = ruleOf(r)
		}
		if l.off > 0 {
			l.rate = nil
			if l.rule.id == 0 || l.rule.kind == "percent" {
				l.rate = rateOf(core.I(was, "gross"), l.off, d.unit)
			}
		}
		return nil
	}
	if was != nil && was["discount_rule_id"] == nil { // a changed quantity keeps at least the rate the line had
		if r, ok := rateOf(core.I(was, "gross"), core.I(was, "discount"), d.unit).(int64); ok {
			l.defRate = max(l.defRate, r)
		}
	}
	rows, err := c.Tx.Rows(`WITH RECURSIVE up(id) AS (SELECT ?1 UNION SELECT x.parent_id FROM product_categories x JOIN up ON x.id=up.id)
		SELECT * FROM discount_rules WHERE active=1 AND from_date<=?2 AND (to_date='' OR to_date>=?2) AND min_qty<=?3 AND (group_id IS NULL OR group_id=?4)
		AND (product_id IS NULL OR product_id=?5) AND (brand_id IS NULL OR brand_id=?6) AND (category_id IS NULL OR category_id IN(SELECT id FROM up)) ORDER BY id`,
		p["category_id"], d.in.DocDate, l.qty, core.I(d.customer, "group_id"), l.in.ProductID, core.I(p, "brand_id"))
	if err != nil {
		return err
	}
	rules := make([]rule, len(rows))
	for i, r := range rows {
		rules[i] = ruleOf(r)
	}
	l.rule, l.off = best(rules, l.defRate, share(price, l.in.UnitQty, 1000, d.unit), l.qty, d.unit)
	switch {
	case l.rule.id == 0:
		l.rate = l.defRate
	case l.rule.kind == "percent":
		l.rate = l.rule.rate
	}
	return nil
}

// savedRule is the rule to store with the line: none when its discount was typed.
func (l *line) savedRule() any {
	if !l.auto {
		return nil
	}
	return nullID(l.rule.id)
}

func listRules(c *core.Ctx) (any, error) {
	return c.Tx.Rows(`SELECT r.*,k.name AS category_name,b.name AS brand_name,p.name AS product_name,g.name AS group_name,EXISTS(SELECT 1 FROM sale_items i WHERE i.discount_rule_id=r.id) AS used
		FROM discount_rules r LEFT JOIN product_categories k ON k.id=r.category_id LEFT JOIN brands b ON b.id=r.brand_id LEFT JOIN products p ON p.id=r.product_id LEFT JOIN customer_groups g ON g.id=r.group_id
		ORDER BY r.active DESC,r.id DESC`)
}

type ruleIn struct {
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	Rate       int64  `json:"discount_rate"`
	Amount     int64  `json:"amount"`
	BuyQty     int64  `json:"buy_qty"`
	FreeQty    int64  `json:"free_qty"`
	CategoryID int64  `json:"category_id"`
	BrandID    int64  `json:"brand_id"`
	ProductID  int64  `json:"product_id"`
	GroupID    int64  `json:"group_id"`
	FromDate   string `json:"from_date"`
	ToDate     string `json:"to_date"`
	MinQty     int64  `json:"min_qty"`
	Active     *bool  `json:"active"` // absent = on for a new rule, as it was in an edit
}

// check refuses what makes no sense and clears what this kind of rule does not use.
func (in *ruleIn) check(c *core.Ctx) error {
	const maxQty = 1_000_000_000
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return core.Errf("نام تخفیف را بنویسید. این نام کنار ردیف فاکتور دیده می‌شود.")
	}
	switch in.Kind {
	case "percent":
		if in.Rate <= 0 || in.Rate > 10000 {
			return core.Errf("درصد تخفیف باید بیشتر از ۰ و حداکثر ۱۰۰ باشد.")
		}
	case "amount":
		if in.Amount <= 0 || in.Amount > maxAmount/1000 {
			return core.Errf("مبلغ تخفیف هر واحد را درست وارد کنید.")
		}
	case "free":
		if in.BuyQty <= 0 || in.FreeQty <= 0 || in.BuyQty > maxQty || in.FreeQty > maxQty {
			return core.Errf("تعداد خرید و تعداد رایگان باید بیشتر از صفر باشد.")
		}
		in.MinQty = 0
	default:
		return core.Errf("نوع تخفیف را انتخاب کنید.")
	}
	if in.Kind != "percent" {
		in.Rate = 0
	}
	if in.Kind != "amount" {
		in.Amount = 0
	}
	if in.Kind != "free" {
		in.BuyQty, in.FreeQty = 0, 0
	}
	if in.MinQty < 0 || in.MinQty > maxQty {
		return core.Errf("حداقل تعداد را درست وارد کنید.")
	}
	if in.FromDate != "" && !core.ValidDate(in.FromDate) || in.ToDate != "" && !core.ValidDate(in.ToDate) {
		return core.Errf("تاریخ تخفیف درست نیست.")
	}
	if in.ToDate != "" && in.ToDate < in.FromDate {
		return core.Errf("تاریخ پایان نمی‌تواند قبل از تاریخ شروع باشد.")
	}
	targets := 0
	for _, x := range []struct {
		id          int64
		table, what string
	}{{in.CategoryID, "product_categories", "دسته"}, {in.BrandID, "brands", "برند"}, {in.ProductID, "products", "کالا"}, {in.GroupID, "customer_groups", "گروه مشتری"}} {
		if x.id == 0 {
			continue
		}
		if x.table != "customer_groups" {
			targets++
		}
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM "+x.table+" WHERE id=?", x.id); err != nil {
			return err
		} else if n == 0 {
			return core.Errf("%s انتخاب‌شده پیدا نشد.", x.what)
		}
	}
	if targets > 1 {
		return core.Errf("تخفیف را فقط برای یک دسته، یک برند یا یک کالا تعریف کنید.")
	}
	return nil
}

func saveRule(c *core.Ctx) (any, error) {
	var in ruleIn
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	var id int64
	var old M
	var err error
	if c.R.PathValue("id") != "" {
		if id, err = c.ID(); err != nil {
			return nil, err
		}
		if old, err = c.Tx.Row("SELECT * FROM discount_rules WHERE id=?", id); err != nil {
			return nil, err
		}
	}
	if err := in.check(c); err != nil {
		return nil, err
	}
	m := M{"name": in.Name, "kind": in.Kind, "discount_rate": in.Rate, "amount": in.Amount, "buy_qty": in.BuyQty, "free_qty": in.FreeQty, "category_id": nullID(in.CategoryID), "brand_id": nullID(in.BrandID), "product_id": nullID(in.ProductID),
		"group_id": nullID(in.GroupID), "from_date": in.FromDate, "to_date": in.ToDate, "min_qty": in.MinQty, "updated_at": c.Stamp()}
	if in.Active != nil {
		m["active"] = *in.Active
	}
	if old == nil {
		m["created_at"] = c.Stamp()
		id, err = c.Tx.Insert("discount_rules", m)
		c.Audit("create", "discount_rule", id, "ثبت تخفیف خودکار «"+in.Name+"»", nil, m)
		return M{"id": id}, err
	}
	c.Audit("edit", "discount_rule", id, "ویرایش تخفیف خودکار «"+in.Name+"»", old, m)
	return M{"id": id}, c.Tx.Update("discount_rules", id, m)
}

func removeRule(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM discount_rules WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM sale_items WHERE discount_rule_id=?", id)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, core.Errf("با تخفیف «%s» فروش ثبت شده است و حذف نمی‌شود. به جای حذف، آن را خاموش کنید.", core.S(old, "name"))
	}
	c.Audit("delete", "discount_rule", id, "حذف تخفیف خودکار «"+core.S(old, "name")+"»", old, nil)
	_, err = c.Tx.Exec("DELETE FROM discount_rules WHERE id=?", id)
	return nil, err
}
