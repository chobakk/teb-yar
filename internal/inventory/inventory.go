// Package inventory covers stock levels, kardex, stock documents, transfers, stock counts, consignments and stock reports.
package inventory

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"tebyar/internal/core"
)

func Register(a *core.App) {
	const view, report = "stock.view|stock.docs", "stock.view|reports.view"
	a.Handle("GET /api/stock", report, stockList)
	a.Handle("GET /api/stock/summary", report, stockSummary)
	a.Handle("GET /api/stock/kardex", report, kardex)
	a.Handle("GET /api/stock/movements", report, movements)
	a.Handle("GET /api/stock/turnover", report, turnover)
	a.Handle("GET /api/stock/stagnant", report, stagnant)
	a.Handle("GET /api/stock/expiry", report, expiry)
	a.Handle("GET /api/stock/reorder", report+"|purchases.view", reorder)
	a.Handle("GET /api/stock/serials", report, serials)
	a.Handle("GET /api/stock/count-differences", report+"|stock.count", countDifferences)
	a.Handle("GET /api/stock/warehouses", view, allWarehouses)
	a.Handle("GET /api/stock/products/{id}", view+"|stock.count", productInfo)

	a.Handle("GET /api/stock-docs", view, listDocs)
	a.Handle("GET /api/stock-docs/{id}", view, getDoc)
	a.Handle("POST /api/stock-docs", "stock.docs", createDoc)
	a.Handle("PUT /api/stock-docs/{id}", "stock.docs", updateDoc)
	a.Handle("POST /api/stock-docs/{id}/void", "stock.docs", voidDoc)

	a.Handle("GET /api/transfers", view, listTransfers)
	a.Handle("GET /api/transfers/{id}", view, getTransfer)
	a.Handle("POST /api/transfers", "stock.docs", createTransfer)
	a.Handle("PUT /api/transfers/{id}", "stock.docs", updateTransfer)
	a.Handle("POST /api/transfers/{id}/void", "stock.docs", voidTransfer)

	a.Handle("GET /api/stock-counts", "stock.count|stock.view", listCounts)
	a.Handle("GET /api/stock-counts/{id}", "stock.count|stock.view", getCount)
	a.Handle("POST /api/stock-counts", "stock.count", openCount)
	a.Handle("PUT /api/stock-counts/{id}", "stock.count", saveCount)
	a.Handle("POST /api/stock-counts/{id}/post", "stock.count", postCount)
	a.Handle("POST /api/stock-counts/{id}/reopen", "stock.count", reopenCount)
	a.Handle("POST /api/stock-counts/{id}/void", "stock.count", voidCount)

	a.Handle("GET /api/consignments", view, listConsignments)
	a.Handle("GET /api/consignments/{id}", view, getConsignment)
	a.Handle("POST /api/consignments", "stock.docs", createConsignments)
	a.Handle("PUT /api/consignments/{id}", "stock.docs", updateConsignment)
	a.Handle("POST /api/consignments/{id}/return", "stock.docs", returnConsignment)
	a.Handle("POST /api/consignments/{id}/void", "stock.docs", voidConsignment)
}

// item is one line of a stock document or transfer as sent by the page. ID is the stored line when a document is edited.
type item struct {
	ID        int64    `json:"id"`
	ProductID int64    `json:"product_id"`
	Qty       int64    `json:"qty"`
	UnitCost  *int64   `json:"unit_cost"`
	Lot       string   `json:"lot_no"`
	Mfg       string   `json:"mfg_date"`
	Expiry    string   `json:"expiry_date"`
	Serials   []string `json:"serials"`
	Note      string   `json:"note"`

	value int64
	old   core.M // the stored line this one replaces
	same  bool   // stock of the line does not change
}

func (it *item) clean() {
	it.Lot, it.Note = strings.TrimSpace(it.Lot), strings.TrimSpace(it.Note)
	list := []string{}
	for _, s := range it.Serials {
		if s = strings.ToUpper(core.Norm(s)); s != "" {
			list = append(list, s)
		}
	}
	it.Serials = list
}

func (it *item) serialsJSON() string { b, _ := json.Marshal(it.Serials); return string(b) }

// match links each sent line to its stored line and returns the stored lines that were removed.
func match(items []item, stored []core.M) (removed []core.M) {
	left := map[int64]core.M{}
	for _, r := range stored {
		left[core.I(r, "id")] = r
	}
	for i := range items {
		it := &items[i]
		it.old = left[it.ID]
		delete(left, it.ID)
		if it.old == nil {
			it.ID = 0
		}
	}
	for _, r := range stored {
		if left[core.I(r, "id")] != nil {
			removed = append(removed, r)
		}
	}
	return removed
}

