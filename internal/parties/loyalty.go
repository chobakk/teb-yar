package parties

import (
	"fmt"
	"strconv"
	"strings"

	"tebyar/internal/core"
)

func registerLoyalty(a *core.App) {
	a.Handle("GET /api/customer-groups", "customers.view", func(c *Ctx) (any, error) {
		return c.Tx.Rows(`SELECT g.*,l.name AS price_level_name,(SELECT COUNT(*) FROM customers t WHERE t.group_id=g.id) AS members
			FROM customer_groups g LEFT JOIN price_levels l ON l.id=g.price_level_id ORDER BY g.id`)
	})
	a.Handle("POST /api/customer-groups", "customers.edit", func(c *Ctx) (any, error) { return saveGroup(c, 0) })
	a.Handle("PUT /api/customer-groups/{id}", "customers.edit", func(c *Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return saveGroup(c, id)
	})
	a.Handle("DELETE /api/customer-groups/{id}", "customers.edit", removeGroup)
	a.Handle("DELETE /api/party-notes/{id}", "customers.edit|suppliers.edit", removeNote)

	a.Handle("POST /api/customers/{id}/points", "customers.edit", correctPoints)
	a.Handle("GET /api/loyalty", "customers.view", ranking)
	a.Handle("PUT /api/loyalty/settings", "settings.manage", saveLoyalty)
}

