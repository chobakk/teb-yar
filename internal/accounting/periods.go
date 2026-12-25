package accounting

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

func listPeriods(c *core.Ctx) (any, error) {
	rows, err := c.Tx.Rows(`SELECT p.*,COALESCE(u.full_name,'') AS closed_by_name,COUNT(e.id) AS entries,COALESCE(MAX(e.entry_date),'') AS last_entry,
		EXISTS(SELECT 1 FROM journal_entries o WHERE o.source_type='` + srcOpening + `' AND o.source_id=p.id AND o.reversed_by IS NULL AND ` + notMirror + `) AS has_opening
		FROM fiscal_periods p LEFT JOIN users u ON u.id=p.closed_by LEFT JOIN journal_entries e ON e.fiscal_period_id=p.id GROUP BY p.id ORDER BY p.start_date`)
	if err != nil {
		return nil, err
	}
	warnings := []string{}
	for i, r := range rows {
		if i > 0 {
			if free := core.AddDays(core.S(rows[i-1], "end_date"), 1); free < core.S(r, "start_date") {
				warnings = append(warnings, fmt.Sprintf("بین «%s» و «%s» از %s تا %s هیچ دورهٔ مالی نیست.", core.S(rows[i-1], "name"), core.S(r, "name"), core.JalaliText(free), core.JalaliText(core.AddDays(core.S(r, "start_date"), -1))))
			}
		}
		if c.Can("accounting.reports") {
			branch, err := branchOf(c)
			if err != nil {
				return nil, err
			}
			pl, err := ProfitLoss(c, core.S(r, "start_date"), core.S(r, "end_date"), branch)
			if err != nil {
				return nil, err
			}
			r["net_profit"] = pl.NetProfit
		}
	}
	return core.M{"rows": rows, "warnings": warnings}, nil
}

// notMirror skips the entries that undo a closing entry (see mirror); o is the alias of journal_entries.
const notMirror = "NOT EXISTS(SELECT 1 FROM journal_entries m WHERE m.reversed_by=o.id)"

func wholeShop(c *core.Ctx) error {
	if c.User != nil && c.User.BranchID != nil {
		return core.Errf("دورهٔ مالی برای همهٔ شعبه‌هاست و کاربر یک شعبه آن را تغییر نمی‌دهد.")
	}
	return nil
}

func savePeriod(c *core.Ctx) (any, error) {
	if err := wholeShop(c); err != nil {
		return nil, err
	}
	var id int64
	old := core.M{}
	if c.R.Method == "PUT" {
		var err error
		if old, id, err = period(c); err != nil {
			return nil, err
		}
	}
	in := struct {
		Name  string `json:"name"`
		Start string `json:"start_date"`
		End   string `json:"end_date"`
	}{core.S(old, "name"), core.S(old, "start_date"), core.S(old, "end_date")}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Name = strings.TrimSpace(in.Name); in.Name == "" {
		return nil, core.Errf("نام دوره را بنویسید.")
	}
	if !core.ValidDate(in.Start) || !core.ValidDate(in.End) || in.Start > in.End {
		return nil, core.Errf("تاریخ شروع و پایان دوره درست نیست.")
	}
	m := core.M{"name": in.Name, "start_date": in.Start, "end_date": in.End}
	if id != 0 && (in.Start != old["start_date"] || in.End != old["end_date"]) {
		if err := unusedPeriod(c, id, old); err != nil {
			return nil, err
		}
	}
	other, err := c.Tx.Str("SELECT name FROM fiscal_periods WHERE id<>? AND start_date<=? AND end_date>=?", id, in.End, in.Start)
	if err != nil {
		return nil, err
	}
	if other != "" {
		return nil, core.Errf("این تاریخ‌ها با دورهٔ «%s» هم‌پوشانی دارد. تاریخ دیگری انتخاب کنید.", other)
	}
	later, err := c.Tx.Int("SELECT COUNT(*) FROM fiscal_periods WHERE id<>? AND status='closed' AND end_date>=?", id, in.End)
	if err != nil {
		return nil, err
	}
	if later > 0 && (id == 0 || in.Start != old["start_date"] || in.End != old["end_date"]) {
		return nil, core.Errf("پیش از یک دورهٔ بسته نمی‌توان دورهٔ تازه‌ای ساخت.")
	}
	if id == 0 {
		if id, err = c.Tx.Insert("fiscal_periods", m); err != nil {
			return nil, err
		}
		c.Audit("create", "period", id, "ساخت دورهٔ "+in.Name, nil, m)
		return core.M{"id": id}, nil
	}
	c.Audit("edit", "period", id, "ویرایش دورهٔ "+in.Name, old, m)
	return core.M{"id": id}, c.Tx.Update("fiscal_periods", id, m)
}

