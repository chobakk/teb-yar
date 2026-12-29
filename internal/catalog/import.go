package catalog

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"tebyar/internal/core"
	"tebyar/internal/xlsx"
)

// The import has no state on the server: read returns all cells, the page sends them back with the chosen columns.

const maxImportRows = 20000

// importField is one thing a column can hold. Titles are compared after headKey.
type importField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	typ      string
	exact    []string
	contains []string
}

var importFields = []importField{ // the order of the looser "contains" search: specific titles first
	{"min_stock", "حداقل موجودی", xlsx.Qty, []string{"حداقل", "نقطه سفارش", "حد سفارش", "کف موجودی", "min"}, []string{"حداقل", "نقطه سفارش"}},
	{"expiry", "تاریخ انقضا", xlsx.Text, []string{"انقضا", "انقضاء", "تاریخ انقضاء", "exp", "expiry", "expiry date"}, []string{"انقضا"}},
	{"barcode", "بارکد", xlsx.Text, []string{"barcode", "ean", "gtin", "بار کد"}, []string{"بارکد", "بار کد", "barcode"}},
	{"lot", "سری ساخت", xlsx.Text, []string{"سری", "بچ", "بچ نامبر", "شماره سری", "lot", "batch", "lot no", "batch no"}, []string{"سری ساخت", "batch"}},
	{"purchase_price", "قیمت خرید", xlsx.Money, []string{"خرید", "فی خرید", "بهای خرید", "مبلغ خرید", "قیمت تمام شده", "بهای تمام شده", "buy price", "cost"}, []string{"خرید", "تمام شده"}},
	{"sale_price", "قیمت فروش", xlsx.Money, []string{"فروش", "قیمت", "فی", "فی فروش", "نرخ", "مبلغ", "قیمت واحد", "قیمت مصرف کننده", "مصرف کننده", "price", "sale price"}, []string{"قیمت فروش", "فی فروش", "مصرف کننده", "قیمت", "price"}},
	{"stock", "موجودی", xlsx.Qty, []string{"تعداد", "مقدار", "موجودی انبار", "موجودی فعلی", "stock", "qty", "quantity", "count"}, []string{"موجودی", "تعداد"}},
	{"code", "کد کالا", xlsx.Text, []string{"کد", "کد جنس", "کد محصول", "شناسه", "شناسه کالا", "code", "sku"}, []string{"کد کالا", "کد محصول"}},
	{"category", "دسته", xlsx.Text, []string{"دسته بندی", "گروه", "گروه کالا", "نوع", "نوع کالا", "category", "group"}, []string{"دسته", "گروه"}},
	{"brand", "برند", xlsx.Text, []string{"مارک", "سازنده", "شرکت", "شرکت سازنده", "تولید کننده", "تولیدکننده", "brand"}, []string{"برند", "مارک", "سازنده"}},
	{"model", "مدل", xlsx.Text, []string{"model", "تیپ"}, []string{"مدل"}},
	{"unit", "واحد", xlsx.Text, []string{"واحد شمارش", "واحد کالا", "واحد اندازه گیری", "unit"}, []string{"واحد"}},
	{"description", "توضیحات", xlsx.Text, []string{"توضیح", "ملاحظات", "مشخصات", "description", "note"}, []string{"توضیح", "ملاحظات"}},
	{"name", "نام کالا", xlsx.Text, []string{"نام", "کالا", "محصول", "نام محصول", "شرح", "شرح کالا", "عنوان", "عنوان کالا", "نام جنس", "جنس", "اجناس", "name", "product"}, []string{"نام", "شرح کالا", "عنوان"}},
}

// fieldsWithLevels adds one price column per extra price level.
func fieldsWithLevels(c *core.Ctx) ([]importField, error) {
	levels, err := c.Tx.Rows("SELECT id,name FROM price_levels WHERE id<>1 ORDER BY sort,id")
	out := slices.Clone(importFields)
	for i, l := range levels {
		name := core.S(l, "name")
		f := importField{Key: fmt.Sprintf("level:%d", core.I(l, "id")), Label: "قیمت " + name, typ: xlsx.Money, exact: []string{name, "فی " + name}, contains: []string{name}}
		if core.I(l, "id") == 2 {
			f.contains = append(f.contains, "عمده", "همکار")
		}
		out = slices.Insert(out, 5+i, f) // before sale_price, whose "قیمت" would match too
	}
	return out, err
}