func saveGroup(c *Ctx, id int64) (any, error) {
	var in struct {
		Name         string `json:"name"`
		DiscountRate int64  `json:"discount_rate"`
		PriceLevelID *int64 `json:"price_level_id"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Name = tidyText(in.Name)
	if in.Name == "" {
		return nil, core.Errf("نام گروه را وارد کنید.")
	}
	if in.DiscountRate < 0 || in.DiscountRate > 10000 {
		return nil, core.Errf("تخفیف باید بین ۰ تا ۱۰۰ درصد باشد.")
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM customer_groups WHERE name=? AND id<>?", in.Name, id); err != nil || n > 0 {
		if err == nil {
			err = core.Errf("گروهی با نام «%s» از قبل وجود دارد.", in.Name)
		}
		return nil, err
	}
	m := M{"name": in.Name, "discount_rate": in.DiscountRate, "price_level_id": in.PriceLevelID}
	if id == 0 {
		id, err := c.Tx.Insert("customer_groups", m)
		c.Audit("create", "customer_group", id, "ثبت گروه مشتری «"+in.Name+"»", nil, m)
		return M{"id": id}, err
	}
	old, err := c.Tx.Row("SELECT * FROM customer_groups WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	c.Audit("edit", "customer_group", id, "ویرایش گروه مشتری «"+in.Name+"»", old, m)
	return M{"id": id}, c.Tx.Update("customer_groups", id, m)
}

func removeGroup(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM customer_groups WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM customers WHERE group_id=?", id)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, core.Errf("%d مشتری در گروه «%s» هستند. اول گروه آن‌ها را عوض کنید.", n, core.S(old, "name"))
	}
	rule, err := c.Tx.Str("SELECT name FROM discount_rules WHERE group_id=?", id)
	if err != nil {
		return nil, err
	}
	if rule != "" {
		return nil, core.Errf("تخفیف خودکار «%s» برای گروه «%s» است. اول گروه آن تخفیف را عوض کنید.", rule, core.S(old, "name"))
	}
	c.Audit("delete", "customer_group", id, "حذف گروه مشتری «"+core.S(old, "name")+"»", old, nil)
	_, err = c.Tx.Exec("DELETE FROM customer_groups WHERE id=?", id)
	return nil, err
}

func removeNote(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM party_notes WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	k := kind(core.S(old, "party_type"))
	if err := c.Need(k.edit()); err != nil {
		return nil, err
	}
	c.Audit("delete_note", string(k), core.I(old, "party_id"), "حذف یادداشت: "+core.S(old, "note"), old, nil)
	_, err = c.Tx.Exec("DELETE FROM party_notes WHERE id=?", id)
	return nil, err
}

// correctPoints adds or takes away points by hand; points is signed.
func correctPoints(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct {
		Points int64
		Reason string
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Reason = strings.TrimSpace(in.Reason)
	switch {
	case in.Points == 0:
		return nil, core.Errf("تعداد امتیاز را وارد کنید.")
	case in.Reason == "":
		return nil, core.Errf("دلیل تغییر امتیاز را بنویسید.")
	}
	r, err := c.Tx.Row("SELECT name,points FROM customers WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	now := core.I(r, "points") + in.Points
	if now < 0 {
		return nil, core.Errf("«%s» فقط %d امتیاز دارد.", core.S(r, "name"), core.I(r, "points"))
	}
	if _, err := c.Tx.Insert("loyalty_points", M{"customer_id": id, "points": in.Points, "reason": in.Reason, "source_type": "manual", "at": c.Stamp()}); err != nil {
		return nil, err
	}
	c.Audit("points", "customer", id, fmt.Sprintf("تغییر امتیاز «%s»: %+d (%s)", core.S(r, "name"), in.Points, in.Reason), nil, nil)
	return M{"points": now}, c.Tx.Update("customers", id, M{"points": now})
}

// ranking lists members by points with the club settings beside it.
func ranking(c *Ctx) (any, error) {
	bs, ba := c.BranchSQL("s.branch_id")
	limit, offset := c.Page()
	w, args := core.SearchLike("t.search", c.Q("q"))
	const members = " FROM customers t WHERE t.active=1 AND (t.points>0 OR EXISTS(SELECT 1 FROM loyalty_points p WHERE p.customer_id=t.id))"
	rows, err := c.Tx.Rows(`SELECT t.id,t.code,t.name,t.phone,t.is_vip,t.points,
		(SELECT COALESCE(SUM(p.points),0) FROM loyalty_points p WHERE p.customer_id=t.id AND p.points>0) AS earned,
		(SELECT COALESCE(SUM(s.total),0) FROM sales s WHERE s.customer_id=t.id AND s.status='posted'`+bs+`) AS total,
		(SELECT MAX(at) FROM loyalty_points p WHERE p.customer_id=t.id) AS last_at`+members+w+" ORDER BY t.points DESC,total DESC,t.name COLLATE FA LIMIT ? OFFSET ?",
		append(append(ba, args...), limit, offset)...)
	if err != nil {
		return nil, err
	}
	sum, err := c.Tx.Row("SELECT COUNT(*) AS n,COALESCE(SUM(t.points),0) AS points"+members+w, args...)
	if err != nil {
		return nil, err
	}
	value := c.SettingInt("loyalty_point_value")
	for _, r := range rows {
		r["value"] = core.MulDiv(core.I(r, "points"), value, 1)
	}
	return M{"rows": rows, "total": sum["n"], "sums": M{"points": sum["points"], "value": core.MulDiv(core.I(sum, "points"), value, 1)},
		"settings": M{"loyalty_enabled": c.SettingInt("loyalty_enabled"), "loyalty_rial_per_point": c.SettingInt("loyalty_rial_per_point"), "loyalty_point_value": value}}, nil
}

func saveLoyalty(c *Ctx) (any, error) {
	var in struct {
		Enabled flag  `json:"loyalty_enabled"`
		PerOne  int64 `json:"loyalty_rial_per_point"`
		Value   int64 `json:"loyalty_point_value"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.PerOne <= 0 || in.Value < 0 {
		return nil, core.Errf("مبلغ خرید برای هر امتیاز باید بیشتر از صفر باشد و ارزش امتیاز منفی نباشد.")
	}
	enabled := "0"
	if in.Enabled {
		enabled = "1"
	}
	before := M{}
	after := map[string]string{"loyalty_enabled": enabled, "loyalty_rial_per_point": strconv.FormatInt(in.PerOne, 10), "loyalty_point_value": strconv.FormatInt(in.Value, 10)}
	for k, v := range after {
		before[k] = c.Setting(k)
		if err := c.SetSetting(k, v); err != nil {
			return nil, err
		}
	}
	c.Audit("settings", "loyalty", 0, "تغییر تنظیم باشگاه مشتریان", before, after)
	return after, nil
}