func period(c *core.Ctx) (core.M, int64, error) {
	id, err := c.ID()
	if err != nil {
		return nil, 0, err
	}
	p, err := c.Tx.Row("SELECT * FROM fiscal_periods WHERE id=?", id)
	return p, id, err
}

func unusedPeriod(c *core.Ctx, id int64, p core.M) error {
	n, err := c.Tx.Int("SELECT COUNT(*) FROM journal_entries WHERE fiscal_period_id=?", id)
	if err == nil && (n > 0 || core.S(p, "status") != "open") {
		err = core.Errf("در دورهٔ «%s» سند ثبت شده است؛ تاریخ آن تغییر نمی‌کند و حذف نمی‌شود.", core.S(p, "name"))
	}
	return err
}

func deletePeriod(c *core.Ctx) (any, error) {
	if err := wholeShop(c); err != nil {
		return nil, err
	}
	p, id, err := period(c)
	if err != nil {
		return nil, err
	}
	if err := unusedPeriod(c, id, p); err != nil {
		return nil, err
	}
	c.Audit("delete", "period", id, "حذف دورهٔ "+core.S(p, "name"), p, nil)
	_, err = c.Tx.Exec("DELETE FROM fiscal_periods WHERE id=?", id)
	return nil, err
}

type check struct {
	Title string `json:"title"`
	State string `json:"state"` // ok, warn (may be accepted), bad (blocks closing)
	Text  string `json:"text"`
	Link  string `json:"link"`
}

func closingChecks(c *core.Ctx, p core.M) ([]check, error) {
	end := core.S(p, "end_date")
	var out []check
	add := func(title string, bad bool, state, text, link string) {
		k := check{Title: title, State: "ok"}
		if bad {
			k.State, k.Text, k.Link = state, text, link
		}
		out = append(out, k)
	}
	add("پایان دوره گذشته است", c.Today() <= end, "bad", "دوره فقط بعد از "+core.JalaliText(end)+" بسته می‌شود.", "")
	earlier, err := c.Tx.Str("SELECT p.name FROM fiscal_periods p WHERE p.status='open' AND p.end_date<? AND EXISTS(SELECT 1 FROM journal_entries WHERE fiscal_period_id=p.id) ORDER BY p.start_date LIMIT 1", core.S(p, "start_date"))
	if err != nil {
		return nil, err
	}
	add("دوره‌های قبلی بسته شده‌اند", earlier != "", "bad", "اول دورهٔ «"+earlier+"» را ببندید.", "")
	books := c.CheckBooks()
	if books != nil {
		add("دفترها با موجودی انبار، صندوق و چک‌ها می‌خواند", true, "bad", books.Error(), "")
	} else {
		add("دفترها با موجودی انبار، صندوق و چک‌ها می‌خواند", false, "", "", "")
	}
	for _, k := range []struct{ title, table, status, text, link string }{
		{"فاکتور فروش پیش‌نویس نمانده است", "sales", "draft", "%d فاکتور فروش هنوز پیش‌نویس است و بعد از بستن، با این تاریخ ثبت نمی‌شود.", "#/sales"},
		{"فاکتور خرید پیش‌نویس نمانده است", "purchases", "draft", "%d فاکتور خرید هنوز پیش‌نویس است و بعد از بستن، با این تاریخ ثبت نمی‌شود.", "#/purchases"},
		{"انبارگردانی نیمه‌کاره نمانده است", "stock_counts", "open", "%d انبارگردانی هنوز ثبت نهایی نشده است.", "#/stock-count"},
	} {
		n, err := c.Tx.Int("SELECT COUNT(*) FROM "+k.table+" WHERE status=? AND doc_date<=?", k.status, end)
		if err != nil {
			return nil, err
		}
		add(k.title, n > 0, "warn", fmt.Sprintf(k.text, n), k.link)
	}
	return out, nil
}

