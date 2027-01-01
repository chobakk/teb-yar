package reports

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"tebyar/internal/core"
)

const (
	refreshEvery = 3 * time.Minute
	backupDays   = 7
	manyAlerts   = 8 // more than this of one kind become a single line
)

// alert is one thing to tell about. ref is stable: the same matter never appears twice and stays dismissed.
type alert struct {
	ref, title, body, link string
	branch                 int64 // 0 = concerns every branch
	amount                 int64
}

type alertKind struct {
	kind, perm   string
	many         string // label when there are several
	tone         string
	report, page string // where the whole list is: in the report centre, or for users without it
	find         func(scope) ([]alert, error)
}

var alertKinds []alertKind

func init() {
	alertKinds = []alertKind{
		{"month", profitPerm, "گزارش پایان ماه", "info", "#/month-report", "#/month-report", monthAlerts},
		{"check_overdue", "checks.view", "چک سررسیدگذشته", "bad", "#/reports/checks", "#/checks", checkAlerts(true)},
		{"check_due", "checks.view", "چک نزدیک به سررسید", "warn", "#/reports/checks", "#/checks", checkAlerts(false)},
		{"installment_overdue", "installments.view", "قسط عقب‌افتاده", "bad", "#/reports/installments?installment_status=overdue", "#/installments", installmentAlerts(true)},
		{"installment_due", "installments.view", "قسط نزدیک به سررسید", "warn", "#/reports/installments?installment_status=open", "#/installments", installmentAlerts(false)},
		{"supplier_due", "suppliers.view", "فاکتور خرید با سررسید پرداخت", "warn", "#/reports/creditors?party_type=supplier", "#/purchases", supplierAlerts},
		{"out_of_stock", "stock.view", "کالای تمام‌شده", "bad", "#/reports/low-stock", "#/stock", stockAlerts(true)},
		{"low_stock", "stock.view", "کالای رو به اتمام", "warn", "#/reports/low-stock", "#/stock", stockAlerts(false)},
		{"expired", "stock.view", "کالای منقضی‌شده", "bad", "#/reports/expiring", "#/stock", expiryAlerts(true)},
		{"expiring", "stock.view", "کالای نزدیک به انقضا", "warn", "#/reports/expiring", "#/stock", expiryAlerts(false)},
		{"backup", "backup.manage", "پشتیبان‌گیری", "bad", "#/backup", "#/backup", backupAlerts},
		{"update", "backup.manage", "نسخهٔ جدید", "info", "#/backup?tab=update", "#/backup?tab=update", updateAlerts},
	}
}

func moneyText(c *core.Ctx, rial int64) string {
	unit := " ریال"
	if c.Setting("currency") != "rial" {
		rial, unit = core.MulDiv(rial, 1, 10), " تومان"
	}
	digits := fmt.Sprint(rial)
	var b strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 && digits[i-1] != '-' {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	return b.String() + unit
}

func monthKey(ym yearMonth) string { return fmt.Sprintf("month:%04d-%02d", ym.Year, ym.Month) }

func monthAlerts(s scope) ([]alert, error) {
	y, m, _ := core.Jalali(s.Today())
	last := newYearMonth(y, m).previous()
	if has, err := hasMonth(s.Ctx, last); err != nil || !has {
		return nil, err
	}
	return []alert{{ref: monthKey(last), title: "گزارش " + last.Label + " آماده است", body: "ببینید این ماه چقدر فروختید، چقدر هزینه شد و چقدر سود کردید.", link: fmt.Sprintf("#/month-report?year=%d&month=%d", last.Year, last.Month)}}, nil
}

func checkAlerts(overdue bool) func(scope) ([]alert, error) {
	return func(s scope) ([]alert, error) {
		q, args := s.checksSQL()
		q += " AND (k.direction='in' AND k.status IN('open','deposited') OR k.direction='out' AND k.status='open')"
		key, title := "check_overdue", "سررسید چک گذشته است"
		if overdue {
			q, args = q+" AND k.due_date<?", append(args, s.Today())
		} else {
			key, title = "check_due", "سررسید چک نزدیک است"
			q, args = q+" AND k.due_date BETWEEN ? AND ?", append(args, s.Today(), core.AddDays(s.Today(), int(s.SettingInt("alert_check_days"))))
		}
		rows, err := s.Tx.Rows(strings.Replace(q, "SELECT k.*", "SELECT COALESCE((SELECT branch_id FROM receipts d WHERE d.check_id=k.id),(SELECT branch_id FROM payments d WHERE d.check_id=k.id),0) AS branch_id,k.*", 1)+" ORDER BY k.due_date,k.id", args...)
		var out []alert
		for _, r := range rows {
			kind := "دریافتی از "
			if core.S(r, "direction") == "out" {
				kind = "پرداختی به "
			}
			who := core.S(r, "party")
			if who == "" {
				who = "طرف نامشخص"
			}
			out = append(out, alert{fmt.Sprintf("%s:%d", key, core.I(r, "id")), title, fmt.Sprintf("چک %s %s%s، %s، سررسید %s", core.S(r, "number"), kind, who, moneyText(s.Ctx, core.I(r, "amount")), core.JalaliText(core.S(r, "due_date"))), core.S(r, "link"), core.I(r, "branch_id"), core.I(r, "amount")})
		}
		return out, err
	}
}

func installmentAlerts(overdue bool) func(scope) ([]alert, error) {
	return func(s scope) ([]alert, error) {
		q, args := s.installmentsSQL()
		q += " AND n.amount+n.late_fee-n.paid-n.late_fee_paid>0"
		key, title := "installment_overdue", "قسط عقب افتاده است"
		if overdue {
			q, args = q+" AND n.due_date<?", append(args, s.Today())
		} else {
			key, title = "installment_due", "سررسید قسط نزدیک است"
			q, args = q+" AND n.due_date BETWEEN ? AND ?", append(args, s.Today(), core.AddDays(s.Today(), int(s.SettingInt("alert_installment_days"))))
		}
		rows, err := s.Tx.Rows(q+" ORDER BY n.due_date,n.id", args...)
		var out []alert
		for _, r := range rows {
			out = append(out, alert{fmt.Sprintf("%s:%d", key, core.I(r, "id")), title, fmt.Sprintf("قسط %d %s، مانده %s، سررسید %s", core.I(r, "seq"), core.S(r, "customer"), moneyText(s.Ctx, core.I(r, "remaining")), core.JalaliText(core.S(r, "due_date"))), core.S(r, "link"), core.I(r, "branch_id"), core.I(r, "remaining")})
		}
		return out, err
	}
}

func supplierAlerts(s scope) ([]alert, error) {
	w, args := s.branchSQL("p.branch_id")
	rows, err := s.Tx.Rows("SELECT p.id,p.number,p.due_date,p.branch_id,b.remaining,k.name FROM purchases p JOIN v_purchase_balance b ON b.purchase_id=p.id JOIN suppliers k ON k.id=p.supplier_id WHERE p.status='posted' AND p.due_date<>'' AND p.due_date<=? AND b.remaining>0"+w+" ORDER BY p.due_date,p.id",
		append([]any{core.AddDays(s.Today(), int(s.SettingInt("alert_check_days")))}, args...)...)
	var out []alert
	for _, r := range rows {
		title := "سررسید پرداخت به تأمین‌کننده نزدیک است"
		ref := "supplier_due:%d"
		if core.S(r, "due_date") < s.Today() {
			title, ref = "سررسید پرداخت به تأمین‌کننده گذشته است", "supplier_overdue:%d"
		}
		out = append(out, alert{fmt.Sprintf(ref, core.I(r, "id")), title, fmt.Sprintf("خرید %s از %s، مانده %s، سررسید %s", core.S(r, "number"), core.S(r, "name"), moneyText(s.Ctx, core.I(r, "remaining")), core.JalaliText(core.S(r, "due_date"))), fmt.Sprintf("#/purchases/%d", core.I(r, "id")), core.I(r, "branch_id"), core.I(r, "remaining")})
	}
	return out, err
}

func stockAlerts(empty bool) func(scope) ([]alert, error) {
	return func(s scope) ([]alert, error) {
		rows, err := s.lowStock()
		var out []alert
		for _, r := range rows {
			stock := core.I(r, "stock")
			if (stock <= 0) != empty {
				continue
			}
			key, title, body := "low_stock", "کالا رو به اتمام است", fmt.Sprintf("«%s»: %s مانده، حداقل %s", core.S(r, "name"), core.QtyText(stock), core.QtyText(core.I(r, "min_stock")))
			if empty {
				key, title, body = "out_of_stock", "کالا تمام شده است", "«"+core.S(r, "name")+"» دیگر موجود نیست."
			}
			out = append(out, alert{ref: fmt.Sprintf("%s:%d", key, core.I(r, "id")), title: title, body: body, link: core.S(r, "link")})
		}
		return out, err
	}
}

func expiryAlerts(expired bool) func(scope) ([]alert, error) {
	return func(s scope) ([]alert, error) {
		rows, err := s.expiring()
		var out []alert
		for _, r := range rows {
			day := core.S(r, "expiry_date")
			if (day < s.Today()) != expired {
				continue
			}
			key, title := "expiring", "تاریخ انقضای کالا نزدیک است"
			if expired {
				key, title = "expired", "کالا منقضی شده است"
			}
			out = append(out, alert{fmt.Sprintf("%s:%d:%s:%s:%d", key, core.I(r, "id"), core.S(r, "lot_no"), day, core.I(r, "warehouse_id")), title,
				fmt.Sprintf("«%s»، %s عدد در %s، انقضا %s", core.S(r, "name"), core.QtyText(core.I(r, "stock")), core.S(r, "warehouse"), core.JalaliText(day)), core.S(r, "link"), core.I(r, "branch_id"), 0})
		}
		return out, err
	}
}

func backupAlerts(s scope) ([]alert, error) {
	last, err := s.Tx.Str("SELECT MAX(at) FROM backup_log WHERE ok=1 AND kind<>'restore'")
	if err != nil {
		return nil, err
	}
	since := last
	if since == "" { // a new shop gets a week before the first warning
		if since, err = s.Tx.Str("SELECT MIN(created_at) FROM users"); err != nil {
			return nil, err
		}
	}
	if since == "" || since[:10] >= core.AddDays(s.Today(), -backupDays) {
		return nil, nil
	}
	body := "هنوز هیچ پشتیبانی گرفته نشده است. همین حالا یک نسخه روی فلش یا هارد دیگر بگیرید."
	if last != "" {
		body = "آخرین پشتیبان: " + core.JalaliText(last[:10]) + ". همین حالا یک نسخهٔ جدید بگیرید."
	}
	// one reminder a week: dismissing it is not a reason to stay silent for ever
	return []alert{{ref: "backup:" + spanOf(s.Today(), "week").from, title: "از پشتیبان‌گیری بیش از یک هفته گذشته است", body: body, link: "#/backup"}}, nil
}

func updateAlerts(s scope) ([]alert, error) {
	v := s.Setting("update_available")
	if v == "" || v == s.App.Version { // the program file may have been replaced by hand
		return nil, nil
	}
	return []alert{{ref: "update:" + v, title: "نسخهٔ جدید برنامه منتشر شده است", body: "برنامه نسخهٔ " + v + " را خودش دریافت می‌کند و دفعهٔ بعد که باز شود نصب می‌کند.", link: "#/backup?tab=update"}}, nil
}

// refresh brings the notifications table in line with the present state. A matter that is settled disappears,
// so it is reported again if it comes back; a dismissed one stays dismissed while it lasts.
func refresh(c *core.Ctx) error {
	s := scope{Ctx: c, from: c.Today(), to: c.Today()}
	keep := map[string]bool{}
	for _, k := range alertKinds {
		list, err := k.find(s)
		if err != nil {
			return err
		}
		for _, a := range group(s, k, list) {
			ref := fmt.Sprintf("b%d:%s", a.branch, a.ref)
			if k.kind == "month" {
				ref = a.ref // also looked up by the dashboard
			}
			keep[ref] = true
			if _, err := c.Tx.Exec("INSERT INTO notifications(kind,ref_key,title,body,link,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(ref_key) DO UPDATE SET title=excluded.title,body=excluded.body,link=excluded.link", k.kind, ref, a.title, a.body, a.link, c.Stamp()); err != nil {
				return err
			}
		}
	}
	old, err := c.Tx.Rows("SELECT id,ref_key FROM notifications")
	if err != nil {
		return err
	}
	for _, r := range old {
		if !keep[core.S(r, "ref_key")] {
			if _, err := c.Tx.Exec("DELETE FROM notifications WHERE id=?", r["id"]); err != nil {
				return err
			}
		}
	}
	return nil
}

// group turns a long list of one kind into one line per branch, repeated weekly.
func group(s scope, k alertKind, list []alert) []alert {
	per := map[int64][]alert{}
	var branches []int64
	for _, a := range list {
		if per[a.branch] == nil {
			branches = append(branches, a.branch)
		}
		per[a.branch] = append(per[a.branch], a)
	}
	var out []alert
	for _, b := range branches {
		l := per[b]
		if len(l) <= manyAlerts {
			out = append(out, l...)
			continue
		}
		out = append(out, alert{ref: k.kind + ":many:" + spanOf(s.Today(), "week").from, title: fmt.Sprintf("%d %s", len(l), k.many), body: "برای دیدن فهرست کامل اینجا بزنید.", link: k.report, branch: b})
	}
	return out
}

// visible limits notifications to the user's permissions and branch.
func visible(c *core.Ctx) (string, []any) {
	var kinds []any
	for _, k := range alertKinds {
		if c.Can(k.perm) {
			kinds = append(kinds, k.kind)
		}
	}
	w, args := " AND kind IN("+marks(len(kinds))+")", kinds
	if c.User != nil && c.User.BranchID != nil {
		w += " AND (kind='month' OR ref_key LIKE 'b0:%' OR ref_key LIKE ?)"
		args = append(args, fmt.Sprintf("b%d:%%", *c.User.BranchID))
	}
	return w, args
}

func registerNotifications(a *core.App) {
	var mu sync.Mutex
	var last time.Time
	// Reading refreshes the table first, which a GET inside the usual transaction could not keep.
	a.HandleRaw("GET /api/notifications", "", func(c *core.Ctx) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		if now := a.Now(); now.Sub(last) >= refreshEvery || now.Before(last) {
			if err := a.Do(0, refresh); err != nil {
				return nil, err
			}
			last = now
		}
		var rows []core.M
		err := a.Do(c.User.ID, func(d *core.Ctx) (err error) {
			w, args := visible(d)
			rows, err = d.Tx.Rows("SELECT id,kind,title,body,link,created_at FROM notifications WHERE dismissed_at=''"+w+" ORDER BY created_at DESC,id", args...)
			return
		})
		return rows, err
	})
	a.Handle("POST /api/notifications/{id}/dismiss", "", func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		w, args := visible(c)
		r, err := c.Tx.Exec("UPDATE notifications SET dismissed_at=? WHERE id=?"+w, append([]any{c.Stamp(), id}, args...)...)
		if err != nil {
			return nil, err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			return nil, core.ErrNotFound
		}
		return nil, nil
	})
}