// liveMoves lists the movements of a document line that still count, newest first.
func liveMoves(c *core.Ctx, source string, docID, lineID int64) ([]int64, error) {
	rows, err := c.Tx.Rows(`SELECT m.id FROM stock_movements m WHERE m.source_type=? AND m.source_id=? AND m.line_id=? AND m.reversal_of IS NULL AND m.kind NOT IN('revise','revalue')
		AND NOT EXISTS(SELECT 1 FROM stock_movements r WHERE r.reversal_of=m.id) ORDER BY m.id DESC`, source, docID, lineID)
	var ids []int64
	for _, r := range rows {
		ids = append(ids, core.I(r, "id"))
	}
	return ids, err
}

func reverseLine(c *core.Ctx, source string, docID, lineID int64, reason string) error {
	ids, err := liveMoves(c, source, docID, lineID)
	for _, id := range ids {
		if err := c.StockReverse(id, "", reason); err != nil {
			return err
		}
	}
	return err
}

// unitCost is the value of one unit when none was given: average of the warehouse, else of the shop, else the purchase price.
func unitCost(c *core.Ctx, product, warehouse int64) (int64, error) {
	for _, w := range []int64{warehouse, 0} {
		q, v, err := c.StockBalance(product, w)
		if err != nil || q > 0 && v > 0 {
			return core.MulDiv(v, 1000, q), err
		}
	}
	return c.Tx.Int("SELECT purchase_price FROM products WHERE id=?", product)
}

// version of a document whose table has no version column.
func version(c *core.Ctx, docType string, id int64) (int64, error) {
	return c.Tx.Int("SELECT COUNT(*)+1 FROM document_versions WHERE doc_type=? AND doc_id=?", docType, id)
}

func checkVersion(sent, current int64) error {
	if sent != 0 && sent != current {
		return &core.UserError{Status: 409, Msg: "این سند در این فاصله تغییر کرده است. صفحه را دوباره باز کنید و تغییر را تکرار کنید."}
	}
	return nil
}

func needReason(c *core.Ctx) (string, error) {
	var in struct{ Reason string }
	if err := c.Bind(&in); err != nil {
		return "", err
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		return "", core.Errf("دلیل را بنویسید.")
	}
	return in.Reason, nil
}

func lastReason(c *core.Ctx, docType string, id int64) (string, error) {
	return c.Tx.Str("SELECT reason FROM document_versions WHERE doc_type=? AND doc_id=? ORDER BY id DESC LIMIT 1", docType, id)
}

func hideCost(c *core.Ctx, rows []core.M, keys ...string) {
	if c.Can("products.cost") {
		return
	}
	for _, r := range rows {
		for _, k := range keys {
			delete(r, k)
		}
	}
}

func parseSerials(rows []core.M) {
	for _, r := range rows {
		list := []string{}
		json.Unmarshal([]byte(core.S(r, "serials")), &list)
		r["serials"] = list
	}
}

// ---- filters ----

// warehouseFilter limits alias w to ?warehouse_id=, ?branch_id= and the user's branch.
func warehouseFilter(c *core.Ctx) (string, []any) {
	s, args := c.BranchSQL("w.branch_id")
	for k, col := range map[string]string{"warehouse_id": "w.id", "branch_id": "w.branch_id"} {
		if n := c.QInt(k); n > 0 {
			s, args = s+" AND "+col+"=?", append(args, n)
		}
	}
	return s, args
}

const categoryTree = " AND p.category_id IN(WITH RECURSIVE t(id) AS (SELECT ? UNION SELECT x.id FROM product_categories x JOIN t ON x.parent_id=t.id) SELECT id FROM t)"

// productFilter limits alias p to ?category_id= (with subcategories), ?product_id= and ?q=.
func productFilter(c *core.Ctx) (string, []any) {
	s, args := core.SearchLike("p.search", c.Q("q"))
	if n := c.QInt("category_id"); n > 0 {
		s, args = s+categoryTree, append(args, n)
	}
	if n := c.QInt("product_id"); n > 0 {
		s, args = s+" AND p.id=?", append(args, n)
	}
	return s, args
}

// dateFilter limits col to ?from= and ?to=.
func dateFilter(c *core.Ctx, col string) (string, []any, error) {
	s, args := "", []any{}
	for _, f := range [][2]string{{"from", ">="}, {"to", "<="}} {
		if d := c.Q(f[0]); d != "" {
			if !core.ValidDate(d) {
				return "", nil, core.Errf("بازهٔ تاریخ درست نیست.")
			}
			s, args = s+" AND "+col+f[1]+"?", append(args, d)
		}
	}
	return s, args, nil
}