// periodChecks shows what closing would do before the user agrees.
func periodChecks(c *core.Ctx) (any, error) {
	p, _, err := period(c)
	if err != nil {
		return nil, err
	}
	list, err := closingChecks(c, p)
	if err != nil {
		return nil, err
	}
	drawings, err := c.AccountBalance("drawings", core.S(p, "end_date"))
	if err != nil {
		return nil, err
	}
	pl, err := ProfitLoss(c, core.S(p, "start_date"), core.S(p, "end_date"), 0)
	return core.M{"checks": list, "net_profit": pl.NetProfit, "drawings": drawings}, err
}

func closePeriod(c *core.Ctx) (any, error) {
	if err := wholeShop(c); err != nil {
		return nil, err
	}
	p, id, err := period(c)
	if err != nil {
		return nil, err
	}
	var in struct {
		Accept bool `json:"accept_warnings"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if core.S(p, "status") != "open" {
		return nil, core.Errf("این دوره قبلاً بسته شده است.")
	}
	list, err := closingChecks(c, p)
	if err != nil {
		return nil, err
	}
	for _, k := range list {
		if k.State == "bad" || k.State == "warn" && !in.Accept {
			return nil, core.Errf("%s", k.Text)
		}
	}
	n, err := closeTemporary(c, p)
	if err != nil {
		return nil, err
	}
	if err := c.Tx.Update("fiscal_periods", id, core.M{"status": "closed", "closed_at": c.Stamp(), "closed_by": c.UserID()}); err != nil {
		return nil, err
	}
	c.Audit("close", "period", id, "بستن دورهٔ "+core.S(p, "name"), p, nil)
	return core.M{"entries": n}, c.CheckBooks()
}

// closeTemporary moves revenue, expense and drawings to retained earnings on the last day, one entry per branch
// so that the statements of each branch stay balanced.
func closeTemporary(c *core.Ctx, p core.M) (int, error) {
	end := core.S(p, "end_date")
	rows, err := c.Tx.Rows(`SELECT COALESCE(e.branch_id,0) AS branch,l.account_id,l.party_type,COALESCE(l.party_id,0) AS party_id,a.type,SUM(l.debit-l.credit) AS balance
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id
		WHERE `+live+` AND e.entry_date<=? AND (a.type IN('revenue','expense') OR a.sys_key='drawings') GROUP BY 1,2,3,4 HAVING balance<>0 ORDER BY 1,a.code`, end)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := 0; i < len(rows); {
		e := core.Entry{Date: end, Desc: "بستن حساب‌های موقت " + core.S(p, "name"), Kind: "closing", SourceType: srcClosing, SourceID: core.I(p, "id"), BranchID: core.I(rows[i], "branch")}
		var profit, drawings int64
		for ; i < len(rows) && core.I(rows[i], "branch") == e.BranchID; i++ {
			b := core.I(rows[i], "balance")
			l := core.Cr("", b, core.Party{Type: core.S(rows[i], "party_type"), ID: core.I(rows[i], "party_id")})
			l.AccountID = core.I(rows[i], "account_id")
			e.Lines = append(e.Lines, l)
			if core.S(rows[i], "type") == "equity" {
				drawings += b
			} else {
				profit -= b
			}
		}
		a, b := core.Cr("retained", profit), core.Dr("retained", drawings)
		a.Desc, b.Desc = "سود (زیان) دوره", "برداشت مالک در دوره"
		e.Lines = append(e.Lines, a, b)
		if _, err := c.Post(e); err != nil {
			return 0, err
		}
		n++
	}
	return n, nil
}

// openingPair posts the formal سند اختتامیه and سند افتتاحیه after a period is closed. Both carry the first day of the
// next period and no party, so on every date they cancel out and no balance of any account, party or fund changes.
func openingPair(c *core.Ctx) (any, error) {
	if err := wholeShop(c); err != nil {
		return nil, err
	}
	p, id, err := period(c)
	if err != nil {
		return nil, err
	}
	if core.S(p, "status") != "closed" {
		return nil, core.Errf("اول دوره را ببندید، بعد سند اختتامیه و افتتاحیه بسازید.")
	}
	ids, err := liveClosing(c, id, srcOpening)
	if err != nil {
		return nil, err
	}
	if len(ids) > 0 {
		return nil, core.Errf("سند اختتامیه و افتتاحیهٔ این دوره قبلاً ثبت شده است.")
	}
	rows, err := c.Tx.Rows(`SELECT l.account_id,SUM(l.debit-l.credit) AS balance FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id JOIN accounts a ON a.id=l.account_id
		WHERE `+live+` AND e.entry_date<=? GROUP BY 1 HAVING balance<>0 ORDER BY a.code`, p["end_date"])
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, core.Errf("در این دوره مانده‌ای برای انتقال نیست.")
	}
	closing := core.Entry{Date: core.AddDays(core.S(p, "end_date"), 1), Desc: "سند اختتامیهٔ " + core.S(p, "name"), Kind: "closing", SourceType: srcOpening, SourceID: id}
	opening := closing
	opening.Desc, opening.Kind = "سند افتتاحیه، انتقال مانده از "+core.S(p, "name"), "opening"
	for _, r := range rows {
		l := core.Dr("", core.I(r, "balance"))
		l.AccountID = core.I(r, "account_id")
		opening.Lines = append(opening.Lines, l)
		l.Debit, l.Credit = l.Credit, l.Debit
		closing.Lines = append(closing.Lines, l)
	}
	out := core.M{}
	if out["closing_id"], err = c.Post(closing); err != nil {
		return nil, err
	}
	if out["opening_id"], err = c.Post(opening); err != nil {
		return nil, err
	}
	c.Audit("opening", "period", id, "ثبت سند اختتامیه و افتتاحیهٔ "+core.S(p, "name"), nil, out)
	return out, c.CheckBooks()
}

func liveClosing(c *core.Ctx, periodID int64, source string) ([]int64, error) {
	rows, err := c.Tx.Rows("SELECT o.id FROM journal_entries o WHERE o.source_type=? AND o.source_id=? AND o.reversed_by IS NULL AND "+notMirror+" ORDER BY o.id DESC", source, periodID)
	var ids []int64
	for _, r := range rows {
		ids = append(ids, core.I(r, "id"))
	}
	return ids, err
}

func reopenPeriod(c *core.Ctx) (any, error) {
	if err := wholeShop(c); err != nil {
		return nil, err
	}
	p, id, err := period(c)
	if err != nil {
		return nil, err
	}
	why, err := reason(c)
	if err != nil {
		return nil, err
	}
	if core.S(p, "status") != "closed" {
		return nil, core.Errf("این دوره باز است.")
	}
	later, err := c.Tx.Str("SELECT name FROM fiscal_periods WHERE status='closed' AND start_date>? ORDER BY start_date DESC LIMIT 1", p["end_date"])
	if err != nil {
		return nil, err
	}
	if later != "" {
		return nil, core.Errf("اول دورهٔ «%s» را باز کنید. دوره‌ها از آخر به اول باز می‌شوند.", later)
	}
	if err := c.Tx.Update("fiscal_periods", id, core.M{"status": "open", "closed_at": "", "closed_by": nil}); err != nil {
		return nil, err
	}
	n := 0
	for _, source := range []string{srcOpening, srcClosing} {
		ids, err := liveClosing(c, id, source)
		if err != nil {
			return nil, err
		}
		for _, e := range ids {
			if err := mirror(c, e, why); err != nil {
				return nil, err
			}
			n++
		}
	}
	c.Audit("reopen", "period", id, "باز کردن دورهٔ "+core.S(p, "name")+": "+why, p, nil)
	return core.M{"reversed": n}, c.CheckBooks()
}

// mirror undoes a closing entry on its own date. Unlike c.ReverseEntry it keeps the kind, because reports
// skip entries by kind and would otherwise count the reversal as revenue and expense of the period.
func mirror(c *core.Ctx, id int64, why string) error {
	e, err := c.Tx.Row("SELECT * FROM journal_entries WHERE id=?", id)
	if err != nil {
		return err
	}
	lines, err := c.Tx.Rows("SELECT * FROM journal_lines WHERE entry_id=? ORDER BY id", id)
	if err != nil {
		return err
	}
	n := core.Entry{Date: core.S(e, "entry_date"), Desc: fmt.Sprintf("برگشت سند %d: %s (%s)", core.I(e, "number"), core.S(e, "description"), why), Kind: core.S(e, "kind"),
		SourceType: core.S(e, "source_type"), SourceID: core.I(e, "source_id"), BranchID: core.I(e, "branch_id")}
	for _, l := range lines {
		n.Lines = append(n.Lines, core.Line{AccountID: core.I(l, "account_id"), Party: core.Party{Type: core.S(l, "party_type"), ID: core.I(l, "party_id")}, Debit: core.I(l, "credit"), Credit: core.I(l, "debit"), Desc: core.S(l, "description")})
	}
	rid, err := c.Post(n)
	if err != nil {
		return err
	}
	return c.Tx.Update("journal_entries", id, core.M{"reversed_by": rid})
}