var (
	inParens  = regexp.MustCompile(`\([^)]*\)`)
	notALabel = regexp.MustCompile(`(^|\s)(جمع|ارزش|کل)(\s|$)`)
)

// headKey reduces a column title to its letters: "قیمت‌ فروش (تومان)" and "قيمت فروش" become equal.
func headKey(s string) string {
	s = inParens.ReplaceAllString(core.Norm(s), " ")
	for _, w := range []string{"تومان", "ریال"} {
		s = strings.ReplaceAll(s, w, "")
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return r
		}
		return -1
	}, s)
}

// guessColumns finds the column of each field from the titles.
func guessColumns(fields []importField, titles []string) map[string]int {
	out, taken := map[string]int{}, make([]bool, len(titles))
	keys := make([]string, len(titles))
	for i, t := range titles {
		if len([]rune(t)) <= 40 { // longer is a sentence above the table, not a title
			keys[i] = headKey(t)
		}
	}
	find := func(f importField, match func(key string) bool) {
		if _, ok := out[f.Key]; ok {
			return
		}
		for i, k := range keys {
			if k != "" && !taken[i] && match(k) {
				out[f.Key], taken[i] = i, true
				return
			}
		}
	}
	for _, f := range fields {
		for _, e := range append([]string{f.Label}, f.exact...) {
			find(f, func(k string) bool { return k == headKey(e) })
		}
	}
	for i, t := range titles { // "ارزش موجودی", "جمع خرید", "تاریخ خرید": not a field
		n := core.Norm(t)
		taken[i] = taken[i] || notALabel.MatchString(n) || strings.HasPrefix(n, "تاریخ") && !strings.Contains(n, "انقضا")
	}
	for _, f := range fields {
		for _, w := range f.contains {
			find(f, func(k string) bool { return strings.Contains(k, headKey(w)) })
		}
	}
	return out
}

// findHeader returns the row that looks most like column titles, or -1.
func findHeader(fields []importField, rows [][]string) int {
	best, at := 1, -1
	for i := 0; i < len(rows) && i < 30; i++ {
		m := guessColumns(fields, rows[i])
		if n := len(m); n > best {
			best, at = n, i
		}
	}
	return at
}

func importRead(c *core.Ctx) (any, error) {
	rows, err := xlsx.Read(c.R.Body, c.Q("sheet"))
	if err != nil {
		return nil, core.Errf("%s.", err)
	}
	if len(rows) > maxImportRows {
		return nil, core.Errf("فایل بیش از %d سطر دارد؛ آن را به چند فایل تقسیم کنید.", maxImportRows)
	}
	for i, r := range rows {
		rows[i] = append([]string{}, r...) // a blank row is nil, which JSON would show as null
	}
	fields, err := fieldsWithLevels(c)
	if err != nil {
		return nil, err
	}
	at := findHeader(fields, rows)
	return M{"rows": rows, "fields": fields, "header_row": at, "mapping": guessAt(fields, rows, at), "amount_unit": guessUnit(rows, at)}, nil
}

func guessAt(fields []importField, rows [][]string, at int) map[string]int {
	if at < 0 || at >= len(rows) {
		return map[string]int{}
	}
	return guessColumns(fields, rows[at])
}

// guessUnit looks for a written currency in the titles; "" when there is none.
func guessUnit(rows [][]string, header int) string {
	for _, r := range rows[:min(max(header+1, 0), len(rows))] {
		for _, s := range r {
			if s = core.Norm(s); strings.Contains(s, "ریال") {
				return "rial"
			} else if strings.Contains(s, "تومان") {
				return "toman"
			}
		}
	}
	return ""
}