func orderBy(c *core.Ctx, allowed []string, def string) string {
	s := c.Q("sort")
	hidden := (strings.HasSuffix(s, "value") || s == "avg_cost") && !c.Can("products.cost") // the order would tell what hideCost removes
	if slices.Contains(allowed, s) && !hidden {
		if strings.HasSuffix(s, "name") {
			s += " COLLATE FA"
		}
		if c.Q("dir") == "desc" {
			return " ORDER BY " + s + " DESC"
		}
		return " ORDER BY " + s
	}
	return " ORDER BY " + def
}

func joinArgs(lists ...[]any) []any { return slices.Concat(lists...) }

// days reads ?name= as a number of days, falling back to a setting or number.
func days(c *core.Ctx, name string, def int64) (int64, error) {
	n := def
	if c.Q(name) != "" {
		n = c.QInt(name)
	}
	if n < 1 || n > 3650 {
		return 0, core.Errf("تعداد روز باید بین ۱ تا ۳۶۵۰ باشد.")
	}
	return n, nil
}

// ---- links from a movement to its document ----

type ref struct{ title, number, link, party string }

type refs struct {
	c    *core.Ctx
	seen map[string]ref
}

var docTitles = map[string]string{"opening": "موجودی اولیه", "receipt": "رسید انبار", "issue": "حوالهٔ خروج", "adjust": "اصلاح موجودی", "waste": "ضایعات"}

var refSQL = map[string][3]string{ // title, page, query for (number, party, kind)
	"sale":            {"فاکتور فروش", "sales", "SELECT CAST(d.number AS TEXT) number,COALESCE(x.name,'مشتری متفرقه') party,'' kind FROM sales d LEFT JOIN customers x ON x.id=d.customer_id WHERE d.id=?"},
	"sale_return":     {"برگشت از فروش", "sales-returns", "SELECT CAST(d.number AS TEXT) number,COALESCE(x.name,'مشتری متفرقه') party,'' kind FROM sales_returns d LEFT JOIN customers x ON x.id=d.customer_id WHERE d.id=?"},
	"purchase":        {"فاکتور خرید", "purchases", "SELECT CAST(d.number AS TEXT) number,x.name party,'' kind FROM purchases d JOIN suppliers x ON x.id=d.supplier_id WHERE d.id=?"},
	"purchase_return": {"برگشت از خرید", "purchase-returns", "SELECT CAST(d.number AS TEXT) number,x.name party,'' kind FROM purchase_returns d JOIN suppliers x ON x.id=d.supplier_id WHERE d.id=?"},
	"stock_document":  {"سند انبار", "stock-docs", "SELECT CAST(number AS TEXT) number,'' party,kind FROM stock_documents WHERE id=?"},
	"stock_count":     {"انبارگردانی", "stock-count", "SELECT CAST(number AS TEXT) number,'' party,'' kind FROM stock_counts WHERE id=?"},
	"transfer":        {"حوالهٔ انتقال", "transfers", "SELECT CAST(d.number AS TEXT) number,f.name||' ← '||t.name party,'' kind FROM transfers d JOIN warehouses f ON f.id=d.from_warehouse_id JOIN warehouses t ON t.id=d.to_warehouse_id WHERE d.id=?"},
}

func (r *refs) get(source string, id int64) (ref, error) {
	key := fmt.Sprint(source, ":", id)
	if v, ok := r.seen[key]; ok {
		return v, nil
	}
	v := ref{title: source}
	if q, ok := refSQL[source]; ok {
		row, err := r.c.Tx.Row(q[2], id)
		if err != nil && err != core.ErrNotFound {
			return v, err
		}
		v = ref{q[0], core.S(row, "number"), fmt.Sprintf("#/%s/%d", q[1], id), core.S(row, "party")}
		if t := docTitles[core.S(row, "kind")]; t != "" {
			v.title = t
		}
	}
	r.seen[key] = v
	return v, nil
}

func addRefs(c *core.Ctx, rows []core.M) error {
	r := refs{c, map[string]ref{}}
	for _, m := range rows {
		v, err := r.get(core.S(m, "source_type"), core.I(m, "source_id"))
		if err != nil {
			return err
		}
		m["doc_title"], m["doc_number"], m["doc_link"], m["party_name"] = v.title, v.number, v.link, v.party
	}
	return nil
}

func allWarehouses(c *core.Ctx) (any, error) {
	return c.Tx.Rows("SELECT w.id,w.name,w.branch_id,b.name AS branch_name FROM warehouses w JOIN branches b ON b.id=w.branch_id WHERE w.active=1 ORDER BY w.id")
}
