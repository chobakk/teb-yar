package catalog

import (
	"encoding/json"
	"fmt"
	"strings"

	"tebyar/internal/core"
)

// flag is a yes/no column: 0/1 in the database, also true/false in a request.
type flag int64

func (f *flag) UnmarshalJSON(b []byte) error {
	*f = 0
	if s := string(b); s == "true" || s == "1" {
		*f = 1
	}
	return nil
}

type attr struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type barcode struct {
	Barcode string `json:"barcode"`
	UnitID  int64  `json:"unit_id"` // 0 = base unit
}
type unit struct {
	UnitID int64  `json:"unit_id"`
	Name   string `json:"unit_name"` // instead of unit_id: found or created
	Factor int64  `json:"factor"`
}
type levelPrice struct {
	LevelID int64 `json:"level_id"`
	Price   int64 `json:"price"`
}

// product is the request body. In an edit, fields left out keep their value; a list that is present replaces the old one.
type product struct {
	Code          string       `json:"code"`
	Name          string       `json:"name"`
	Description   string       `json:"description"`
	CategoryID    *int64       `json:"category_id"`
	CategoryName  string       `json:"category_name"` // *_name: found or created
	BrandID       *int64       `json:"brand_id"`
	BrandName     string       `json:"brand_name"`
	Model         string       `json:"model"`
	UnitID        int64        `json:"unit_id"`
	UnitName      string       `json:"unit_name"`
	PurchasePrice int64        `json:"purchase_price"`
	SalePrice     int64        `json:"sale_price"`
	DiscountRate  int64        `json:"discount_rate"`
	TaxRate       *int64       `json:"tax_rate"`
	MinStock      int64        `json:"min_stock"`
	IsService     flag         `json:"is_service"`
	TrackSerial   flag         `json:"track_serial"`
	TrackExpiry   flag         `json:"track_expiry"`
	ImageID       *int64       `json:"image_id"`
	Active        flag         `json:"active"`
	UpdatedAt     string       `json:"updated_at"` // of the copy being edited
	Attrs         []attr       `json:"attrs"`
	Barcodes      []barcode    `json:"barcodes"`
	Units         []unit       `json:"units"`
	Prices        []levelPrice `json:"prices"`

	OpeningDate string      `json:"opening_date"`
	Opening     []openInput `json:"opening"`
	Reason      string      `json:"reason"`
}

var letters = strings.NewReplacer("ي", "ی", "ك", "ک", "\u00a0", " ")

// tidy cleans a name for storage: Persian letters, single spaces; ZWNJ stays.
func tidy(s string) string { return strings.Join(strings.Fields(letters.Replace(s)), " ") }

