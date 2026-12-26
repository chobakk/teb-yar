package core

type perm struct{ key, title, section string }

// Permissions is the full catalogue. New keys are added to the database at start-up and given to the admin role.
var Permissions = []perm{
	{"dashboard.view", "دیدن داشبورد", "داشبورد"},
	{"sales.view", "دیدن فاکتورهای فروش", "فروش"},
	{"sales.create", "ثبت فروش", "فروش"},
	{"sales.edit", "ویرایش فاکتور فروش", "فروش"},
	{"sales.void", "ابطال فاکتور فروش", "فروش"},
	{"sales.return", "مرجوعی فروش", "فروش"},
	{"sales.discount", "دادن تخفیف", "فروش"},
	{"sales.price", "تغییر قیمت در فاکتور", "فروش"},
	{"sales.credit", "فروش نسیه و قسطی", "فروش"},
	{"installments.view", "دیدن و وصول اقساط", "فروش"},
	{"shifts.use", "باز و بسته کردن شیفت صندوق", "فروش"},
	{"shifts.manage", "دیدن شیفت همهٔ کاربران", "فروش"},
	{"purchases.view", "دیدن خریدها و سفارش‌ها", "خرید"},
	{"purchases.create", "ثبت خرید و سفارش", "خرید"},
	{"purchases.edit", "ویرایش خرید", "خرید"},
	{"purchases.void", "ابطال خرید", "خرید"},
	{"purchases.return", "برگشت از خرید", "خرید"},
	{"products.view", "دیدن کالاها", "کالا و انبار"},
	{"products.edit", "ثبت و ویرایش کالا", "کالا و انبار"},
	{"products.delete", "حذف کالا", "کالا و انبار"},
	{"products.cost", "دیدن قیمت خرید و بهای تمام‌شده", "کالا و انبار"},
	{"stock.view", "دیدن موجودی و گردش", "کالا و انبار"},
	{"stock.docs", "ورود، خروج، انتقال و ضایعات", "کالا و انبار"},
	{"stock.count", "انبارگردانی", "کالا و انبار"},
	{"customers.view", "دیدن مشتریان", "اشخاص"},
	{"customers.edit", "ثبت و ویرایش مشتری", "اشخاص"},
	{"suppliers.view", "دیدن تأمین‌کنندگان", "اشخاص"},
	{"suppliers.edit", "ثبت و ویرایش تأمین‌کننده", "اشخاص"},
	{"parties.adjust", "ثبت بدهکار/بستانکار و مانده اول", "اشخاص"},
	{"treasury.view", "دیدن دریافت، پرداخت و موجودی صندوق", "دریافت و پرداخت"},
	{"treasury.create", "ثبت دریافت و پرداخت", "دریافت و پرداخت"},
	{"treasury.edit", "ویرایش و ابطال دریافت و پرداخت", "دریافت و پرداخت"},
	{"treasury.funds", "تعریف صندوق و حساب بانکی", "دریافت و پرداخت"},
	{"checks.view", "دیدن چک‌ها", "دریافت و پرداخت"},
	{"checks.manage", "ثبت و تغییر وضعیت چک", "دریافت و پرداخت"},
	{"expenses.view", "دیدن هزینه و درآمد", "دریافت و پرداخت"},
	{"expenses.edit", "ثبت و ویرایش هزینه و درآمد", "دریافت و پرداخت"},
	{"accounting.view", "دیدن اسناد و دفاتر", "حسابداری"},
	{"accounting.edit", "ثبت سند دستی و کدینگ", "حسابداری"},
	{"accounting.reports", "دیدن صورت‌های مالی", "حسابداری"},
	{"accounting.close", "بستن و باز کردن دورهٔ مالی", "حسابداری"},
	{"reports.view", "دیدن گزارش‌ها", "گزارش‌ها"},
	{"reports.profit", "دیدن سود و گزارش پایان ماه", "گزارش‌ها"},
	{"export.use", "خروجی Excel و CSV", "گزارش‌ها"},
	{"users.manage", "مدیریت کاربران و نقش‌ها", "مدیریت"},
	{"settings.manage", "تنظیمات برنامه", "مدیریت"},
	{"branches.manage", "تعریف شعبه و انبار", "مدیریت"},
	{"backup.manage", "پشتیبان‌گیری، بازیابی و به‌روزرسانی", "مدیریت"},
	{"audit.view", "دیدن تاریخچهٔ فعالیت‌ها", "مدیریت"},
}

var defaultRoles = []struct {
	key, name string
	perms     []string // nil = everything
}{
	{"admin", "مدیر سیستم", nil},
	{"manager", "مدیر فروشگاه", exceptPerms("users.manage", "backup.manage", "accounting.close")},
	{"accountant", "حسابدار", []string{"dashboard.view", "sales.view", "purchases.view", "purchases.create", "purchases.edit", "products.view", "products.cost", "stock.view", "customers.view", "customers.edit", "suppliers.view", "suppliers.edit", "parties.adjust", "installments.view", "treasury.view", "treasury.create", "treasury.edit", "treasury.funds", "checks.view", "checks.manage", "expenses.view", "expenses.edit", "accounting.view", "accounting.edit", "accounting.reports", "accounting.close", "reports.view", "reports.profit", "export.use"}},
	{"seller", "فروشنده", []string{"sales.view", "sales.create", "sales.discount", "products.view", "stock.view", "customers.view", "customers.edit", "shifts.use"}},
	{"storekeeper", "انباردار", []string{"products.view", "products.edit", "stock.view", "stock.docs", "stock.count", "purchases.view"}},
	{"cashier", "صندوقدار", []string{"sales.view", "sales.create", "sales.return", "sales.credit", "products.view", "stock.view", "customers.view", "customers.edit", "installments.view", "shifts.use", "treasury.view", "treasury.create", "checks.view"}},
}

func exceptPerms(skip ...string) []string {
	var out []string
next:
	for _, p := range Permissions {
		for _, s := range skip {
			if p.key == s {
				continue next
			}
		}
		out = append(out, p.key)
	}
	return out
}

func syncPermissions(tx *Tx) error {
	for i, p := range Permissions {
		if _, err := tx.Exec("INSERT INTO permissions(key,title,section,sort) VALUES(?,?,?,?) ON CONFLICT(key) DO UPDATE SET title=excluded.title, section=excluded.section, sort=excluded.sort", p.key, p.title, p.section, i); err != nil {
			return err
		}
	}
	_, err := tx.Exec("INSERT OR IGNORE INTO role_permissions(role_id,permission) SELECT r.id,p.key FROM roles r, permissions p WHERE r.key='admin'")
	return err
}
