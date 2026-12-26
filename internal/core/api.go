package core

import (
	"bytes"
	"io"
	"net/http"
	"strings"
)

func registerBaseRoutes(a *App) {
	a.Handle("GET /api/health", "-", func(c *Ctx) (any, error) { return M{"ok": true, "app": "tebyar", "version": a.Version}, nil })
	a.Handle("GET /api/setup", "-", func(c *Ctx) (any, error) {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM users")
		return M{"needed": n == 0}, err
	})
	a.Handle("POST /api/setup", "-", func(c *Ctx) (any, error) {
		var in struct{ Shop_name, Currency, Full_name, Username, Password string }
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		if n, err := c.Tx.Int("SELECT COUNT(*) FROM users"); err != nil || n > 0 {
			return nil, Errf("راه‌اندازی اولیه قبلاً انجام شده است.")
		}
		role, err := c.Tx.Int("SELECT id FROM roles WHERE key='admin'")
		if err != nil {
			return nil, err
		}
		if in.Currency != "rial" {
			in.Currency = "toman"
		}
		if strings.TrimSpace(in.Shop_name) == "" {
			in.Shop_name = DefaultSettings["shop_name"]
		}
		id, err := c.CreateUser(in.Username, in.Full_name, in.Password, nil, []int64{role})
		if err != nil {
			return nil, err
		}
		for k, v := range map[string]string{"shop_name": strings.TrimSpace(in.Shop_name), "currency": in.Currency, "setup_done": "1"} {
			if err := c.SetSetting(k, v); err != nil {
				return nil, err
			}
		}
		c.Audit("create", "user", id, "راه‌اندازی برنامه و ثبت مدیر", nil, M{"username": in.Username, "full_name": in.Full_name})
		return c.startSession(id)
	})
	a.Handle("POST /api/login", "-", func(c *Ctx) (any, error) {
		var in struct{ Username, Password string }
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		m, fail, err := c.login(in.Username, in.Password)
		if fail != nil {
			return fail, err
		}
		return m, err
	})
	a.Handle("GET /api/me", "", func(c *Ctx) (any, error) { return c.sessionInfo() })
	a.Handle("POST /api/logout", "", func(c *Ctx) (any, error) {
		c.Audit("logout", "user", c.User.ID, "خروج از برنامه", nil, nil)
		_, err := c.Tx.Exec("DELETE FROM sessions WHERE token_hash=?", c.sessionHash)
		return nil, err
	})
	a.Handle("POST /api/me/password", "", func(c *Ctx) (any, error) {
		var in struct{ Old, New string }
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		h, err := c.Tx.Str("SELECT password_hash FROM users WHERE id=?", c.User.ID)
		if err != nil {
			return nil, err
		}
		if !CheckPassword(h, in.Old) {
			return nil, Errf("رمز فعلی درست نیست.")
		}
		return nil, c.SetPassword(c.User.ID, in.New, false)
	})
	a.Handle("GET /api/lookups/{name}", "", lookup)
	a.Handle("GET /api/pick/products", "", pickProducts)
	a.Handle("GET /api/pick/customers", "", func(c *Ctx) (any, error) { return pickParty(c, "customer") })
	a.Handle("GET /api/pick/suppliers", "", func(c *Ctx) (any, error) { return pickParty(c, "supplier") })
	a.Handle("GET /api/search", "", globalSearch)
	a.Handle("GET /api/history", "", history)
	a.Handle("POST /api/export/xlsx", "export.use", exportXLSX)
	a.Handle("POST /api/attachments", "", func(c *Ctx) (any, error) {
		owner, name := c.Q("owner_type"), c.Q("name")
		if err := c.attachmentAccess(owner, c.QInt("owner_id"), true); err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(c.R.Body, 15<<20+1))
		if err != nil || len(b) == 0 || len(b) > 15<<20 {
			return nil, Errf("حجم فایل باید بین ۱ بایت تا ۱۵ مگابایت باشد.")
		}
		mime := http.DetectContentType(b)
		if !strings.HasPrefix(mime, "image/") && mime != "application/pdf" {
			return nil, Errf("فقط تصویر یا PDF پیوست می‌شود.")
		}
		id, err := c.Tx.Insert("attachments", M{"owner_type": owner, "owner_id": c.QInt("owner_id"), "name": name, "mime": mime, "size": len(b), "data": b, "created_at": c.Stamp(), "user_id": c.UserID()})
		c.Audit("add_attachment", owner, c.QInt("owner_id"), "افزودن پیوست "+name, nil, M{"name": name, "size": len(b)})
		return M{"id": id}, err
	})
	a.Handle("GET /api/attachments", "", func(c *Ctx) (any, error) {
		if err := c.attachmentAccess(c.Q("owner_type"), c.QInt("owner_id"), false); err != nil {
			return nil, err
		}
		return c.Tx.Rows("SELECT id,name,mime,size,created_at FROM attachments WHERE owner_type=? AND owner_id=? ORDER BY id", c.Q("owner_type"), c.QInt("owner_id"))
	})
	a.Handle("GET /api/attachments/{id}", "", func(c *Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		var owner, name, mime string
		var ownerID int64
		var data []byte
		if err := c.Tx.QueryRow("SELECT owner_type,owner_id,name,mime,data FROM attachments WHERE id=?", id).Scan(&owner, &ownerID, &name, &mime, &data); err != nil {
			return nil, ErrNotFound
		}
		if err := c.attachmentAccess(owner, ownerID, false); err != nil {
			return nil, err
		}
		return c.File(name, mime, data, true)
	})
	a.Handle("DELETE /api/attachments/{id}", "", func(c *Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		r, err := c.Tx.Row("SELECT owner_type,owner_id,name,size FROM attachments WHERE id=?", id)
		if err != nil {
			return nil, err
		}
		if err := c.attachmentAccess(S(r, "owner_type"), I(r, "owner_id"), true); err != nil {
			return nil, err
		}
		c.Audit("delete_attachment", S(r, "owner_type"), I(r, "owner_id"), "حذف پیوست "+S(r, "name"), r, nil)
		_, err = c.Tx.Exec("DELETE FROM attachments WHERE id=?", id)
		return nil, err
	})
}

