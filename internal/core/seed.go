package core

import "strconv"

type acc struct {
	code, name, typ, nature, key string
}

// Standard chart: 1 digit = گروه، 2 digits = کل، 4 digits = معین.
var chart = []acc{
	{"1", "دارایی‌های جاری", "asset", "debit", ""},
	{"11", "موجودی نقد و بانک", "asset", "debit", ""},
	{"1101", "صندوق", "asset", "debit", "cash"},
	{"1102", "بانک", "asset", "debit", "bank"},
	{"12", "حساب‌ها و اسناد دریافتنی", "asset", "debit", ""},
	{"1201", "حساب‌های دریافتنی مشتریان", "asset", "debit", "ar"},
	{"1202", "اسناد دریافتنی (چک نزد صندوق)", "asset", "debit", "notes_rec"},
	{"1203", "اسناد در جریان وصول", "asset", "debit", "notes_collect"},
	{"1204", "پیش‌پرداخت به تأمین‌کنندگان", "asset", "debit", "supplier_deposit"},
	{"1205", "مالیات ارزش افزودهٔ خرید", "asset", "debit", "vat_in"},
	{"13", "موجودی کالا", "asset", "debit", ""},
	{"1301", "موجودی کالا", "asset", "debit", "inventory"},
	{"14", "حساب بین شعبه‌ها", "asset", "debit", ""},
	{"1401", "حساب بین شعبه‌ها", "asset", "debit", "inter_branch"}, // zero for the whole shop
	{"2", "دارایی‌های ثابت", "asset", "debit", ""},
	{"21", "اموال و تجهیزات", "asset", "debit", ""},
	{"2101", "اثاثه و تجهیزات", "asset", "debit", "fixed_assets"},
	{"3", "بدهی‌ها", "liability", "credit", ""},
	{"31", "حساب‌ها و اسناد پرداختنی", "liability", "credit", ""},
	{"3101", "حساب‌های پرداختنی تأمین‌کنندگان", "liability", "credit", "ap"},
	{"3102", "اسناد پرداختنی (چک)", "liability", "credit", "notes_pay"},
	{"3103", "پیش‌دریافت از مشتریان", "liability", "credit", "customer_deposit"},
	{"3104", "مالیات ارزش افزودهٔ فروش", "liability", "credit", "vat_out"},
	{"3105", "حقوق پرداختنی", "liability", "credit", "salary_payable"},
	{"4", "حقوق صاحبان سرمایه", "equity", "credit", ""},
	{"41", "سرمایه", "equity", "credit", ""},
	{"4101", "سرمایه", "equity", "credit", "capital"},
	{"4102", "برداشت مالک", "equity", "debit", "drawings"},
	{"4103", "سود و زیان انباشته", "equity", "credit", "retained"},
	{"4104", "تراز افتتاحیه", "equity", "credit", "opening"},
	{"5", "درآمدها", "revenue", "credit", ""},
	{"51", "فروش", "revenue", "credit", ""},
	{"5101", "فروش کالا و خدمات", "revenue", "credit", "sales"},
	{"5102", "برگشت از فروش", "revenue", "debit", "sales_return"},
	{"5103", "تخفیفات فروش", "revenue", "debit", "sales_discount"},
	{"5104", "درآمد حمل و خدمات جانبی فروش", "revenue", "credit", "sales_extra"},
	{"52", "سایر درآمدها", "revenue", "credit", ""},
	{"5201", "درآمد متفرقه", "revenue", "credit", "other_income"},
	{"5202", "کارمزد فروش اقساطی", "revenue", "credit", "installment_income"},
	{"5203", "جریمهٔ دیرکرد", "revenue", "credit", "late_fee_income"},
	{"5204", "اضافهٔ انبار", "revenue", "credit", "stock_over"},
	{"5205", "اضافهٔ صندوق", "revenue", "credit", "cash_over"},
	{"6", "بهای تمام‌شده", "expense", "debit", ""},
	{"61", "بهای تمام‌شدهٔ کالای فروش‌رفته", "expense", "debit", ""},
	{"6101", "بهای تمام‌شدهٔ کالای فروش‌رفته", "expense", "debit", "cogs"},
	{"6102", "تفاوت بهای موجودی", "expense", "debit", "inv_variance"},
	{"7", "هزینه‌ها", "expense", "debit", ""},
	{"71", "هزینه‌های عملیاتی", "expense", "debit", ""},
	{"7101", "هزینهٔ اجاره", "expense", "debit", "exp_rent"},
	{"7102", "هزینهٔ حقوق و دستمزد", "expense", "debit", "exp_salary"},
	{"7103", "هزینهٔ آب، برق، گاز و تلفن", "expense", "debit", "exp_utility"},
	{"7104", "هزینهٔ حمل‌ونقل", "expense", "debit", "exp_transport"},
	{"7105", "هزینهٔ تعمیرات", "expense", "debit", "exp_repair"},
	{"7106", "هزینه‌های متفرقه", "expense", "debit", "exp_misc"},
	{"7107", "کارمزد بانکی", "expense", "debit", "exp_bank_fee"},
	{"72", "ضایعات و کسری", "expense", "debit", ""},
	{"7201", "ضایعات کالا", "expense", "debit", "waste"},
	{"7202", "کسری انبار", "expense", "debit", "stock_short"},
	{"7203", "کسری صندوق", "expense", "debit", "cash_short"},
	{"7204", "مصرف داخلی کالا", "expense", "debit", "stock_issue"},
}