func importGuess(c *core.Ctx) (any, error) {
	var in struct{ Titles []string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	fields, err := fieldsWithLevels(c)
	return M{"mapping": guessColumns(fields, in.Titles)}, err
}

func importTemplate(c *core.Ctx) (any, error) {
	fields, err := fieldsWithLevels(c)
	if err != nil {
		return nil, err
	}
	money := " (تومان)"
	if c.Setting("currency") == "rial" {
		money = " (ریال)"
	}
	order := []string{"name", "code", "barcode", "category", "brand", "model", "unit", "purchase_price", "sale_price", "level", "stock", "min_stock", "expiry", "lot", "description"}
	at := func(f importField) int { key, _, _ := strings.Cut(f.Key, ":"); return slices.Index(order, key) }
	slices.SortStableFunc(fields, func(a, b importField) int { return cmp.Compare(at(a), at(b)) })
	var cols []xlsx.Column
	for _, f := range fields {
		if f.typ == xlsx.Money {
			f.Label += money
		}
		cols = append(cols, xlsx.Column{Label: f.Label, Type: f.typ})
	}
	b, err := core.Bytes(func(w io.Writer) error { return xlsx.Write(w, "کالاها", cols, nil, xlsx.Options{}) })
	if err != nil {
		return nil, err
	}
	return c.File("نمونه فهرست کالا.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", b, false)
}

type importInput struct {
	Rows        [][]string     `json:"rows"`
	HeaderRow   int            `json:"header_row"` // -1 = the file has no titles
	Mapping     map[string]int `json:"mapping"`
	AmountUnit  string         `json:"amount_unit"` // toman or rial
	Update      bool           `json:"update_existing"`
	WarehouseID int64          `json:"warehouse_id"`
	OpeningDate string         `json:"opening_date"`
}

type message struct {
	Level string `json:"level"` // error: the row is left out, warn: imported all the same
	Text  string `json:"text"`
}

type importRow struct {
	Line          int               `json:"line"`
	Status        string            `json:"status"` // new, update, batch (more stock for an earlier row), skip, error
	Code          string            `json:"code"`
	Name          string            `json:"name"`
	Category      string            `json:"category"`
	Brand         string            `json:"brand"`
	Model         string            `json:"model"`
	Unit          string            `json:"unit"`
	Barcodes      []string          `json:"barcodes"`
	PurchasePrice *int64            `json:"purchase_price"`
	SalePrice     *int64            `json:"sale_price"`
	Levels        map[string]*int64 `json:"levels"`
	Stock         *int64            `json:"stock"`
	MinStock      *int64            `json:"min_stock"`
	Expiry        string            `json:"expiry"`
	Lot           string            `json:"lot"`
	Messages      []message         `json:"messages"`

	description string
	productID   int64      // existing product
	first       *importRow // for a batch: the row that holds the product
	track       bool       // the product follows expiry dates
	addStock    bool
}

func (r *importRow) fail(format string, a ...any) {
	r.Status = "error"
	r.Messages = append(r.Messages, message{"error", fmt.Sprintf(format, a...)})
}
func (r *importRow) warn(format string, a ...any) {
	r.Messages = append(r.Messages, message{"warn", fmt.Sprintf(format, a...)})
}

// known is what the database already holds, for matching rows.
type known struct {
	code, barcode map[string]int64
	name          map[string][]int64
	product       map[int64]M
}

func loadKnown(c *core.Ctx) (*known, error) {
	k := &known{map[string]int64{}, map[string]int64{}, map[string][]int64{}, map[int64]M{}}
	rows, err := c.Tx.Rows("SELECT id,code,name,purchase_price,sale_price,is_service,track_serial,track_expiry,EXISTS(SELECT 1 FROM stock_movements m WHERE m.product_id=p.id) AS moved FROM products p")
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		id, name := core.I(r, "id"), core.Norm(core.S(r, "name"))
		k.product[id] = r
		k.code[core.Norm(core.S(r, "code"))] = id
		k.name[name] = append(k.name[name], id)
	}
	rows, err = c.Tx.Rows("SELECT barcode,product_id FROM product_barcodes")
	for _, r := range rows {
		k.barcode[core.S(r, "barcode")] = core.I(r, "product_id")
	}
	return k, err
}

