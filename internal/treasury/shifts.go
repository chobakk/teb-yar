package treasury

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

func registerShifts(a *core.App) {
	a.Handle("GET /api/shifts", "shifts.use|shifts.manage", listShifts)
	a.Handle("GET /api/shifts/current", "shifts.use|shifts.manage", currentShifts)
	a.Handle("GET /api/shifts/{id}", "shifts.use|shifts.manage", shiftDetail)
	a.Handle("POST /api/shifts", "shifts.use|shifts.manage", openShift)
	a.Handle("POST /api/shifts/{id}/close", "shifts.use|shifts.manage", closeShift)
	a.Handle("POST /api/shifts/{id}/reopen", "shifts.manage", reopenShift)
}

// Counting differences are posted as shift_open and shift; they are not part of what the shift itself moved.
const shiftMoves = " FROM cashbox_transactions t WHERE t.fund_type='cashbox' AND t.fund_id=s.cashbox_id AND t.shift_id=s.id AND t.source_type NOT IN('shift','shift_open')"

const shiftCols = `s.*,b.name AS cashbox_name,b.branch_id,u.full_name AS user_name,cu.full_name AS closed_by_name,
	(SELECT COALESCE(SUM(max(amount,0)),0)` + shiftMoves + `) AS cash_in,(SELECT COALESCE(SUM(max(-amount,0)),0)` + shiftMoves + `) AS cash_out`

const shiftFrom = "cash_shifts s JOIN cashboxes b ON b.id=s.cashbox_id LEFT JOIN users u ON u.id=s.user_id LEFT JOIN users cu ON cu.id=s.closed_by"

func shiftWhere(c *core.Ctx) *where {
	w := &where{}
	w.raw(c.BranchSQL("b.branch_id"))
	if !c.Can("shifts.manage") {
		w.add("s.user_id=?", c.UserID())
	}
	return w
}

func addExpected(rows ...core.M) {
	for _, r := range rows {
		if core.S(r, "closed_at") == "" {
			r["expected_amount"] = core.I(r, "opening_amount") + core.I(r, "cash_in") - core.I(r, "cash_out")
		}
	}
}

func listShifts(c *core.Ctx) (any, error) {
	w := shiftWhere(c)
	if d := c.Q("from"); d != "" {
		w.add("s.opened_at>=?", d)
	}
	if d := c.Q("to"); d != "" {
		w.add("s.opened_at<=?", d+" 23:59:59")
	}
	w.eq(c, "cashbox_id", "s.cashbox_id", "user_id", "s.user_id")
	switch c.Q("status") {
	case "open":
		w.add("s.closed_at=''")
	case "closed":
		w.add("s.closed_at<>''")
	case "diff":
		w.add("COALESCE(s.difference,0)<>0")
	}
	r, err := list(c, shiftCols, shiftFrom, w, "COALESCE(SUM(s.difference),0) AS difference,COALESCE(SUM(max(s.difference,0)),0) AS surplus,COALESCE(SUM(max(-s.difference,0)),0) AS shortage", "s.id DESC", map[string]string{"opened_at": "s.opened_at", "difference": "s.difference"})
	if err == nil {
		addExpected(r["rows"].([]core.M)...)
	}
	return r, err
}

// currentShifts answers what the shift page and the sales page need: every cash box the user may use, its balance and its open shift.
func currentShifts(c *core.Ctx) (any, error) {
	bs, args := c.BranchSQL("b.branch_id")
	boxes, err := c.Tx.Rows("SELECT b.id,b.name,b.branch_id,(SELECT COALESCE(SUM(amount),0) FROM cashbox_transactions WHERE fund_type='cashbox' AND fund_id=b.id) AS balance,s.id AS shift_id,s.user_id,s.opened_at,u.full_name AS user_name FROM cashboxes b LEFT JOIN cash_shifts s ON s.cashbox_id=b.id AND s.closed_at='' LEFT JOIN users u ON u.id=s.user_id WHERE b.active=1"+bs+" ORDER BY b.id", args...)
	if err != nil {
		return nil, err
	}
	var mine any
	for _, b := range boxes {
		own := c.User != nil && core.I(b, "user_id") == c.User.ID
		if own && mine == nil {
			mine = b["shift_id"]
		}
		b["mine"] = own
	}
	return core.M{"cashboxes": boxes, "shift_id": mine}, nil
}