func listProducts(c *core.Ctx) (any, error) {
	stock, args := stockSQL(c)
	from := " FROM products p JOIN units u ON u.id=p.unit_id LEFT JOIN brands b ON b.id=p.brand_id LEFT JOIN product_categories k ON k.id=p.category_id LEFT JOIN " + stock + " s ON s.product_id=p.id WHERE 1"
	w, more := core.SearchLike("p.search", c.Q("q"))
	args = append(args, more...)
	if ids := c.Q("ids"); ids != "" {
		list, err := json.Marshal(strings.Split(ids, ","))
		if err != nil {
			return nil, err
		}
		w += " AND p.id IN(SELECT CAST(value AS INTEGER) FROM json_each(?))"
		args = append(args, string(list))
	}
	if n := c.QInt("category_id"); n != 0 {
		w += categoryFilter
		args = append(args, n)
	}
	if n := c.QInt("brand_id"); n != 0 {
		w += " AND p.brand_id=?"
		args = append(args, n)
	}
	switch c.Q("active") {
	case "0":
		w += " AND p.active=0"
	case "1":
		w += " AND p.active=1"
	}
	switch c.Q("stock") {
	case "in":
		w += " AND s.qty>0"
	case "out":
		w += " AND p.is_service=0 AND COALESCE(s.qty,0)=0"
	case "low":
		w += " AND p.is_service=0 AND p.min_stock>0 AND COALESCE(s.qty,0)<=p.min_stock"
	}
	if c.Q("has_expiry") == "1" {
		w += " AND p.track_expiry=1"
	}
	cost := c.Can("products.cost")
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT p.id,p.code,p.name,p.model,p.image_id,p.category_id,k.name AS category_name,p.brand_id,b.name AS brand_name,p.unit_id,u.name AS unit_name,
		p.purchase_price,p.sale_price,p.discount_rate,p.min_stock,p.is_service,p.track_serial,p.track_expiry,p.active,p.updated_at,
		(SELECT barcode FROM product_barcodes x WHERE x.product_id=p.id ORDER BY rowid LIMIT 1) AS barcode,
		COALESCE(s.qty,0) AS stock,COALESCE(s.value,0) AS stock_value`+from+w+" ORDER BY "+orderBy(c.Q("sort"), c.Q("dir"), cost)+" LIMIT ? OFFSET ?", append(args, limit, offset)...)
	if err != nil {
		return nil, err
	}
	t, err := c.Tx.Row("SELECT COUNT(*) AS n,COALESCE(SUM(s.value),0) AS v"+from+w, args...)
	if err != nil {
		return nil, err
	}
	sums := M{}
	if cost {
		sums["stock_value"] = t["v"]
	} else {
		hide(rows, "purchase_price", "stock_value")
	}
	return M{"rows": rows, "total": t["n"], "sums": sums}, nil
}

const categoryFilter = " AND p.category_id IN(WITH RECURSIVE t(id) AS (SELECT ? UNION SELECT x.id FROM product_categories x JOIN t ON x.parent_id=t.id) SELECT id FROM t)"

func hide(rows []M, keys ...string) {
	for _, r := range rows {
		for _, k := range keys {
			delete(r, k)
		}
	}
}

func orderBy(key, dir string, cost bool) string {
	cols := map[string]string{"code": "length(p.code)|p.code", "name": "p.name COLLATE FA", "category_name": "k.name COLLATE FA", "brand_name": "b.name COLLATE FA", "sale_price": "p.sale_price", "stock": "COALESCE(s.qty,0)", "min_stock": "p.min_stock", "updated_at": "p.updated_at"}
	if cost {
		cols["purchase_price"], cols["stock_value"] = "p.purchase_price", "COALESCE(s.value,0)"
	}
	col, ok := cols[key]
	if !ok {
		return "p.name,p.id"
	}
	d := " ASC"
	if dir == "desc" {
		d = " DESC"
	}
	return strings.ReplaceAll(col, "|", d+",") + d + ",p.id"
}

// stockSQL is a sub-query with quantity and value per product in the warehouses the user may see.
func stockSQL(c *core.Ctx) (string, []any) {
	b, args := c.BranchSQL("w.branch_id")
	return "(SELECT sb.product_id,SUM(sb.qty) AS qty,SUM(sb.value) AS value FROM stock_balances sb JOIN warehouses w ON w.id=sb.warehouse_id WHERE 1" + b + " GROUP BY sb.product_id)", args
}

func getProduct(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	p, err := c.Tx.Row(`SELECT p.*,u.name AS unit_name,b.name AS brand_name,k.name AS category_name FROM products p JOIN units u ON u.id=p.unit_id
		LEFT JOIN brands b ON b.id=p.brand_id LEFT JOIN product_categories k ON k.id=p.category_id WHERE p.id=?`, id)
	if err != nil {
		return nil, err
	}
	delete(p, "search")
	p["attrs"] = json.RawMessage(core.S(p, "attrs"))
	br, ba := c.BranchSQL("w.branch_id")
	for key, q := range map[string]string{
		"barcodes": "SELECT b.barcode,COALESCE(b.unit_id,0) AS unit_id,COALESCE(u.name,'') AS unit_name FROM product_barcodes b LEFT JOIN units u ON u.id=b.unit_id WHERE b.product_id=? ORDER BY b.rowid",
		"units":    "SELECT x.unit_id,u.name AS unit_name,x.factor FROM product_units x JOIN units u ON u.id=x.unit_id WHERE x.product_id=? ORDER BY x.factor",
		"prices":   "SELECT x.level_id,l.name AS level_name,x.price FROM product_prices x JOIN price_levels l ON l.id=x.level_id WHERE x.product_id=? ORDER BY l.sort,l.id",
	} {
		if p[key], err = c.Tx.Rows(q, id); err != nil {
			return nil, err
		}
	}
	args := append([]any{id}, ba...)
	stock, err := c.Tx.Rows("SELECT w.id AS warehouse_id,w.name AS warehouse_name,s.qty,s.value FROM stock_balances s JOIN warehouses w ON w.id=s.warehouse_id WHERE s.product_id=? AND s.qty>0"+br+" ORDER BY w.id", args...)
	if err != nil {
		return nil, err
	}
	batches, err := c.Tx.Rows(`SELECT w.name AS warehouse_name,l.lot_no,l.mfg_date,l.expiry_date,SUM(l.qty_left) AS qty FROM stock_layers l JOIN warehouses w ON w.id=l.warehouse_id
		WHERE l.product_id=? AND l.qty_left>0 AND (l.lot_no<>'' OR l.expiry_date<>'')`+br+" GROUP BY w.id,l.lot_no,l.mfg_date,l.expiry_date ORDER BY l.expiry_date='',l.expiry_date,l.lot_no", args...)
	if err != nil {
		return nil, err
	}
	serials, err := c.Tx.Rows("SELECT s.serial,w.name AS warehouse_name FROM product_serials s JOIN warehouses w ON w.id=s.warehouse_id WHERE s.product_id=? AND s.status='in_stock'"+br+" ORDER BY s.serial", args...)
	if err != nil {
		return nil, err
	}
	var qty, value int64
	for _, s := range stock {
		qty += core.I(s, "qty")
		value += core.I(s, "value")
	}
	if p["moved"], err = moved(c, id); err != nil {
		return nil, err
	}
	if p["used"], err = used(c, id); err != nil {
		return nil, err
	}
	p["stock"], p["batches"], p["serials"], p["stock_qty"], p["stock_value"] = stock, batches, serials, qty, value
	if !c.Can("products.cost") {
		hide(stock, "value")
		hide([]M{p}, "purchase_price", "stock_value")
	}
	return p, nil
}

func moved(c *core.Ctx, id int64) (bool, error) {
	n, err := c.Tx.Int("SELECT EXISTS(SELECT 1 FROM stock_movements WHERE product_id=?)", id)
	return n == 1, err
}

// used tells whether any document mentions the product, voided ones included.
func used(c *core.Ctx, id int64) (bool, error) {
	n, err := c.Tx.Int(`SELECT EXISTS(SELECT 1 FROM stock_movements WHERE product_id=?1) OR EXISTS(SELECT 1 FROM sale_items WHERE product_id=?1) OR EXISTS(SELECT 1 FROM purchase_items WHERE product_id=?1)
		OR EXISTS(SELECT 1 FROM purchase_order_items WHERE product_id=?1) OR EXISTS(SELECT 1 FROM stock_document_items WHERE product_id=?1) OR EXISTS(SELECT 1 FROM stock_count_items WHERE product_id=?1)
		OR EXISTS(SELECT 1 FROM transfer_items WHERE product_id=?1) OR EXISTS(SELECT 1 FROM consignments WHERE product_id=?1)`, id)
	return n == 1, err
}

func postProduct(c *core.Ctx) (any, error) {
	p := product{Active: 1}
	if err := c.Bind(&p); err != nil {
		return nil, err
	}
	id, err := create(c, &p)
	return M{"id": id, "code": p.Code}, err
}

func putProduct(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := load(c, id)
	if err != nil {
		return nil, err
	}
	p, err := load(c, id) // again, not a copy: decoding would write through the shared pointers
	if err != nil {
		return nil, err
	}
	if err := c.Bind(&p); err != nil {
		return nil, err
	}
	if p.UpdatedAt != old.UpdatedAt {
		return nil, core.Errf("این کالا بعد از باز شدن فرم تغییر کرده است. صفحه را دوباره باز کنید و تغییر خود را تکرار کنید.")
	}
	if !c.Can("products.cost") { // cannot see it, so cannot mean to change it
		p.PurchasePrice = old.PurchasePrice
	}
	return M{"id": id, "code": p.Code}, update(c, id, old, &p)
}

// load reads the stored product; its lists are nil.
func load(c *core.Ctx, id int64) (p product, err error) {
	r, err := c.Tx.Row("SELECT * FROM products WHERE id=?", id)
	if err != nil {
		return p, err
	}
	delete(r, "attrs")
	b, err := json.Marshal(r)
	if err != nil {
		return p, err
	}
	return p, json.Unmarshal(b, &p)
}

func create(c *core.Ctx, p *product) (int64, error) {
	if err := p.check(c, 0); err != nil {
		return 0, err
	}
	m := p.row(c)
	m["created_at"] = c.Stamp()
	id, err := c.Tx.Insert("products", m)
	if err != nil {
		return 0, err
	}
	if p.Reason == "" {
		p.Reason = "ثبت کالا"
	}
	if err := p.saveLists(c, id, product{}); err != nil {
		return 0, err
	}
	c.Audit("create", "product", id, fmt.Sprintf("ثبت کالای %s (کد %s)", p.Name, p.Code), nil, m)
	return id, p.saveOpening(c, id)
}

func update(c *core.Ctx, id int64, old product, p *product) error {
	if err := p.check(c, id); err != nil {
		return err
	}
	lock, err := moved(c, id)
	if err != nil {
		return err
	}
	if old.IsService == 1 && !lock { // a sold service must stay one, or its invoice could no longer be edited
		if lock, err = used(c, id); err != nil {
			return err
		}
	}
	if lock && (p.IsService != old.IsService || p.TrackSerial != old.TrackSerial || p.TrackExpiry != old.TrackExpiry) {
		return core.Errf("«%s» در سندها استفاده شده است؛ نوع کالا و پیگیری سریال و انقضا دیگر عوض نمی‌شود.", old.Name)
	}
	if lock && len(p.Opening) > 0 {
		return core.Errf("برای «%s» قبلاً موجودی ثبت شده است؛ برای تغییر آن از سندهای انبار استفاده کنید.", old.Name)
	}
	if p.Reason == "" {
		p.Reason = "ویرایش کالا"
	}
	m := p.row(c)
	if err := c.Tx.Update("products", id, m); err != nil {
		return err
	}
	if err := p.saveLists(c, id, old); err != nil {
		return err
	}
	c.Audit("update", "product", id, fmt.Sprintf("ویرایش کالای %s (کد %s)", p.Name, p.Code), old.row(c), m)
	return p.saveOpening(c, id)
}

func (p *product) row(c *core.Ctx) M {
	m := M{"code": p.Code, "name": p.Name, "description": p.Description, "category_id": p.CategoryID, "brand_id": p.BrandID, "model": p.Model, "unit_id": p.UnitID,
		"purchase_price": p.PurchasePrice, "sale_price": p.SalePrice, "discount_rate": p.DiscountRate, "tax_rate": p.TaxRate, "min_stock": p.MinStock,
		"is_service": int64(p.IsService), "track_serial": int64(p.TrackSerial), "track_expiry": int64(p.TrackExpiry), "image_id": p.ImageID, "active": int64(p.Active), "updated_at": c.Stamp()}
	if p.Attrs != nil {
		b, _ := json.Marshal(p.Attrs)
		m["attrs"] = string(b)
	}
	return m
}

// check cleans and validates everything, resolves names to ids and chooses a code.
func (p *product) check(c *core.Ctx, id int64) (err error) {
	p.Name, p.Model, p.Description = tidy(p.Name), tidy(p.Model), strings.TrimSpace(letters.Replace(p.Description))
	if p.Name == "" {
		return core.Errf("نام کالا را وارد کنید.")
	}
	if p.PurchasePrice < 0 || p.SalePrice < 0 || p.MinStock < 0 {
		return core.Errf("قیمت و حداقل موجودی «%s» نمی‌تواند منفی باشد.", p.Name)
	}
	if p.DiscountRate < 0 || p.DiscountRate > 10000 || p.TaxRate != nil && (*p.TaxRate < 0 || *p.TaxRate > 10000) {
		return core.Errf("درصد تخفیف و مالیات «%s» باید بین ۰ تا ۱۰۰ باشد.", p.Name)
	}
	if p.IsService == 1 {
		p.TrackSerial, p.TrackExpiry, p.MinStock = 0, 0, 0
		if len(p.Opening) > 0 {
			return core.Errf("«%s» خدمات است و موجودی ندارد.", p.Name)
		}
	}
	if err := p.checkCode(c, id); err != nil {
		return err
	}
	if err := p.resolveNames(c); err != nil {
		return err
	}
	if id != 0 { // recorded quantities are in the base unit
		n, err := c.Tx.Int("SELECT COUNT(*) FROM products p WHERE id=? AND unit_id<>? AND EXISTS(SELECT 1 FROM stock_movements m WHERE m.product_id=p.id)", id, p.UnitID)
		if err != nil {
			return err
		}
		if n > 0 {
			return core.Errf("واحد اصلی «%s» پس از ثبت گردش انبار تغییر نمی‌کند؛ برای واحد دیگر، واحد فرعی تعریف کنید.", p.Name)
		}
	}
	if err := p.checkUnits(c, id); err != nil {
		return err
	}
	if err := p.checkBarcodes(c, id); err != nil {
		return err
	}
	attrs := p.Attrs[:0]
	for _, a := range p.Attrs {
		if a = (attr{tidy(a.Name), tidy(a.Value)}); a.Name != "" && a.Value != "" {
			attrs = append(attrs, a)
		}
	}
	p.Attrs = attrs
	seen := map[int64]bool{1: true} // level 1 is sale_price itself
	for _, l := range p.Prices {
		if l.Price < 0 || seen[l.LevelID] {
			return core.Errf("قیمت سطح‌های فروش «%s» درست نیست.", p.Name)
		}
		seen[l.LevelID] = true
	}
	if p.ImageID != nil {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM attachments WHERE id=? AND owner_type='product' AND owner_id IN(0,?) AND mime LIKE 'image/%'", *p.ImageID, id)
		if err != nil {
			return err
		}
		if n == 0 {
			return core.Errf("تصویر کالا پیدا نشد؛ آن را دوباره انتخاب کنید.")
		}
	}
	return nil
}

func (p *product) checkCode(c *core.Ctx, id int64) error {
	p.Code = tidy(asciiDigits(p.Code))
	if p.Code == "" {
		for {
			n, err := c.Next("product")
			if err != nil {
				return err
			}
			p.Code = fmt.Sprint(1000 + n)
			owner, err := codeOwner(c, p.Code, id)
			if err != nil {
				return err
			}
			if owner == "" {
				return nil
			}
		}
	}
	owner, err := codeOwner(c, p.Code, id)
	if err == nil && owner != "" {
		err = core.Errf("کد %s برای «%s» استفاده شده است؛ کد دیگری وارد کنید.", p.Code, owner)
	}
	return err
}

// codeOwner names another product whose code or barcode is this text: the scanner could not tell the two apart.
func codeOwner(c *core.Ctx, code string, id int64) (string, error) {
	n := core.Norm(code)
	return c.Tx.Str("SELECT name FROM products WHERE id<>?1 AND (lower(code)=?2 OR id=(SELECT product_id FROM product_barcodes WHERE barcode=?2)) LIMIT 1", id, n)
}

func asciiDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return r - '۰' + '0'
		case r >= '٠' && r <= '٩':
			return r - '٠' + '0'
		}
		return r
	}, s)
}

func (p *product) resolveNames(c *core.Ctx) (err error) {
	if p.CategoryName != "" {
		if p.CategoryID, err = findOrCreate(c, "product_categories", p.CategoryName); err != nil {
			return err
		}
	}
	if p.BrandName != "" {
		if p.BrandID, err = findOrCreate(c, "brands", p.BrandName); err != nil {
			return err
		}
	}
	if p.UnitName != "" {
		u, err := findOrCreate(c, "units", p.UnitName)
		if err != nil {
			return err
		}
		p.UnitID = *u
	}
	if p.UnitID == 0 {
		p.UnitID = 1
	}
	return nil
}

func findOrCreate(c *core.Ctx, table, name string) (*int64, error) {
	name = tidy(name)
	key := core.Norm(name)
	rows, err := c.Tx.Rows("SELECT id,name FROM " + table + " ORDER BY id")
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if core.Norm(core.S(r, "name")) == key {
			id := core.I(r, "id")
			return &id, nil
		}
	}
	id, err := c.Tx.Insert(table, M{"name": name})
	return &id, err
}

func (p *product) checkUnits(c *core.Ctx, id int64) error {
	seen := map[int64]bool{p.UnitID: true}
	for i := range p.Units {
		u := &p.Units[i]
		if u.UnitID == 0 && u.Name != "" {
			n, err := findOrCreate(c, "units", u.Name)
			if err != nil {
				return err
			}
			u.UnitID = *n
		}
		if u.UnitID == 0 || u.Factor <= 0 {
			return core.Errf("برای هر واحد فرعی، نام واحد و تعداد آن را وارد کنید.")
		}
		if seen[u.UnitID] {
			return core.Errf("واحدهای کالا نباید تکراری باشند.")
		}
		seen[u.UnitID] = true
	}
	if p.Units == nil && id != 0 {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM product_units WHERE product_id=? AND unit_id=?", id, p.UnitID)
		if err != nil {
			return err
		}
		if n > 0 {
			return core.Errf("واحدهای کالا نباید تکراری باشند.")
		}
	}
	for _, b := range p.Barcodes {
		if p.Units != nil && b.UnitID != 0 && !seen[b.UnitID] {
			return core.Errf("واحد بارکد %s در واحدهای این کالا نیست.", b.Barcode)
		}
	}
	return nil
}

func (p *product) checkBarcodes(c *core.Ctx, id int64) error {
	if p.Barcodes == nil {
		return nil
	}
	list, seen := []barcode{}, map[string]bool{}
	for _, b := range p.Barcodes {
		b.Barcode = core.Norm(b.Barcode)
		if b.Barcode == "" {
			continue
		}
		if !printable(b.Barcode) {
			return core.Errf("بارکد «%s» فقط می‌تواند عدد و حرف انگلیسی داشته باشد.", b.Barcode)
		}
		if seen[b.Barcode] {
			return core.Errf("بارکد %s دو بار وارد شده است.", b.Barcode)
		}
		seen[b.Barcode] = true
		owner, err := codeOwner(c, b.Barcode, id)
		if err != nil {
			return err
		}
		if owner != "" {
			return core.Errf("بارکد %s برای «%s» ثبت شده است.", b.Barcode, owner)
		}
		if b.UnitID == p.UnitID {
			b.UnitID = 0
		}
		list = append(list, b)
	}
	p.Barcodes = list
	return nil
}

func printable(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' })
}

func (p *product) saveLists(c *core.Ctx, id int64, old product) error {
	if p.Units != nil {
		if _, err := c.Tx.Exec("DELETE FROM product_units WHERE product_id=?", id); err != nil {
			return err
		}
		for _, u := range p.Units {
			if _, err := c.Tx.Insert("product_units", M{"product_id": id, "unit_id": u.UnitID, "factor": u.Factor}); err != nil {
				return err
			}
		}
	}
	if p.Barcodes != nil {
		if _, err := c.Tx.Exec("DELETE FROM product_barcodes WHERE product_id=?", id); err != nil {
			return err
		}
		for _, b := range p.Barcodes {
			if err := addBarcode(c, id, b.Barcode, b.UnitID); err != nil {
				return err
			}
		}
	}
	for _, x := range []struct {
		field    string
		old, new int64
	}{{"purchase_price", old.PurchasePrice, p.PurchasePrice}, {"sale_price", old.SalePrice, p.SalePrice}} {
		if err := logPrice(c, id, x.field, x.old, x.new, p.Reason); err != nil {
			return err
		}
	}
	if p.Prices != nil {
		rows, err := c.Tx.Rows("SELECT level_id FROM product_prices WHERE product_id=?", id)
		if err != nil {
			return err
		}
		want := map[int64]int64{}
		for _, r := range rows {
			want[core.I(r, "level_id")] = 0
		}
		for _, l := range p.Prices {
			want[l.LevelID] = l.Price
		}
		for level, price := range want {
			if err := setLevelPrice(c, id, level, price, p.Reason); err != nil {
				return err
			}
		}
	}
	if old.ImageID != nil && (p.ImageID == nil || *p.ImageID != *old.ImageID) {
		if _, err := c.Tx.Exec("DELETE FROM attachments WHERE id=? AND owner_type='product' AND owner_id=?", *old.ImageID, id); err != nil {
			return err
		}
	}
	if p.ImageID != nil {
		if _, err := c.Tx.Exec("UPDATE attachments SET owner_id=? WHERE id=? AND owner_id=0", id, *p.ImageID); err != nil {
			return err
		}
	}
	return reindex(c, "id=?", id)
}

func addBarcode(c *core.Ctx, id int64, code string, unitID int64) error {
	m := M{"barcode": code, "product_id": id}
	if unitID != 0 {
		m["unit_id"] = unitID
	}
	_, err := c.Tx.Insert("product_barcodes", m)
	return err
}

// setLevelPrice stores the price of one level; 0 removes it, so that the retail price applies.
func setLevelPrice(c *core.Ctx, id, level, price int64, reason string) error {
	old, err := c.Tx.Int("SELECT price FROM product_prices WHERE product_id=? AND level_id=?", id, level)
	if err != nil {
		return err
	}
	if price == 0 {
		_, err = c.Tx.Exec("DELETE FROM product_prices WHERE product_id=? AND level_id=?", id, level)
	} else {
		_, err = c.Tx.Exec("INSERT INTO product_prices(product_id,level_id,price) VALUES(?,?,?) ON CONFLICT(product_id,level_id) DO UPDATE SET price=excluded.price", id, level, price)
	}
	if err != nil {
		return err
	}
	return logPrice(c, id, fmt.Sprintf("level:%d", level), old, price, reason)
}

func logPrice(c *core.Ctx, id int64, field string, old, new int64, reason string) error {
	if old == new {
		return nil
	}
	_, err := c.Tx.Insert("price_history", M{"product_id": id, "field": field, "old_price": old, "new_price": new, "at": c.Stamp(), "user_id": c.UserID(), "reason": reason})
	return err
}

// reindex rebuilds the search text of the products matching a condition on the products table.
func reindex(c *core.Ctx, where string, args ...any) error {
	rows, err := c.Tx.Rows(`SELECT id,name||' '||code||' '||model||' '||COALESCE((SELECT name FROM brands b WHERE b.id=brand_id),'')||' '||
		COALESCE((SELECT group_concat(barcode,' ') FROM product_barcodes x WHERE x.product_id=products.id),'') AS t FROM products WHERE `+where, args...)
	if err != nil {
		return err
	}
	for _, r := range rows {
		if _, err := c.Tx.Exec("UPDATE products SET search=? WHERE id=?", core.Norm(core.S(r, "t")), r["id"]); err != nil {
			return err
		}
	}
	return nil
}

func deleteProduct(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	p, err := c.Tx.Row("SELECT * FROM products WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	u, err := used(c, id)
	if err != nil {
		return nil, err
	}
	if u {
		return nil, core.Errf("«%s» در سندها استفاده شده و حذف نمی‌شود. به جای حذف، آن را غیرفعال کنید تا در فروش و خرید دیده نشود.", core.S(p, "name"))
	}
	rule, err := c.Tx.Str("SELECT name FROM discount_rules WHERE product_id=?", id)
	if err != nil {
		return nil, err
	}
	if rule != "" {
		return nil, core.Errf("تخفیف خودکار «%s» برای این کالاست. اول آن تخفیف را حذف یا برای کالای دیگری تنظیم کنید.", rule)
	}
	if _, err := c.Tx.Exec("DELETE FROM attachments WHERE owner_type='product' AND owner_id=?", id); err != nil {
		return nil, err
	}
	if _, err := c.Tx.Exec("DELETE FROM products WHERE id=?", id); err != nil {
		return nil, err
	}
	c.Audit("delete", "product", id, fmt.Sprintf("حذف کالای %s (کد %s)", core.S(p, "name"), core.S(p, "code")), p, nil)
	return nil, nil
}

func setActive(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct{ Active flag }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := c.Tx.Update("products", id, M{"active": int64(in.Active), "updated_at": c.Stamp()}); err != nil {
		return nil, err
	}
	name, err := c.Tx.Str("SELECT name FROM products WHERE id=?", id)
	text := "غیرفعال کردن کالای "
	if in.Active == 1 {
		text = "فعال کردن کالای "
	}
	c.Audit("update", "product", id, text+name, nil, nil)
	return nil, err
}

// makeBarcodes gives every listed product without a barcode an internal one, and answers with the barcode of each.
func makeBarcodes(c *core.Ctx) (any, error) {
	var in struct{ IDs []int64 }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	out := []M{}
	for _, id := range in.IDs {
		name, err := c.Tx.Str("SELECT name FROM products WHERE id=?", id)
		if err != nil {
			return nil, err
		}
		if name == "" {
			return nil, core.ErrNotFound
		}
		code, err := c.Tx.Str("SELECT barcode FROM product_barcodes WHERE product_id=? ORDER BY rowid LIMIT 1", id)
		if err != nil {
			return nil, err
		}
		for n := id; code == ""; n += 1_000_000 {
			try := internalBarcode(n)
			owner, err := codeOwner(c, try, 0)
			if err != nil {
				return nil, err
			}
			if owner != "" {
				continue
			}
			code = try
			if err := addBarcode(c, id, code, 0); err != nil {
				return nil, err
			}
			if err := reindex(c, "id=?", id); err != nil {
				return nil, err
			}
			c.Audit("update", "product", id, "ساخت بارکد داخلی "+code+" برای "+name, nil, nil)
		}
		out = append(out, M{"id": id, "barcode": code})
	}
	return M{"rows": out}, nil
}

// internalBarcode has the form of an EAN-8 starting with 2, the range reserved for use inside a shop. Short codes fit small labels.
func internalBarcode(n int64) string {
	body := fmt.Sprintf("2%06d", n)
	sum := 0
	for i := range body {
		d := int(body[len(body)-1-i] - '0')
		if i%2 == 0 {
			d *= 3
		}
		sum += d
	}
	return body + fmt.Sprint((10-sum%10)%10)
}