// attachmentPerms maps the owner of a file to the permissions needed to see and to change it.
var attachmentPerms = map[string][2]string{
	"product": {"products.view", "products.edit"}, "sale": {"sales.view", "sales.create"}, "purchase": {"purchases.view", "purchases.create"},
	"receipt": {"treasury.view", "treasury.create"}, "payment": {"treasury.view", "treasury.create"}, "check": {"checks.view", "checks.manage"},
	"expense": {"expenses.view", "expenses.edit"}, "income": {"expenses.view", "expenses.edit"}, "customer": {"customers.view", "customers.edit"},
	"supplier": {"suppliers.view", "suppliers.edit"}, "journal": {"accounting.view", "accounting.edit"}, "logo": {"", "settings.manage"},
}

// historyPerms are the documents without attachments whose changes their own users may read; the rest need audit.view.
var historyPerms = map[string]string{"party_adjustment": "parties.adjust", "sale_return": "sales.view", "purchase_return": "purchases.view", "purchase_order": "purchases.view", "fund_transfer": "treasury.view", "check_event": "checks.view"}

// inBranch tells for the documents of a branch whether document ?1 belongs to branch ?2. The other types are shared by the whole shop.
var inBranch = func() map[string]string {
	const money = "EXISTS(SELECT 1 FROM receipts d WHERE d.check_id=k.id AND d.branch_id=?2 UNION ALL SELECT 1 FROM payments d WHERE d.check_id=k.id AND d.branch_id=?2)"
	out := map[string]string{
		"check":         "SELECT 1 FROM checks k WHERE k.id=?1 AND " + money,
		"check_event":   "SELECT 1 FROM check_events e JOIN checks k ON k.id=e.check_id WHERE e.id=?1 AND " + money,
		"transfer":      "SELECT 1 FROM transfers t JOIN warehouses w ON w.id IN(t.from_warehouse_id,t.to_warehouse_id) WHERE t.id=?1 AND w.branch_id=?2",
		"shift":         "SELECT 1 FROM cash_shifts s JOIN cashboxes b ON b.id=s.cashbox_id WHERE s.id=?1 AND b.branch_id=?2",
		"fund_transfer": "SELECT 1 FROM fund_transfers t WHERE t.id=?1 AND NOT EXISTS(SELECT 1 FROM cashboxes b WHERE b.branch_id<>?2 AND (t.from_type='cashbox' AND t.from_id=b.id OR t.to_type='cashbox' AND t.to_id=b.id))",
	}
	for typ, table := range map[string]string{"sale": "sales", "sale_return": "sales_returns", "purchase": "purchases", "purchase_return": "purchase_returns", "receipt": "receipts", "payment": "payments", "expense": "expenses", "income": "incomes", "journal": "journal_entries"} {
		out[typ] = "SELECT 1 FROM " + table + " WHERE id=?1 AND branch_id=?2"
	}
	for typ, table := range map[string]string{"stock_document": "stock_documents", "stock_count": "stock_counts", "consignment": "consignments"} {
		out[typ] = "SELECT 1 FROM " + table + " d JOIN warehouses w ON w.id=d.warehouse_id WHERE d.id=?1 AND w.branch_id=?2"
	}
	return out
}()