// releaseRepo is public and holds only TebYar.exe; the source stays in a private repository.
const releaseRepo = "chobakk/teb-yar-release"

// DefaultSettings are written once; later changes live in system_settings.
var DefaultSettings = map[string]string{
	"setup_done": "0", "shop_name": "طب یار", "shop_phone": "", "shop_address": "", "shop_economic_code": "",
	"currency": "toman", "decimals": "0", "date_format": "jalali", "tax_enabled": "0", "tax_rate": "1000",
	"costing_method":     "average", // average | fifo; locked after the first stock movement
	"sale_number_format": "{seq}", "purchase_number_format": "{seq}",
	"price_edit_below_cost": "warn",  // allow | warn | block
	"cash_negative":         "block", // block | allow (cash boxes only)
	"session_minutes":       "720", "print_paper": "a4", "print_footer": "از خرید شما سپاسگزاریم.", "print_template": "classic", "print_options": "", "logo_attachment_id": "",
	"late_fee_rate": "0", "loyalty_enabled": "0", "loyalty_rial_per_point": "1000000", "loyalty_point_value": "10000",
	"alert_check_days": "7", "alert_installment_days": "3", "alert_expiry_days": "90", "stagnant_days": "90", "require_shift": "0",
	"scan_slow": "0", "drawer_printer": "", // the receipt printer the cash drawer hangs on; empty = no drawer
	"backup_auto": "1", "backup_dir": "", "backup_dir2": "", "backup_keep": "30", "backup_last": "",
	"update_repo": releaseRepo, "update_token": "", "update_auto_check": "1",
}

// secretSettings never leave the server in API answers.
var secretSettings = map[string]bool{"update_token": true}

func seedBase(tx *Tx) error {
	for k, v := range DefaultSettings {
		if _, err := tx.Insert("system_settings", M{"key": k, "value": v}); err != nil {
			return err
		}
	}
	ids := map[string]int64{}
	for _, a := range chart {
		level := map[int]int{1: 1, 2: 2, 4: 3}[len(a.code)]
		m := M{"code": a.code, "name": a.name, "level": level, "type": a.typ, "nature": a.nature}
		if level == 2 {
			m["parent_id"] = ids[a.code[:1]]
		} else if level == 3 {
			m["parent_id"] = ids[a.code[:2]]
		}
		if a.key != "" {
			m["sys_key"] = a.key
		}
		id, err := tx.Insert("accounts", m)
		if err != nil {
			return err
		}
		ids[a.code] = id
		if a.key != "" {
			ids[a.key] = id
		}
	}
	if err := syncPermissions(tx); err != nil {
		return err
	}
	for _, r := range defaultRoles {
		rid, err := tx.Insert("roles", M{"key": r.key, "name": r.name, "is_system": 1})
		if err != nil {
			return err
		}
		list := r.perms
		if list == nil {
			list = exceptPerms()
		}
		for _, p := range list {
			if _, err := tx.Insert("role_permissions", M{"role_id": rid, "permission": p}); err != nil {
				return err
			}
		}
	}
	rows := []struct {
		table string
		m     M
	}{
		{"branches", M{"id": 1, "name": "شعبهٔ مرکزی"}},
		{"warehouses", M{"id": 1, "name": "انبار اصلی", "branch_id": 1}},
		{"cashboxes", M{"id": 1, "name": "صندوق اصلی", "branch_id": 1}},
		{"price_levels", M{"id": 1, "name": "خرده", "sort": 1}},
		{"price_levels", M{"id": 2, "name": "عمده", "sort": 2}},
		{"payment_methods", M{"key": "cash", "name": "نقدی", "fund_type": "cashbox", "sort": 1}},
		{"payment_methods", M{"key": "card", "name": "کارت‌خوان", "fund_type": "bank", "sort": 2}},
		{"payment_methods", M{"key": "transfer", "name": "انتقال بانکی", "fund_type": "bank", "sort": 3}},
		{"payment_methods", M{"key": "check", "name": "چک", "fund_type": "", "sort": 4}},
		{"customer_groups", M{"name": "عادی"}},
		{"customer_groups", M{"name": "درمانگاه و بیمارستان"}},
		{"customer_groups", M{"name": "همکار", "price_level_id": 2}},
	}
	for i, u := range []string{"عدد", "بسته", "کارتن", "جعبه", "دستگاه", "جفت", "رول", "متر"} {
		rows = append(rows, struct {
			table string
			m     M
		}{"units", M{"id": i + 1, "name": u}})
	}
	for _, e := range [][3]string{{"اجاره", "expense", "exp_rent"}, {"حقوق", "expense", "exp_salary"}, {"آب، برق، گاز و تلفن", "expense", "exp_utility"}, {"حمل‌ونقل", "expense", "exp_transport"}, {"تعمیرات", "expense", "exp_repair"}, {"متفرقه", "expense", "exp_misc"}, {"کارمزد بانکی", "expense", "exp_bank_fee"}, {"درآمد متفرقه", "income", "other_income"}} {
		rows = append(rows, struct {
			table string
			m     M
		}{"expense_categories", M{"name": e[0], "kind": e[1], "account_id": ids[e[2]]}})
	}
	for _, r := range rows {
		if _, err := tx.Insert(r.table, r.m); err != nil {
			return err
		}
	}
	return nil
}

func atoi(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }
