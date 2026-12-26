package admin

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"tebyar/internal/core"
)

func registerSettings(a *core.App) {
	const perm = "settings.manage"
	a.Handle("GET /api/settings", perm, getSettings)
	a.Handle("PUT /api/settings", perm, putSettings)
	a.Handle("GET /api/settings/number-preview", perm, numberPreview)
	a.Handle("GET /api/settings/payment-methods", perm, func(c *core.Ctx) (any, error) {
		return c.Tx.Rows("SELECT key,name,active FROM payment_methods ORDER BY sort")
	})
	a.Handle("PUT /api/settings/payment-methods/{key}", perm, setPaymentMethod)
	a.HandleRaw("GET /api/settings/printers", perm, func(*core.Ctx) (any, error) {
		if Hooks.Printers == nil {
			return []string{}, nil
		}
		names, err := Hooks.Printers()
		return append([]string{}, names...), err
	})
	a.HandleRaw("POST /api/settings/test-drawer", perm, testDrawer)
}

// rule checks one setting and returns the value to store.
type rule struct {
	title string
	check func(c *core.Ctx, v string) (string, error)
}

func text(limit int, required bool) func(*core.Ctx, string) (string, error) {
	return func(_ *core.Ctx, v string) (string, error) {
		v = strings.TrimSpace(v)
		if v == "" && required {
			return "", core.Errf("را خالی نگذارید")
		}
		if utf8.RuneCountInString(v) > limit {
			return "", core.Errf("باید حداکثر %d نویسه باشد", limit)
		}
		return v, nil
	}
}

func oneOf(values ...string) func(*core.Ctx, string) (string, error) {
	return func(_ *core.Ctx, v string) (string, error) {
		if !slices.Contains(values, v) {
			return "", core.Errf("درست انتخاب نشده است")
		}
		return v, nil
	}
}

var onOff = oneOf("0", "1")

// printOptions is a JSON object of switches read by web/print/sales.js.
func printOptions(_ *core.Ctx, v string) (string, error) {
	var on map[string]bool
	if len(v) > 1000 || v != "" && json.Unmarshal([]byte(v), &on) != nil {
		return "", core.Errf("درست انتخاب نشده است")
	}
	return v, nil
}

func between(lo, hi int64) func(*core.Ctx, string) (string, error) {
	return func(_ *core.Ctx, v string) (string, error) {
		n, err := strconv.ParseInt(core.Norm(v), 10, 64)
		if err != nil || n < lo || n > hi {
			return "", core.Errf("باید عددی از %d تا %d باشد", lo, hi)
		}
		return strconv.FormatInt(n, 10), nil
	}
}

// rules is the list of settings this page may change. Backup and update settings need backup.manage and have their own route.
var rules = map[string]rule{
	"shop_name": {"نام فروشگاه", text(100, true)}, "shop_phone": {"تلفن", text(100, false)},
	"shop_address": {"نشانی", text(300, false)}, "shop_economic_code": {"کد اقتصادی", text(50, false)},
	"logo_attachment_id": {"لوگو", checkLogo},
	"currency":           {"واحد پول", oneOf("toman", "rial")}, "decimals": {"نمایش ریال", onOff}, "date_format": {"شکل تاریخ", oneOf("jalali", "jalali_text")},
	"tax_enabled": {"مالیات", onOff}, "tax_rate": {"نرخ مالیات", rate(10000)},
	"costing_method":     {"روش قیمت‌گذاری موجودی", checkCosting},
	"sale_number_format": {"شمارهٔ فاکتور فروش", numberFormat("sale", "sales")}, "purchase_number_format": {"شمارهٔ فاکتور خرید", numberFormat("purchase", "purchases")},
	"price_edit_below_cost": {"فروش زیر قیمت خرید", oneOf("allow", "warn", "block")}, "cash_negative": {"منفی شدن صندوق", oneOf("allow", "block")},
	"require_shift": {"شیفت صندوق", onOff}, "session_minutes": {"مدت ورود", between(5, 10080)},
	"print_paper":    {"کاغذ چاپ", oneOf("a4", "a5", "thermal80", "thermal58")},
	"print_template": {"قالب فاکتور", oneOf("classic", "modern", "simple")}, "print_options": {"بخش‌های فاکتور", printOptions},
	"print_footer":  {"متن پایین فاکتور", text(500, false)},
	"late_fee_rate": {"نرخ جریمهٔ دیرکرد", rate(10000)}, "loyalty_enabled": {"باشگاه مشتریان", onOff},
	"loyalty_rial_per_point": {"خرید لازم برای هر امتیاز", between(1, 1e12)}, "loyalty_point_value": {"ارزش هر امتیاز", between(0, 1e12)},
	"alert_check_days": {"هشدار سررسید چک", between(0, 365)}, "alert_installment_days": {"هشدار سررسید قسط", between(0, 365)},
	"alert_expiry_days": {"هشدار تاریخ انقضا", between(0, 1095)}, "stagnant_days": {"کالای راکد", between(1, 3650)},
	"checklist_hidden": {"فهرست شروع کار", onOff},
	"scan_slow":        {"سرعت بارکدخوان", onOff}, "drawer_printer": {"چاپگر کشوی پول", text(200, false)},
}