// checkDocBranch refuses the files and the history of a document of another branch.
func (c *Ctx) checkDocBranch(typ string, id int64) error {
	q := inBranch[typ]
	if q == "" || c.User == nil || c.User.BranchID == nil {
		return nil
	}
	n, err := c.Tx.Int(q, id, *c.User.BranchID)
	if err == nil && n == 0 {
		err = c.CheckBranch(0)
	}
	return err
}

func (c *Ctx) attachmentAccess(owner string, id int64, write bool) error {
	p, ok := attachmentPerms[owner]
	if !ok {
		return Errf("نوع پیوست درست نیست.")
	}
	i := 0
	if write {
		i = 1
	}
	if owner == "purchase" { // the scanned invoice shows the purchase prices
		if err := c.Need("products.cost"); err != nil {
			return err
		}
	}
	if err := c.checkDocBranch(owner, id); err != nil || p[i] == "" {
		return err
	}
	return c.Need(p[i])
}

// SetPassword changes a password and ends the user's other sessions.
func (c *Ctx) SetPassword(userID int64, pw string, mustChange bool) error {
	if err := ValidatePassword(pw); err != nil {
		return err
	}
	h, err := HashPassword(pw)
	if err != nil {
		return err
	}
	if err := c.Tx.Update("users", userID, M{"password_hash": h, "must_change_password": mustChange, "failed_logins": 0, "locked_until": ""}); err != nil {
		return err
	}
	if _, err := c.Tx.Exec("DELETE FROM sessions WHERE user_id=? AND token_hash<>?", userID, c.sessionHash); err != nil {
		return err
	}
	c.Audit("password", "user", userID, "تغییر رمز عبور", nil, nil)
	return nil
}

var lookups = map[string]string{
	"warehouses":         "SELECT id,name,branch_id FROM warehouses WHERE active=1 {branch_id} ORDER BY id",
	"cashboxes":          "SELECT id,name,branch_id FROM cashboxes WHERE active=1 {branch_id} ORDER BY id",
	"banks":              "SELECT id,name,bank_name,account_no,has_pos FROM bank_accounts WHERE active=1 ORDER BY id",
	"units":              "SELECT id,name FROM units ORDER BY id",
	"categories":         "SELECT id,name,parent_id FROM product_categories ORDER BY name COLLATE FA",
	"brands":             "SELECT id,name FROM brands ORDER BY name COLLATE FA",
	"price_levels":       "SELECT id,name FROM price_levels ORDER BY sort,id",
	"customer_groups":    "SELECT id,name,discount_rate,price_level_id FROM customer_groups ORDER BY id",
	"users":              "SELECT id,full_name AS name,username,branch_id FROM users WHERE active=1 ORDER BY full_name COLLATE FA",
	"branches":           "SELECT id,name FROM branches WHERE active=1 {id} ORDER BY id",
	"letterheads":        "SELECT id,shop_name,phone,address,economic_code,logo_attachment_id,print_footer FROM branches WHERE 1 {id} ORDER BY id",
	"expense_categories": "SELECT id,name,kind,account_id FROM expense_categories WHERE active=1 ORDER BY id",
	"payment_methods":    "SELECT key AS id,key,name,fund_type FROM payment_methods WHERE active=1 ORDER BY sort",
	"suppliers":          "SELECT id,name,code FROM suppliers WHERE active=1 ORDER BY name COLLATE FA",
	"accounts":           "SELECT id,code,name,level,type,nature,sys_key FROM accounts WHERE active=1 ORDER BY code",
}