// plan reads every row and decides what would happen to it. Preview and apply share it.
func (in *importInput) plan(c *core.Ctx) (out []*importRow, blank int, err error) {
	if len(in.Rows) > maxImportRows {
		return nil, 0, core.Errf("فایل بیش از %d سطر دارد؛ آن را به چند فایل تقسیم کنید.", maxImportRows)
	}
	for f, col := range in.Mapping {
		if col < 0 {
			delete(in.Mapping, f)
		}
	}
	_, hasName := in.Mapping["name"]
	_, hasCode := in.Mapping["code"]
	_, hasBarcode := in.Mapping["barcode"]
	if !hasName && !hasCode && !hasBarcode {
		return nil, 0, core.Errf("ستون «نام کالا» را مشخص کنید.")
	}
	if in.AmountUnit != "toman" && in.AmountUnit != "rial" {
		return nil, 0, core.Errf("مشخص کنید مبلغ‌های فایل به تومان است یا ریال.")
	}
	_, stock := in.Mapping["stock"]
	if stock {
		if err := c.Need("stock.docs"); err != nil {
			return nil, 0, core.Errf("شما اجازهٔ ثبت موجودی ندارید؛ ستون «موجودی» را کنار بگذارید.")
		}
		if _, err := c.WarehouseBranch(in.WarehouseID); err != nil {
			return nil, 0, err
		}
	}
	k, err := loadKnown(c)
	if err != nil {
		return nil, 0, err
	}
	seen := map[string]*importRow{} // "c:" + code or barcode, "n:" + name → row
	for i := max(in.HeaderRow+1, 0); i < len(in.Rows); i++ {
		r := in.parse(i)
		if r == nil {
			blank++
			continue
		}
		out = append(out, r)
		if r.Status != "error" {
			in.match(r, k, seen)
		}
	}
	settle(out)
	return out, blank, nil
}

// parse turns one sheet row into values, or nil when it is empty.
func (in *importInput) parse(i int) *importRow {
	cells := in.Rows[i]
	get := func(field string) string {
		col, ok := in.Mapping[field]
		if !ok || col < 0 || col >= len(cells) {
			return ""
		}
		s := tidy(cells[col])
		if s == "-" || s == "—" || s == "ـ" || s == "ندارد" {
			return ""
		}
		return s
	}
	empty := true
	for f := range in.Mapping {
		empty = empty && get(f) == ""
	}
	if empty {
		return nil
	}
	r := &importRow{Line: i + 1, Code: asciiDigits(get("code")), Name: get("name"), Category: get("category"), Brand: get("brand"), Model: get("model"), Unit: get("unit"),
		Lot: get("lot"), description: get("description"), Levels: map[string]*int64{}, Messages: []message{}, Barcodes: []string{}}
	scale := int64(1)
	if in.AmountUnit == "toman" {
		scale = 10
	}
	number := func(field, label string, scale int64) *int64 {
		s := get(field)
		if s == "" {
			return nil
		}
		if !strings.ContainsAny(asciiDigits(s), "0123456789") { // "تماس بگیرید"
			r.warn("%s «%s» عدد نیست و خالی می‌ماند.", label, s)
			return nil
		}
		n, ok := parseNumber(s, scale)
		if !ok {
			r.fail("%s «%s» عدد نیست.", label, s)
			return nil
		}
		if n < 0 {
			r.fail("%s منفی است.", label)
			return nil
		}
		return &n
	}
	r.PurchasePrice = number("purchase_price", "قیمت خرید", scale)
	r.SalePrice = number("sale_price", "قیمت فروش", scale)
	r.Stock = number("stock", "موجودی", 1000)
	r.MinStock = number("min_stock", "حداقل موجودی", 1000)
	for f := range in.Mapping {
		if strings.HasPrefix(f, "level:") {
			if n := number(f, "قیمت", scale); n != nil {
				r.Levels[f] = n
			}
		}
	}
	for _, b := range strings.FieldsFunc(core.Norm(get("barcode")), func(x rune) bool { return strings.ContainsRune(" ,،;؛/|", x) }) {
		if !printable(b) {
			r.warn("بارکد «%s» درست نیست و ثبت نمی‌شود.", b)
		} else if b != "0" && !slices.Contains(r.Barcodes, b) {
			r.Barcodes = append(r.Barcodes, b)
		}
	}
	if s := get("expiry"); s != "" {
		if d, ok := parseDate(s); ok {
			r.Expiry = d
		} else {
			r.fail("تاریخ انقضا «%s» خوانده نشد؛ نمونهٔ درست: 1406/05/31", s)
		}
	}
	switch core.Norm(r.Name) {
	case "جمع", "جمع کل", "مجموع", "جمع صفحه":
		r.fail("سطر جمع است.")
	}
	if in.HeaderRow >= 0 && in.HeaderRow < len(in.Rows) && r.Name != "" {
		if h := in.Rows[in.HeaderRow]; in.Mapping["name"] < len(h) && tidy(h[in.Mapping["name"]]) == r.Name {
			r.fail("سطر عنوان تکراری است.")
		}
	}
	return r
}

// match decides whether the row is a new product, a known one, or another batch of an earlier row.
func (in *importInput) match(r *importRow, k *known, seen map[string]*importRow) {
	var keys []string
	code := core.Norm(r.Code)
	if code != "" {
		keys = append(keys, "c:"+code)
	}
	for _, b := range r.Barcodes {
		keys = append(keys, "c:"+b)
	}
	if r.Name != "" {
		keys = append(keys, "n:"+core.Norm(r.Name))
	}
	for _, key := range keys {
		if code != "" && key[0] == 'n' { // two products may share a name when their codes differ
			continue
		}
		if f := seen[key]; f != nil {
			r.repeat(f)
			return
		}
	}
	id := cmp.Or(k.code[code], k.barcode[code])
	for _, b := range r.Barcodes {
		n := cmp.Or(k.barcode[b], k.code[b])
		if n != 0 && id != 0 && n != id {
			r.fail("بارکد %s برای «%s» ثبت شده است.", b, core.S(k.product[n], "name"))
			return
		}
		id = max(id, n)
	}
	if same := k.name[core.Norm(r.Name)]; id == 0 && r.Name != "" && len(same) > 0 {
		switch {
		case r.Code != "":
			r.warn("کالای دیگری با همین نام و کد متفاوت ثبت شده است.")
		case len(same) > 1:
			r.fail("چند کالا با این نام ثبت شده است؛ کد کالا را هم در فایل بنویسید.")
			return
		default:
			id = same[0]
		}
	}
	if id != 0 {
		key := fmt.Sprint("i:", id)
		if f := seen[key]; f != nil {
			r.repeat(f)
			return
		}
		keys = append(keys, key)
	}
	r.productID, r.Status = id, "new"
	if p := k.product[id]; p != nil {
		in.matchExisting(r, p)
	} else {
		if r.Name == "" {
			r.fail("نام کالا خالی است.")
			return
		}
		r.addStock = r.Stock != nil && *r.Stock > 0
		if r.SalePrice == nil || *r.SalePrice == 0 {
			r.warn("قیمت فروش ندارد.")
		}
	}
	if r.SalePrice != nil && r.PurchasePrice != nil && *r.SalePrice > 0 && *r.SalePrice < *r.PurchasePrice {
		r.warn("قیمت فروش از قیمت خرید کمتر است.")
	}
	if r.addStock && (r.PurchasePrice == nil || *r.PurchasePrice == 0) && core.I(k.product[id], "purchase_price") == 0 {
		r.warn("قیمت خرید ندارد؛ ارزش موجودی آن صفر ثبت می‌شود.")
	}
	for _, key := range keys {
		seen[key] = r
	}
}

// repeat handles a row about the same product as the earlier row f.
func (r *importRow) repeat(f *importRow) {
	if r.Stock == nil || *r.Stock == 0 || !f.addStock || r.Expiry == f.Expiry && r.Lot == f.Lot {
		r.fail("تکراری است؛ همین کالا در سطر %d آمده است.", f.Line)
		return
	}
	r.Status, r.first, r.addStock = "batch", f, true
	r.warn("همان کالای سطر %d است؛ فقط موجودی آن به عنوان سری دیگر اضافه می‌شود.", f.Line)
}

func (in *importInput) matchExisting(r *importRow, p M) {
	if !in.Update {
		r.Status = "skip"
		return
	}
	r.Status, r.track = "update", core.I(p, "track_expiry") == 1
	if r.Name == "" {
		r.Name = core.S(p, "name")
	}
	if code := core.S(p, "code"); r.Code != "" && core.Norm(r.Code) != core.Norm(code) {
		r.warn("کد این کالا %s است و عوض نمی‌شود.", code)
		r.Code = code
	} else {
		r.Code = code
	}
	if r.Stock == nil || *r.Stock == 0 {
		return
	}
	switch {
	case core.I(p, "is_service") == 1:
		r.warn("خدمات است و موجودی آن ثبت نمی‌شود.")
	case core.I(p, "moved") == 1:
		r.warn("موجودی این کالا قبلاً ثبت شده است و عوض نمی‌شود؛ برای اصلاح از انبارگردانی استفاده کنید.")
	case core.I(p, "track_serial") == 1:
		r.warn("کالای سریالی است؛ موجودی آن را با شمارهٔ سریال در فرم کالا وارد کنید.")
	default:
		r.addStock = true
	}
}

// settle finishes what needs the whole file: expiry may first appear in a later row of the same product.
func settle(rows []*importRow) {
	for _, r := range rows {
		if r.Expiry != "" && (r.addStock || r.Status == "new") {
			cmp.Or(r.first, r).track = true
		}
	}
	for _, r := range rows {
		if r.addStock && r.Expiry == "" && cmp.Or(r.first, r).track {
			r.fail("تاریخ انقضا ندارد، ولی برای این کالا تاریخ انقضا ثبت می‌شود.")
		}
	}
	for _, r := range rows {
		if r.first != nil && r.first.Status == "error" {
			r.fail("سطر %d که همین کالاست مشکل دارد.", r.first.Line)
		}
	}
}

func importPreview(c *core.Ctx) (any, error) {
	var in importInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	rows, blank, err := in.plan(c)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{"blank": blank}
	for _, r := range rows {
		counts[r.Status]++
	}
	created := M{}
	for key, x := range map[string]struct {
		table string
		get   func(*importRow) string
	}{"categories": {"product_categories", func(r *importRow) string { return r.Category }}, "brands": {"brands", func(r *importRow) string { return r.Brand }}, "units": {"units", func(r *importRow) string { return r.Unit }}} {
		if created[key], err = newNames(c, x.table, rows, x.get); err != nil {
			return nil, err
		}
	}
	return M{"rows": rows, "counts": counts, "created": created}, nil
}

// newNames lists the names that the import would add to a reference table, so that a typing mistake is seen in time.
func newNames(c *core.Ctx, table string, rows []*importRow, get func(*importRow) string) ([]string, error) {
	have := map[string]bool{"": true}
	list, err := c.Tx.Rows("SELECT name FROM " + table)
	for _, r := range list {
		have[core.Norm(core.S(r, "name"))] = true
	}
	out := []string{}
	for _, r := range rows {
		if n := get(r); (r.Status == "new" || r.Status == "update") && !have[core.Norm(n)] {
			have[core.Norm(n)] = true
			out = append(out, n)
		}
	}
	return out, err
}

func importApply(c *core.Ctx) (any, error) {
	var in importInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	rows, _, err := in.plan(c)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	var stock []openInput
	for _, r := range rows {
		counts[r.Status]++
		switch r.Status {
		case "new", "update":
			if err := r.store(c); err != nil {
				if ue := (*core.UserError)(nil); errors.As(err, &ue) {
					err = core.Errf("سطر %d: %s", r.Line, ue.Msg)
				}
				return nil, err
			}
		case "batch":
			r.productID = r.first.productID
			if r.PurchasePrice == nil {
				r.PurchasePrice = r.first.PurchasePrice
			}
		default:
			continue
		}
		if !r.addStock {
			continue
		}
		cost := r.PurchasePrice
		if cost == nil {
			n, err := c.Tx.Int("SELECT purchase_price FROM products WHERE id=?", r.productID)
			if err != nil {
				return nil, err
			}
			cost = &n
		}
		stock = append(stock, openInput{WarehouseID: in.WarehouseID, Qty: *r.Stock, UnitCost: cost, Lot: r.Lot, Expiry: r.Expiry, productID: r.productID})
	}
	if counts["new"]+counts["update"] == 0 {
		return nil, core.Errf("سطری برای ثبت پیدا نشد.")
	}
	if err := openStock(c, in.OpeningDate, stock); err != nil {
		return nil, err
	}
	c.Audit("import", "product", 0, fmt.Sprintf("ورود کالا از اکسل: %d کالای جدید، %d کالای به‌روز شده، %d سطر کنار گذاشته شد", counts["new"], counts["update"], counts["error"]), nil, counts)
	return M{"counts": counts, "stock_lines": len(stock)}, nil
}

// store creates or updates the product of a row. Empty cells leave an existing value alone.
func (r *importRow) store(c *core.Ctx) error {
	p := product{Active: 1, Code: r.Code}
	var old product
	if r.productID != 0 {
		var err error
		if old, err = load(c, r.productID); err != nil {
			return err
		}
		p = old
	}
	p.Reason = "ورود از اکسل"
	p.Name, p.CategoryName, p.BrandName, p.UnitName = r.Name, r.Category, r.Brand, r.Unit
	p.Model, p.Description = cmp.Or(r.Model, p.Model), cmp.Or(r.description, p.Description)
	for _, x := range []struct {
		to   *int64
		from *int64
	}{{&p.PurchasePrice, r.PurchasePrice}, {&p.SalePrice, r.SalePrice}, {&p.MinStock, r.MinStock}} {
		if x.from != nil {
			*x.to = *x.from
		}
	}
	if r.track {
		p.TrackExpiry = 1
	}
	if r.productID == 0 {
		for _, b := range r.Barcodes {
			p.Barcodes = append(p.Barcodes, barcode{Barcode: b})
		}
		id, err := create(c, &p)
		if err != nil {
			return err
		}
		r.productID = id
	} else {
		if err := update(c, r.productID, old, &p); err != nil {
			return err
		}
		for _, b := range r.Barcodes {
			n, err := c.Tx.Int("SELECT COUNT(*) FROM product_barcodes WHERE barcode=? AND product_id=?", b, r.productID)
			if err != nil {
				return err
			}
			if n == 0 {
				if err := addBarcode(c, r.productID, b, 0); err != nil {
					return err
				}
			}
		}
		if err := reindex(c, "id=?", r.productID); err != nil {
			return err
		}
	}
	for f, n := range r.Levels {
		_, level, err := priceColumn(f)
		if err != nil {
			return err
		}
		if err := setLevelPrice(c, r.productID, level, *n, p.Reason); err != nil {
			return err
		}
	}
	return nil
}

var (
	numberWords = strings.NewReplacer("ریال", "", "تومان", "", "تومن", "", "عدد", "", "/-", "", ",", "", "،", "", "٬", "", "'", "", " ", "", "٫", ".")
	plainNumber = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)(e[+-]?\d{1,2})?$`)
)

// parseNumber reads an amount as people type it and returns it times scale, rounded.
func parseNumber(s string, scale int64) (int64, bool) {
	s = numberWords.Replace(core.Norm(s))
	if strings.Count(s, ".") > 1 { // 1.250.000
		s = strings.ReplaceAll(s, ".", "")
	}
	if !plainNumber.MatchString(s) {
		return 0, false
	}
	x, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, false
	}
	x.Mul(x, big.NewRat(scale, 1))
	if x.Cmp(big.NewRat(1e15, 1)) >= 0 || x.Cmp(big.NewRat(-1e15, 1)) <= 0 {
		return 0, false
	}
	n, err := strconv.ParseInt(x.FloatString(0), 10, 64)
	return n, err == nil
}

var dateSplit = regexp.MustCompile(`[/\-. ]+`)

// parseDate reads a Jalali or Gregorian date, a month (its last day), or Excel's day number, and returns ISO.
func parseDate(s string) (string, bool) {
	s = core.Norm(s)
	if day, _, ok := strings.Cut(s, " "); ok && strings.Contains(s, ":") { // a time follows
		s = day
	}
	s = strings.Trim(s, " /-.")
	parts := dateSplit.Split(s, -1)
	nums := make([]int, len(parts))
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return "", false
		}
		nums[i] = n
	}
	y, m, d := 0, 0, 0
	switch {
	case len(nums) == 1 && len(s) == 8:
		y, m, d = nums[0]/10000, nums[0]/100%100, nums[0]%100
	case len(nums) == 1 && nums[0] > 30000 && nums[0] < 80000: // 1982..2119
		return core.AddDays("1899-12-30", nums[0]), true
	case len(nums) == 2 && nums[0] > 1000:
		y, m = nums[0], nums[1]
	case len(nums) == 2 && nums[1] > 1000:
		y, m = nums[1], nums[0]
	case len(nums) == 3 && nums[0] > 1000:
		y, m, d = nums[0], nums[1], nums[2]
	case len(nums) == 3 && nums[2] > 1000:
		y, m, d = nums[2], nums[1], nums[0]
	}
	if m < 1 || m > 12 || d < 0 || d > 31 || len(nums) == 3 && d == 0 {
		return "", false
	}
	if y >= 1300 && y < 1500 {
		last := core.JalaliMonthDays(y, m)
		if d == 0 {
			d = last
		}
		return core.JalaliToISO(y, m, d), d <= last
	}
	if y < 1980 || y > 2120 {
		return "", false
	}
	if d == 0 {
		return core.AddDays(fmt.Sprintf("%04d-%02d-01", y+m/12, m%12+1), -1), true
	}
	iso := fmt.Sprintf("%04d-%02d-%02d", y, m, d)
	return iso, core.ValidDate(iso)
}
