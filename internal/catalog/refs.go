package catalog

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

// ref is a small reference list with safe delete.
type ref struct {
	path, table, title string
	column             string   // the products column pointing here, for the count
	used               []string // other table.column that must not point to a deleted row
}

var refs = []ref{
	{"categories", "product_categories", "دسته", "category_id", []string{"discount_rules.category_id"}},
	{"brands", "brands", "برند", "brand_id", []string{"discount_rules.brand_id"}},
	{"units", "units", "واحد", "unit_id", []string{"product_units.unit_id", "product_barcodes.unit_id", "sale_items.unit_id", "purchase_items.unit_id"}},
	{"price-levels", "price_levels", "سطح قیمت", "", []string{"product_prices.level_id", "customers.price_level_id", "customer_groups.price_level_id", "sales.price_level_id"}},
}

func registerRef(a *core.App, r *ref) {
	a.Handle("GET /api/"+r.path, "products.view", r.list)
	a.Handle("POST /api/"+r.path, "products.edit", r.save)
	a.Handle("PUT /api/"+r.path+"/{id}", "products.edit", r.save)
	a.Handle("DELETE /api/"+r.path+"/{id}", "products.delete", r.remove)
}

func (r *ref) list(c *core.Ctx) (any, error) {
	count, order := "0", "t.name"
	if r.column != "" {
		count = "(SELECT COUNT(*) FROM products p WHERE p." + r.column + "=t.id)"
	} else {
		count, order = "(SELECT COUNT(*) FROM product_prices p WHERE p.level_id=t.id)", "t.sort,t.id"
	}
	return c.Tx.Rows("SELECT t.*," + count + " AS products FROM " + r.table + " t ORDER BY " + order)
}

func (r *ref) save(c *core.Ctx) (any, error) {
	var in struct {
		Name     string `json:"name"`
		ParentID *int64 `json:"parent_id"`
	}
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
		if old, err = c.Tx.Row("SELECT * FROM "+r.table+" WHERE id=?", id); err != nil {
			return nil, err
		}
	}
	if in.Name = tidy(in.Name); in.Name == "" {
		return nil, core.Errf("نام %s را وارد کنید.", r.title)
	}
	m := M{"name": in.Name}
	siblings, args := "SELECT id,name FROM "+r.table+" WHERE id<>?", []any{id}
	if r.table == "product_categories" {
		if in.ParentID != nil && *in.ParentID == 0 {
			in.ParentID = nil
		}
		if in.ParentID != nil {
			n, err := c.Tx.Int("WITH RECURSIVE t(id) AS (SELECT ? UNION SELECT x.parent_id FROM product_categories x JOIN t ON x.id=t.id WHERE x.parent_id IS NOT NULL) SELECT COUNT(*) FROM t WHERE id=?", *in.ParentID, id)
			if err != nil {
				return nil, err
			}
			if n > 0 {
				return nil, core.Errf("یک دسته نمی‌تواند زیرمجموعهٔ خودش باشد.")
			}
		}
		m["parent_id"] = in.ParentID
		siblings, args = siblings+" AND parent_id IS ?", append(args, in.ParentID)
	}
	rows, err := c.Tx.Rows(siblings, args...)
	if err != nil {
		return nil, err
	}
	for _, x := range rows {
		if core.Norm(core.S(x, "name")) == core.Norm(in.Name) {
			return nil, core.Errf("%s «%s» از قبل وجود دارد.", r.title, core.S(x, "name"))
		}
	}
	if old == nil {
		if r.table == "price_levels" {
			if m["sort"], err = c.Tx.Int("SELECT MAX(sort)+1 FROM price_levels"); err != nil {
				return nil, err
			}
		}
		id, err = c.Tx.Insert(r.table, m)
		c.Audit("create", r.table, id, r.title+" «"+in.Name+"» ثبت شد", nil, m)
		return M{"id": id}, err
	}
	if err := c.Tx.Update(r.table, id, m); err != nil {
		return nil, err
	}
	if r.table == "brands" {
		if err := reindex(c, "brand_id=?", id); err != nil {
			return nil, err
		}
	}
	c.Audit("update", r.table, id, r.title+" «"+in.Name+"» ویرایش شد", old, m)
	return M{"id": id}, nil
}

func (r *ref) remove(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM "+r.table+" WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	name := core.S(old, "name")
	if r.table == "price_levels" && id == 1 || r.table == "units" && id == 1 {
		return nil, core.Errf("«%s» پیش‌فرض برنامه است و حذف نمی‌شود؛ می‌توانید نام آن را عوض کنید.", name)
	}
	if r.table == "product_categories" {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM product_categories WHERE parent_id=?", id)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, core.Errf("«%s» زیردسته دارد؛ اول زیردسته‌ها را حذف یا جابه‌جا کنید.", name)
		}
	}
	links := r.used
	if r.column != "" {
		links = append([]string{"products." + r.column}, links...)
	}
	for _, l := range links {
		table, col, _ := strings.Cut(l, ".")
		n, err := c.Tx.Int("SELECT COUNT(*) FROM "+table+" WHERE "+col+"=?", id)
		if err != nil {
			return nil, err
		}
		if n > 0 && table == "products" {
			return nil, core.Errf("%s «%s» برای %d کالا استفاده شده است؛ اول %s آن کالاها را عوض کنید.", r.title, name, n, r.title)
		}
		if n > 0 {
			return nil, core.Errf("%s «%s» استفاده شده است و حذف نمی‌شود.", r.title, name)
		}
	}
	if _, err := c.Tx.Exec("DELETE FROM "+r.table+" WHERE id=?", id); err != nil {
		return nil, err
	}
	c.Audit("delete", r.table, id, fmt.Sprintf("%s «%s» حذف شد", r.title, name), old, nil)
	return nil, nil
}