func lookup(c *Ctx) (any, error) {
	q, ok := lookups[c.R.PathValue("name")]
	if !ok {
		return nil, ErrNotFound
	}
	var args []any
	for _, col := range []string{"branch_id", "id"} {
		if strings.Contains(q, "{"+col+"}") {
			s, a := c.BranchSQL(col)
			q, args = strings.ReplaceAll(q, "{"+col+"}", s), a
		}
	}
	return c.Tx.Rows(q, args...)
}

// ProductsForPick returns the products matching q with everything an invoice line needs.
func (c *Ctx) ProductsForPick(q string, warehouseID, limit int64) ([]M, error) {
	const cols = `SELECT p.id,p.code,p.name,p.model,p.unit_id,u.name AS unit_name,p.sale_price,p.purchase_price,p.tax_rate,p.discount_rate,p.min_stock,p.track_serial,p.track_expiry,p.is_service,p.image_id,
		(SELECT barcode FROM product_barcodes b WHERE b.product_id=p.id LIMIT 1) AS barcode,
		(SELECT COALESCE(SUM(qty),0) FROM stock_balances s WHERE s.product_id=p.id AND (?=0 OR s.warehouse_id=?)) AS stock
		FROM products p JOIN units u ON u.id=p.unit_id WHERE p.active=1`
	n := Norm(q)
	rows := []M{}
	var err error
	if n != "" {
		rows, err = c.Tx.Rows(cols+" AND (p.id=(SELECT product_id FROM product_barcodes WHERE barcode=?) OR lower(p.code)=?) LIMIT 1", warehouseID, warehouseID, n, n)
		if len(rows) == 1 {
			rows[0]["exact"] = true
			unit, err := c.Tx.Int("SELECT unit_id FROM product_barcodes WHERE barcode=?", n)
			if err != nil {
				return nil, err
			}
			if unit != 0 {
				rows[0]["scanned_unit_id"] = unit
			}
		}
	}
	if err == nil && len(rows) == 0 {
		w, args := SearchLike("p.search", q)
		rows, err = c.Tx.Rows(cols+w+" ORDER BY p.name COLLATE FA LIMIT ?", append(append([]any{warehouseID, warehouseID}, args...), limit)...)
	}
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		units, err := c.Tx.Rows("SELECT pu.unit_id,u.name,pu.factor FROM product_units pu JOIN units u ON u.id=pu.unit_id WHERE pu.product_id=? ORDER BY pu.factor", r["id"])
		if err != nil {
			return nil, err
		}
		r["units"] = append([]M{{"unit_id": r["unit_id"], "name": r["unit_name"], "factor": 1000}}, units...)
		prices := M{}
		pr, err := c.Tx.Rows("SELECT level_id,price FROM product_prices WHERE product_id=?", r["id"])
		if err != nil {
			return nil, err
		}
		for _, x := range pr {
			prices[itoa(I(x, "level_id"))] = x["price"]
		}
		prices["1"] = r["sale_price"]
		r["prices"] = prices
		if !c.Can("products.cost") {
			delete(r, "purchase_price")
		}
	}
	return rows, nil
}

func pickProducts(c *Ctx) (any, error) {
	limit := c.QInt("limit")
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return c.ProductsForPick(c.Q("q"), c.QInt("warehouse_id"), limit)
}