func shiftRow(c *core.Ctx) (int64, core.M, error) {
	id, err := c.ID()
	if err != nil {
		return 0, nil, err
	}
	w := shiftWhere(c)
	r, err := c.Tx.Row("SELECT "+shiftCols+" FROM "+shiftFrom+" WHERE s.id=?"+w.sql.String(), append([]any{id}, w.args...)...)
	if err == nil {
		addExpected(r)
	}
	return id, r, err
}

func shiftDetail(c *core.Ctx) (any, error) {
	id, r, err := shiftRow(c)
	if err != nil {
		return nil, err
	}
	end := core.S(r, "closed_at")
	if end == "" {
		end = "9999"
	}
	if r["other_methods"], err = c.Tx.Rows("SELECT m.name,COUNT(*) AS n,SUM(x.amount) AS amount FROM receipts x JOIN payment_methods m ON m.key=x.method WHERE x.status='posted' AND x.method<>'cash' AND x.user_id=? AND x.created_at BETWEEN ? AND ? GROUP BY m.key ORDER BY m.sort", r["user_id"], r["opened_at"], end); err != nil {
		return nil, err
	}
	r["rows"], err = c.Tx.Rows("SELECT t.id,t.created_at,t.amount,t.description,t.source_type,CASE t.source_type WHEN 'check_event' THEN (SELECT check_id FROM check_events WHERE id=t.source_id) ELSE t.source_id END AS link_id FROM cashbox_transactions t WHERE t.shift_id=? AND t.source_type NOT IN('shift','shift_open') ORDER BY t.id", id)
	return r, err
}

