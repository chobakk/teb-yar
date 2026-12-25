package catalog

import (
	"encoding/json"
	"fmt"
	"strings"

	"tebyar/internal/core"
)

func priceHistory(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	w := ""
	if !c.Can("products.cost") {
		w = " AND h.field<>'purchase_price'"
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT h.id,h.field,CASE h.field WHEN 'purchase_price' THEN 'قیمت خرید' WHEN 'sale_price' THEN 'قیمت فروش' ELSE COALESCE((SELECT 'قیمت '||name FROM price_levels l WHERE 'level:'||l.id=h.field),'سطح قیمت حذف‌شده') END AS field_name,
		h.old_price,h.new_price,h.new_price-h.old_price AS diff,h.at,h.reason,COALESCE(u.full_name,'سیستم') AS username FROM price_history h LEFT JOIN users u ON u.id=h.user_id
		WHERE h.product_id=?`+w+" ORDER BY h.id DESC LIMIT ? OFFSET ?", id, limit, offset)
	if err != nil {
		return nil, err
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM price_history h WHERE h.product_id=?"+w, id)
	return M{"rows": rows, "total": n}, err
}

func purchaseHistory(c *core.Ctx) (any, error) {
	return tradeHistory(c, "i.net,i.value AS cost", `FROM purchase_items i JOIN purchases d ON d.id=i.purchase_id AND d.status='posted' JOIN suppliers p ON p.id=d.supplier_id
		LEFT JOIN (SELECT ri.purchase_item_id AS item,SUM(ri.qty) AS qty FROM purchase_return_items ri JOIN purchase_returns r ON r.id=ri.return_id AND r.status='posted' GROUP BY 1) b ON b.item=i.id`,
		"p.name", "price", "net", "cost")
}

func salesHistory(c *core.Ctx) (any, error) {
	return tradeHistory(c, "i.net,i.cost", `FROM sale_items i JOIN sales d ON d.id=i.sale_id AND d.status='posted' LEFT JOIN customers p ON p.id=d.customer_id
		LEFT JOIN (SELECT ri.sale_item_id AS item,SUM(ri.qty) AS qty FROM sales_return_items ri JOIN sales_returns r ON r.id=ri.return_id AND r.status='posted' GROUP BY 1) b ON b.item=i.id`,
		"COALESCE(p.name,'مشتری متفرقه')", "cost")
}

// tradeHistory lists the invoice lines of one product; secret columns need products.cost.
func tradeHistory(c *core.Ctx, cols, from, party string, secret ...string) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	b, ba := c.BranchSQL("d.branch_id")
	from += " JOIN units u ON u.id=i.unit_id WHERE i.product_id=?" + b
	args := append([]any{id}, ba...)
	limit, offset := c.Page()
	rows, err := c.Tx.Rows("SELECT d.id AS doc_id,d.number,d.doc_date,"+party+" AS party_name,u.name AS unit_name,i.unit_qty,i.qty,i.price,COALESCE(b.qty,0) AS returned_qty,"+cols+" "+from+" ORDER BY d.doc_date DESC,d.id DESC,i.id LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	s, err := c.Tx.Row("SELECT COUNT(*) AS n,SUM(qty) AS qty,SUM(returned_qty) AS returned_qty,SUM(net) AS net,SUM(cost) AS cost FROM (SELECT i.qty,COALESCE(b.qty,0) AS returned_qty,"+cols+" "+from+")", args...)
	if err != nil {
		return nil, err
	}
	n := s["n"]
	delete(s, "n")
	if !c.Can("products.cost") {
		hide(append(rows, s), secret...)
	}
	return M{"rows": rows, "total": n, "sums": s}, nil
}

type priceChange struct {
	Field      string  `json:"field"` // purchase_price, sale_price or level:<id>
	From       string  `json:"from"`  // price the calculation starts from; "" = the same field
	Mode       string  `json:"mode"`  // percent (value in basis points) or amount (rial)
	Value      int64   `json:"value"` // negative = cheaper
	Round      int64   `json:"round"` // to a multiple of this many rials
	CategoryID int64   `json:"category_id"`
	BrandID    int64   `json:"brand_id"`
	IDs        []int64 `json:"ids"`
	Reason     string  `json:"reason"`
}

// priceColumn turns a field into SQL. Only known columns and numbers reach the query.
func priceColumn(field string) (sql string, level int64, err error) {
	if field == "sale_price" || field == "purchase_price" {
		return "p." + field, 0, nil
	}
	if n, e := fmt.Sscanf(field, "level:%d", &level); n == 1 && e == nil && level > 1 {
		return fmt.Sprintf("COALESCE((SELECT price FROM product_prices x WHERE x.product_id=p.id AND x.level_id=%d),0)", level), level, nil
	}
	return "", 0, core.Errf("نوع قیمت را انتخاب کنید.")
}

// plan returns the products whose price would change, and how many were left out because they have no starting price.
func (in *priceChange) plan(c *core.Ctx) (rows []M, skipped int, err error) {
	if in.From == "" {
		in.From = in.Field
	}
	target, level, err := priceColumn(in.Field)
	if err != nil {
		return nil, 0, err
	}
	if level != 0 {
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM price_levels WHERE id=?", level); err != nil || n == 0 {
			return nil, 0, core.Errf("این سطح قیمت دیگر وجود ندارد.")
		}
	}
	base, _, err := priceColumn(in.From)
	if err != nil {
		return nil, 0, err
	}
	if in.Field == "purchase_price" || in.From == "purchase_price" {
		if err := c.Need("products.cost"); err != nil {
			return nil, 0, err
		}
	}
	if in.Mode != "percent" && in.Mode != "amount" || in.Round < 0 {
		return nil, 0, core.Errf("روش تغییر قیمت را انتخاب کنید.")
	}
	if in.Mode == "percent" && (in.Value <= -10000 || in.Value > 1000000) {
		return nil, 0, core.Errf("درصد تغییر قیمت درست نیست.")
	}
	w, args := "p.active=1", []any{}
	if in.IDs != nil {
		b, _ := json.Marshal(in.IDs)
		w, args = "p.id IN(SELECT value FROM json_each(?))", []any{string(b)}
	}
	if in.CategoryID != 0 {
		w += categoryFilter
		args = append(args, in.CategoryID)
	}
	if in.BrandID != 0 {
		w += " AND p.brand_id=?"
		args = append(args, in.BrandID)
	}
	all, err := c.Tx.Rows("SELECT p.id,p.code,p.name,"+target+" AS old_price,"+base+" AS base FROM products p WHERE "+w+" ORDER BY p.name COLLATE FA,p.id", args...)
	if err != nil {
		return nil, 0, err
	}
	rows = []M{}
	for _, r := range all {
		b := core.I(r, "base")
		if b == 0 {
			skipped++
			continue
		}
		n := b + in.Value
		if in.Mode == "percent" {
			n = b + core.Rate(b, in.Value)
		}
		if in.Round > 1 {
			if x := core.MulDiv(n, 1, in.Round) * in.Round; x != 0 || n <= 0 { // a cheap item must not be rounded to nothing
				n = x
			}
		}
		if n <= 0 {
			return nil, 0, core.Errf("با این تغییر قیمت «%s» صفر یا منفی می‌شود.", core.S(r, "name"))
		}
		delete(r, "base")
		if r["new_price"] = n; n != core.I(r, "old_price") {
			rows = append(rows, r)
		}
	}
	return rows, skipped, nil
}

func bulkPricePreview(c *core.Ctx) (any, error) {
	var in priceChange
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	rows, skipped, err := in.plan(c)
	return M{"rows": rows, "skipped": skipped}, err
}

func bulkPrice(c *core.Ctx) (any, error) {
	var in priceChange
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	rows, _, err := in.plan(c)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, core.Errf("قیمتی برای تغییر پیدا نشد.")
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		in.Reason = "تغییر گروهی قیمت"
	}
	_, level, _ := priceColumn(in.Field)
	for _, r := range rows {
		id, n := core.I(r, "id"), core.I(r, "new_price")
		if level != 0 {
			if err := setLevelPrice(c, id, level, n, in.Reason); err != nil {
				return nil, err
			}
		} else {
			if err := logPrice(c, id, in.Field, core.I(r, "old_price"), n, in.Reason); err != nil {
				return nil, err
			}
			if err := c.Tx.Update("products", id, M{in.Field: n}); err != nil {
				return nil, err
			}
		}
		if err := c.Tx.Update("products", id, M{"updated_at": c.Stamp()}); err != nil {
			return nil, err
		}
	}
	c.Audit("update", "product", 0, fmt.Sprintf("تغییر گروهی قیمت %d کالا: %s", len(rows), in.Reason), nil, in)
	return M{"changed": len(rows)}, nil
}