func pickParty(c *Ctx, kind string) (any, error) {
	w, args := SearchLike("t.search", c.Q("q"))
	extra := ",t.credit_limit,t.discount_rate,t.price_level_id,t.is_vip,t.points,g.discount_rate AS group_discount_rate,g.price_level_id AS group_price_level_id"
	join := " LEFT JOIN customer_groups g ON g.id=t.group_id"
	if kind == "supplier" {
		extra, join = ",t.payment_days", ""
	}
	rows, err := c.Tx.Rows("SELECT t.id,t.code,t.name,t.phone"+extra+" FROM "+kind+"s t"+join+" WHERE t.active=1"+w+" ORDER BY t.name COLLATE FA LIMIT 20", args...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if !c.Can(kind + "s.view") { // the name is enough to fill in a form
			delete(r, "phone")
			continue
		}
		if r["balance"], err = c.PartyBalance(Party{kind, I(r, "id")}); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func globalSearch(c *Ctx) (any, error) {
	q := c.Q("q")
	out := []M{}
	if len([]rune(q)) < 2 {
		return out, nil
	}
	add := func(perm, typ, link, sql string, args ...any) error {
		if !c.Can(perm) {
			return nil
		}
		rows, err := c.Tx.Rows(sql+" LIMIT 5", args...)
		for _, r := range rows {
			out = append(out, M{"type": typ, "label": r["label"], "sub": r["sub"], "link": link + itoa(I(r, "id"))})
		}
		return err
	}
	w, args := SearchLike("search", q)
	n := "%" + Norm(q) + "%"
	bs, ba := c.BranchSQL("branch_id")
	checks, ca := "", []any{n, n}
	if bs != "" {
		checks, ca = " AND id IN(SELECT check_id FROM receipts WHERE 1"+bs+" UNION SELECT check_id FROM payments WHERE 1"+bs+")", append(append(ca, ba...), ba...)
	}
	for _, err := range []error{
		add("products.view", "کالا", "#/products/", "SELECT id,name AS label,code AS sub FROM products WHERE 1"+w+" ORDER BY name COLLATE FA", args...),
		add("customers.view", "مشتری", "#/customers/", "SELECT id,name AS label,phone AS sub FROM customers WHERE 1"+w+" ORDER BY name COLLATE FA", args...),
		add("suppliers.view", "تأمین‌کننده", "#/suppliers/", "SELECT id,name AS label,phone AS sub FROM suppliers WHERE 1"+w+" ORDER BY name COLLATE FA", args...),
		add("sales.view", "فاکتور فروش", "#/sales/", "SELECT id,'فاکتور '||number AS label,doc_date AS sub FROM sales WHERE number LIKE ?"+bs+" ORDER BY id DESC", append([]any{n}, ba...)...),
		add("purchases.view", "فاکتور خرید", "#/purchases/", "SELECT id,'خرید '||number AS label,doc_date AS sub FROM purchases WHERE (number LIKE ? OR supplier_invoice_no LIKE ?)"+bs+" ORDER BY id DESC", append([]any{n, n}, ba...)...),
		add("checks.view", "چک", "#/checks/", "SELECT id,'چک '||number AS label,due_date AS sub FROM checks WHERE (number LIKE ? OR sayad_id LIKE ?)"+checks+" ORDER BY id DESC", ca...),
	} {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func history(c *Ctx) (any, error) {
	t, id := c.Q("doc_type"), c.QInt("doc_id")
	perm := historyPerms[t]
	if perm == "" {
		perm = attachmentPerms[t][0]
	}
	if err := c.Need(perm, "audit.view"); err != nil {
		return nil, err
	}
	if err := c.checkDocBranch(t, id); err != nil {
		return nil, err
	}
	vs, err := c.Tx.Rows("SELECT v.version,v.snapshot,v.reason,v.created_at,COALESCE(u.full_name,'سیستم') AS username FROM document_versions v LEFT JOIN users u ON u.id=v.user_id WHERE doc_type=? AND doc_id=? ORDER BY v.id DESC", t, id)
	if err != nil {
		return nil, err
	}
	if !c.Can("products.cost") { // earlier versions hold purchase prices
		for _, v := range vs {
			v["snapshot"] = nil
		}
	}
	as, err := c.Tx.Rows("SELECT a.at,COALESCE(u.full_name,a.username) AS username,a.action,a.summary FROM audit_logs a LEFT JOIN users u ON u.id=a.user_id WHERE a.entity=? AND a.entity_id=? ORDER BY a.id DESC LIMIT 200", t, id)
	return M{"versions": vs, "audit": as}, err
}

// Bytes is a small helper for building files in memory.
func Bytes(f func(io.Writer) error) ([]byte, error) {
	var b bytes.Buffer
	err := f(&b)
	return b.Bytes(), err
}