// rate is between for basis points, with the limits told in percent.
func rate(hi int64) func(*core.Ctx, string) (string, error) {
	return func(c *core.Ctx, v string) (string, error) {
		s, err := between(0, hi)(c, v)
		if err != nil {
			return "", core.Errf("باید بین 0 تا %d درصد باشد", hi/100)
		}
		return s, nil
	}
}

func checkLogo(c *core.Ctx, v string) (string, error) {
	if v == "" {
		return v, nil
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM attachments WHERE id=? AND owner_type='logo' AND mime LIKE 'image/%'", v)
	if err == nil && n == 0 {
		err = core.Errf("باید یک تصویر باشد")
	}
	return v, err
}

func costingLocked(c *core.Ctx) (bool, error) {
	n, err := c.Tx.Int("SELECT EXISTS(SELECT 1 FROM stock_movements)")
	return n == 1, err
}

func checkCosting(c *core.Ctx, v string) (string, error) {
	locked, err := costingLocked(c)
	if err == nil && locked && v != c.Setting("costing_method") {
		err = core.Errf("بعد از ثبت اولین ورود یا خروج کالا عوض نمی‌شود، چون بهای همهٔ فروش‌های قبلی با روش فعلی حساب شده است")
	}
	if err != nil {
		return "", err
	}
	return oneOf("average", "fifo")(c, v)
}

var numberTokens = regexp.MustCompile(`\{(seq|seq:[1-9]|yyyy|yy|mm)\}`)

// numberFormat checks an invoice number pattern and that the number it gives next is still free.
func numberFormat(seq, table string) func(*core.Ctx, string) (string, error) {
	return func(c *core.Ctx, v string) (string, error) {
		v = strings.TrimSpace(v)
		_, err := nextNumber(c, seq, table, v)
		return v, err
	}
}

// nextNumber tells which number the pattern gives now, without using it up.
func nextNumber(c *core.Ctx, seq, table, pattern string) (string, error) {
	if strings.Count(pattern, "{seq") != 1 {
		return "", core.Errf("باید یک بار شمارندهٔ {seq} را داشته باشد")
	}
	if utf8.RuneCountInString(pattern) > 40 || strings.ContainsAny(numberTokens.ReplaceAllString(pattern, ""), "{}") {
		return "", core.Errf("درست نیست؛ فقط {seq}، {seq:5}، {yyyy}، {yy} و {mm} را به کار ببرید")
	}
	if !strings.Contains(pattern, "{yy") && strings.Contains(pattern, "{mm}") {
		return "", core.Errf("وقتی ماه دارد باید سال ({yyyy} یا {yy}) هم داشته باشد")
	}
	var number string
	undo := core.Errf("undo")
	if err := c.Try(func() (err error) {
		if number, err = c.DocNumber(seq, pattern, c.Today()); err != nil {
			return err
		}
		return undo
	}); err != undo {
		return "", err
	}
	used, err := c.Tx.Int("SELECT COUNT(*) FROM "+table+" WHERE number=?", number)
	if err == nil && used > 0 {
		err = core.Errf("شمارهٔ «%s» را می‌سازد که قبلاً استفاده شده است؛ یک حرف یا خط تیره به آن اضافه کنید", number)
	}
	return number, err
}

func numberPreview(c *core.Ctx) (any, error) {
	table := map[string]string{"sale": "sales", "purchase": "purchases"}[c.Q("doc")]
	if table == "" {
		return nil, core.ErrNotFound
	}
	n, err := nextNumber(c, c.Q("doc"), table, c.Q("pattern"))
	if ue, ok := err.(*core.UserError); ok { // while typing this is an answer, not a failure
		return core.M{"error": "الگو " + ue.Msg + "."}, nil
	}
	return core.M{"number": n}, err
}

func getSettings(c *core.Ctx) (any, error) {
	set, err := c.PublicSettings()
	if err != nil {
		return nil, err
	}
	locked, err := costingLocked(c)
	if err != nil {
		return nil, err
	}
	list, err := checklist(c)
	return core.M{"settings": set, "costing_locked": locked, "checklist": list}, err
}

// checklist lists the first steps after installation. It is empty once all are done or the user has hidden it.
func checklist(c *core.Ctx) ([]core.M, error) {
	out := []core.M{}
	if c.Setting("checklist_hidden") == "1" {
		return out, nil
	}
	r, err := c.Tx.Row(`SELECT EXISTS(SELECT 1 FROM bank_accounts WHERE active=1) AS bank,(SELECT COUNT(*)>1 FROM users WHERE active=1) AS users`)
	if err != nil {
		return nil, err
	}
	all := true
	for _, x := range []struct {
		key  string
		done bool
	}{
		{"shop", c.Setting("shop_phone") != "" && c.Setting("shop_address") != ""},
		{"logo", c.Setting("logo_attachment_id") != ""},
		{"tax", c.Setting("tax_reviewed") == "1"},
		{"bank", core.I(r, "bank") == 1},
		{"users", core.I(r, "users") == 1},
		{"backup", c.Setting("backup_dir2") != ""},
	} {
		all = all && x.done
		out = append(out, core.M{"key": x.key, "done": x.done})
	}
	if all {
		return []core.M{}, nil
	}
	return out, nil
}

func putSettings(c *core.Ctx) (any, error) {
	in := map[string]string{}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := saveSettings(c, in, rules); err != nil {
		return nil, err
	}
	if _, ok := in["tax_enabled"]; ok {
		if err := c.SetSetting("tax_reviewed", "1"); err != nil {
			return nil, err
		}
	}
	if _, ok := in["logo_attachment_id"]; ok {
		if err := dropUnusedLogos(c); err != nil {
			return nil, err
		}
	}
	return getSettings(c)
}

// dropUnusedLogos removes replaced logos: neither the shop nor a branch prints them any more.
func dropUnusedLogos(c *core.Ctx) error {
	_, err := c.Tx.Exec("DELETE FROM attachments WHERE owner_type='logo' AND id<>? AND id NOT IN(SELECT logo_attachment_id FROM branches WHERE logo_attachment_id IS NOT NULL)", c.SettingInt("logo_attachment_id"))
	return err
}

// titled makes a sentence of the refusal of a rule: «نام فروشگاه» را خالی نگذارید.
func titled(title string, err error) error {
	if ue, ok := err.(*core.UserError); ok {
		return core.Errf("«%s» %s.", title, ue.Msg)
	}
	return err
}

func saveSettings(c *core.Ctx, in map[string]string, allowed map[string]rule) error {
	before, after := core.M{}, core.M{}
	var titles []string
	keys := make([]string, 0, len(in))
	for k := range in {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		r, ok := allowed[k]
		if !ok {
			return core.Errf("تنظیم «%s» از این بخش تغییر نمی‌کند.", k)
		}
		v, err := r.check(c, in[k])
		if err != nil {
			return titled(r.title, err)
		}
		old := c.Setting(k)
		if old == v {
			continue
		}
		if err := c.SetSetting(k, v); err != nil {
			return err
		}
		titles = append(titles, r.title)
		if k == "update_token" { // a secret does not belong in the audit trail
			old, v = "", "***"
		}
		before[k], after[k] = old, v
	}
	if len(titles) > 0 {
		c.Audit("settings", "settings", 0, "تغییر تنظیمات: "+strings.Join(titles, "، "), before, after)
	}
	return nil
}

func setPaymentMethod(c *core.Ctx) (any, error) {
	var in struct{ Active bool }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	key := c.R.PathValue("key")
	m, err := c.Tx.Row("SELECT rowid AS id,name,active FROM payment_methods WHERE key=?", key)
	if err != nil {
		return nil, err
	}
	if _, err := c.Tx.Exec("UPDATE payment_methods SET active=? WHERE key=?", in.Active, key); err != nil {
		return nil, err
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM payment_methods WHERE active=1"); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, core.Errf("دست‌کم یک روش پرداخت باید روشن بماند.")
	}
	if on := core.I(m, "active") == 1; on != in.Active {
		c.Audit("settings", "payment_method", core.I(m, "id"), map[bool]string{true: "روشن کردن", false: "خاموش کردن"}[in.Active]+" روش پرداخت "+core.S(m, "name"), core.M{"active": m["active"]}, core.M{"active": in.Active})
	}
	return nil, nil
}

func testDrawer(c *core.Ctx) (any, error) {
	var in struct {
		Printer string `json:"printer"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if c.App.OpenDrawer == nil {
		return nil, core.Errf("کشوی پول فقط در ویندوز باز می‌شود.")
	}
	if err := c.App.OpenDrawer(in.Printer); err != nil {
		return nil, core.Errf("%s.", err)
	}
	return nil, nil
}