func openShift(c *core.Ctx) (any, error) {
	var in struct {
		CashboxID     int64  `json:"cashbox_id"`
		OpeningAmount *int64 `json:"opening_amount"`
		Note          string `json:"note"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	box, err := c.Tx.Row("SELECT * FROM cashboxes WHERE id=? AND active=1", in.CashboxID)
	if err != nil {
		return nil, core.Errf("صندوق را انتخاب کنید.")
	}
	if err := c.CheckBranch(core.I(box, "branch_id")); err != nil {
		return nil, err
	}
	if in.OpeningAmount == nil || *in.OpeningAmount < 0 {
		return nil, core.Errf("پول شمرده‌شدهٔ اول شیفت را وارد کنید.")
	}
	if who, err := c.Tx.Str("SELECT u.full_name FROM cash_shifts s JOIN users u ON u.id=s.user_id WHERE s.cashbox_id=? AND s.closed_at=''", in.CashboxID); err != nil || who != "" {
		return nil, core.Errf("صندوق «%s» شیفت باز دارد (%s). اول آن را ببندید.", core.S(box, "name"), who)
	}
	book, err := c.FundBalance("cashbox", in.CashboxID)
	if err != nil {
		return nil, err
	}
	id, err := c.Tx.Insert("cash_shifts", core.M{"cashbox_id": in.CashboxID, "user_id": c.UserID(), "opened_at": c.Stamp(), "opening_amount": *in.OpeningAmount, "note": strings.TrimSpace(in.Note)})
	if err != nil {
		return nil, err
	}
	c.Audit("open_shift", "shift", id, "باز کردن شیفت «"+core.S(box, "name")+"»", nil, in)
	diff := *in.OpeningAmount - book
	return core.M{"id": id, "difference": diff}, postDifference(c, "shift_open", id, box, diff)
}

// postDifference brings the books of a cash box to the counted amount.
func postDifference(c *core.Ctx, source string, shift int64, box core.M, diff int64) error {
	if diff == 0 {
		return nil
	}
	desc, other := "اضافهٔ صندوق", "cash_over"
	if diff < 0 {
		desc, other = "کسری صندوق", "cash_short"
	}
	desc = fmt.Sprintf("%s، شیفت %d «%s»", desc, shift, core.S(box, "name"))
	l, err := c.MoveCash("cashbox", core.I(box, "id"), diff, c.Today(), "cash", "", desc, source, shift)
	if err != nil {
		return err
	}
	_, err = c.Post(core.Entry{Date: c.Today(), Desc: desc, SourceType: source, SourceID: shift, BranchID: core.I(box, "branch_id"), Lines: []core.Line{l, core.Cr(other, diff)}})
	return err
}

func closeShift(c *core.Ctx) (any, error) {
	id, r, err := shiftRow(c)
	if err != nil {
		return nil, err
	}
	var in struct {
		CountedAmount *int64 `json:"counted_amount"`
		Note          string `json:"note"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if core.S(r, "closed_at") != "" {
		return nil, core.Errf("این شیفت قبلاً بسته شده است.")
	}
	if in.CountedAmount == nil || *in.CountedAmount < 0 {
		return nil, core.Errf("پول شمرده‌شدهٔ آخر شیفت را وارد کنید.")
	}
	expected := core.I(r, "expected_amount")
	diff := *in.CountedAmount - expected
	if err := postDifference(c, "shift", id, core.M{"id": r["cashbox_id"], "name": r["cashbox_name"], "branch_id": r["branch_id"]}, diff); err != nil {
		return nil, err
	}
	m := core.M{"closed_at": c.Stamp(), "closed_by": c.UserID(), "expected_amount": expected, "counted_amount": *in.CountedAmount, "difference": diff, "note": joinNonEmpty(" | ", core.S(r, "note"), strings.TrimSpace(in.Note))}
	c.Audit("close_shift", "shift", id, "بستن شیفت «"+core.S(r, "cashbox_name")+"»", r, m)
	return core.M{"id": id, "difference": diff}, c.Tx.Update("cash_shifts", id, m)
}

// reopenShift takes back a closing with a wrong count, as long as nothing happened in the cash box since.
func reopenShift(c *core.Ctx) (any, error) {
	id, r, err := shiftRow(c)
	if err != nil {
		return nil, err
	}
	reason, err := bindReason(c)
	if err != nil {
		return nil, err
	}
	if core.S(r, "closed_at") == "" {
		return nil, core.Errf("این شیفت باز است.")
	}
	later, err := c.Tx.Int(`SELECT (SELECT COUNT(*) FROM cash_shifts WHERE cashbox_id=?1 AND id>?2)+(SELECT COUNT(*) FROM cashbox_transactions t WHERE fund_type='cashbox' AND fund_id=?1 AND COALESCE(shift_id,0)<>?2
		AND NOT (source_type='shift' AND source_id=?2) AND id>(SELECT COALESCE(MAX(id),0) FROM cashbox_transactions WHERE shift_id=?2) AND created_at>=?3)`, r["cashbox_id"], id, r["closed_at"])
	if err != nil {
		return nil, err
	}
	if later > 0 {
		return nil, core.Errf("بعد از بستن این شیفت، صندوق گردش یا شیفت جدید داشته است و دیگر باز نمی‌شود. اختلاف را با سند هزینه یا درآمد ثبت کنید.")
	}
	if err := c.ReverseDoc("shift", id, reason, core.ReverseOpts{}); err != nil {
		return nil, err
	}
	c.Audit("reopen_shift", "shift", id, "باز کردن دوبارهٔ شیفت: "+reason, r, nil)
	return core.M{"id": id}, c.Tx.Update("cash_shifts", id, core.M{"closed_at": "", "closed_by": nil, "expected_amount": nil, "counted_amount": nil, "difference": nil})
}
