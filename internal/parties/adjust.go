package parties

import (
	"fmt"
	"strings"

	"tebyar/internal/core"
)

// adjustment is an opening balance or a manual debit/credit note.
type adjustment struct {
	PartyType string `json:"party_type"`
	PartyID   int64  `json:"party_id"`
	DocDate   string `json:"doc_date"`
	Kind      string `json:"kind"`   // opening, debit (the party owes more), credit
	Amount    int64  `json:"amount"` // signed for opening: positive = the party owes the shop
	Note      string `json:"note"`
	AccountID *int64 `json:"account_id"` // counter account of a debit or credit note
	Reason    string `json:"reason"`
	Version   int64  `json:"version"`
}

// adjustmentSource names these documents in the journal and in document_versions. Their audit lines go under the
// customer or supplier, so that they show in the history on that page.
const adjustmentSource = "party_adjustment"

var adjustmentTitles = map[string]string{"opening": "ماندهٔ اول", "debit": "سند بدهکار", "credit": "سند بستانکار"}

func registerAdjustments(a *core.App) {
	a.Handle("GET /api/party-adjustments", "customers.view|suppliers.view", listAdjustments)
	a.Handle("GET /api/party-adjustments/{id}", "customers.view|suppliers.view", func(c *Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return getAdjustment(c, id)
	})
	a.Handle("POST /api/party-adjustments", "parties.adjust", func(c *Ctx) (any, error) {
		var in adjustment
		if err := c.Bind(&in); err != nil {
			return nil, err
		}
		id, err := saveAdjustment(c, 0, in)
		if err != nil {
			return nil, err
		}
		return getAdjustment(c, id)
	})
	a.Handle("PUT /api/party-adjustments/{id}", "parties.adjust", editAdjustment)
	a.Handle("POST /api/party-adjustments/{id}/void", "parties.adjust", voidAdjustment)
}

// adjustmentCols adds the version and the counter account, which live in the journal.
const adjustmentCols = `SELECT a.*,1+(SELECT COUNT(*) FROM document_versions v WHERE v.doc_type='party_adjustment' AND v.doc_id=a.id) AS version,
	(SELECT l.account_id FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id WHERE e.source_type='party_adjustment' AND e.source_id=a.id AND l.party_id IS NULL ORDER BY l.id DESC LIMIT 1) AS account_id,
	(SELECT e.branch_id FROM journal_entries e WHERE e.source_type='party_adjustment' AND e.source_id=a.id ORDER BY e.id DESC LIMIT 1) AS branch_id
	FROM party_adjustments a`

func listAdjustments(c *Ctx) (any, error) {
	k, err := parseKind(c.Q("party_type"))
	if err != nil {
		return nil, err
	}
	if err := c.Need(k.view()); err != nil {
		return nil, err
	}
	return adjustmentsOf(c, k, c.QInt("party_id"))
}

func adjustmentsOf(c *Ctx, k kind, id int64) ([]M, error) {
	return c.Tx.Rows(`SELECT x.*,ac.name AS account_name,COALESCE(u.full_name,'سیستم') AS username FROM (`+adjustmentCols+` WHERE a.party_type=? AND a.party_id=?) x
		LEFT JOIN accounts ac ON ac.id=x.account_id LEFT JOIN users u ON u.id=x.user_id ORDER BY x.doc_date DESC,x.id DESC`, string(k), id)
}

func getAdjustment(c *Ctx, id int64) (M, error) {
	r, err := c.Tx.Row(adjustmentCols+" WHERE a.id=?", id)
	if err != nil {
		return nil, err
	}
	return r, c.Need(kind(core.S(r, "party_type")).view())
}

// saveAdjustment writes the document (id 0 = new) and posts it. Undoing an earlier posting is the caller's job.
func saveAdjustment(c *Ctx, id int64, in adjustment) (int64, error) {
	k, err := parseKind(in.PartyType)
	if err != nil {
		return 0, err
	}
	name, err := c.Tx.Str("SELECT name FROM "+k.table()+" WHERE id=?", in.PartyID)
	if err != nil {
		return 0, err
	}
	if name == "" {
		return 0, core.Errf("%s را انتخاب کنید.", k.title())
	}
	title := adjustmentTitles[in.Kind]
	switch {
	case title == "":
		return 0, core.Errf("نوع سند را انتخاب کنید.")
	case in.Amount == 0 || in.Amount < 0 && in.Kind != "opening":
		return 0, core.Errf("مبلغ %s باید بیشتر از صفر باشد.", title)
	}
	counter := core.Line{Acc: "opening"}
	if in.Kind == "opening" {
		n, err := c.Tx.Int("SELECT number FROM party_adjustments WHERE party_type=? AND party_id=? AND kind='opening' AND status='posted' AND id<>?", in.PartyType, in.PartyID, id)
		if err != nil {
			return 0, err
		}
		if n != 0 {
			return 0, core.Errf("برای «%s» قبلاً ماندهٔ اول ثبت شده است (سند %d). همان را ویرایش کنید.", name, n)
		}
	} else if counter, err = counterAccount(c, in); err != nil {
		return 0, err
	}
	m := M{"party_type": in.PartyType, "party_id": in.PartyID, "doc_date": in.DocDate, "kind": in.Kind, "amount": in.Amount, "note": tidyText(in.Note)}
	if id == 0 {
		if m["number"], err = c.Next(adjustmentSource); err != nil {
			return 0, err
		}
		m["created_at"], m["user_id"] = c.Stamp(), c.UserID()
		if id, err = c.Tx.Insert("party_adjustments", m); err != nil {
			return 0, err
		}
		c.Audit("create", in.PartyType, in.PartyID, fmt.Sprintf("ثبت %s شمارهٔ %d", title, m["number"]), nil, m)
	} else if err = c.Tx.Update("party_adjustments", id, m); err != nil {
		return 0, err
	}
	amount := in.Amount
	if in.Kind == "credit" {
		amount = -amount
	}
	branch, err := c.DefaultBranch()
	if err != nil {
		return 0, err
	}
	own := core.Dr("", -amount)
	own.Acc, own.AccountID = counter.Acc, counter.AccountID
	desc := title + " " + k.title() + " " + name
	if in.Note != "" {
		desc += ": " + tidyText(in.Note)
	}
	_, err = c.Post(core.Entry{Date: in.DocDate, Desc: desc, SourceType: adjustmentSource, SourceID: id, BranchID: branch,
		Lines: []core.Line{core.Dr(k.account(), amount, core.Party{Type: in.PartyType, ID: in.PartyID}), own}})
	return id, err
}

// counterAccount is the other side of a debit or credit note: any detail account that no engine keeps in step with other tables.
func counterAccount(c *Ctx, in adjustment) (core.Line, error) {
	if in.AccountID == nil || *in.AccountID == 0 {
		if in.Kind == "debit" {
			return core.Line{Acc: "other_income"}, nil
		}
		return core.Line{Acc: "exp_misc"}, nil
	}
	a, err := c.Tx.Row("SELECT level,active,COALESCE(sys_key,'') AS sys_key FROM accounts WHERE id=?", *in.AccountID)
	if err != nil && err != core.ErrNotFound {
		return core.Line{}, err
	}
	if err != nil || core.I(a, "level") != 3 || core.I(a, "active") == 0 {
		return core.Line{}, core.Errf("حساب مقابل باید یک حساب معین فعال باشد.")
	}
	if key := core.S(a, "sys_key"); key != "" && strings.Contains(" cash bank inventory ar ap customer_deposit supplier_deposit notes_rec notes_collect notes_pay ", " "+key+" ") {
		return core.Line{}, core.Errf("این حساب فقط با سند خودش (دریافت، پرداخت، چک یا انبار) تغییر می‌کند. حساب دیگری انتخاب کنید.")
	}
	return core.Line{AccountID: *in.AccountID}, nil
}

// undoAdjustment keeps the current state as a version and reverses its posting.
func undoAdjustment(c *Ctx, id int64, reason string) (M, error) {
	old, err := getAdjustment(c, id)
	if err != nil {
		return nil, err
	}
	if core.S(old, "status") != "posted" {
		return nil, core.Errf("این سند قبلاً باطل شده است.")
	}
	if b := core.I(old, "branch_id"); b != 0 {
		if err := c.CheckBranch(b); err != nil {
			return nil, err
		}
	}
	if err := c.SaveVersion(adjustmentSource, id, core.I(old, "version"), old, reason); err != nil {
		return nil, err
	}
	return old, c.ReverseDoc(adjustmentSource, id, reason, core.ReverseOpts{})
}

func editAdjustment(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in adjustment
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	old, err := undoAdjustment(c, id, strings.TrimSpace(in.Reason))
	if err != nil {
		return nil, err
	}
	if in.Version != 0 && in.Version != core.I(old, "version") {
		return nil, core.Errf("این سند را کاربر دیگری تغییر داده است. دوباره آن را باز کنید.")
	}
	in.PartyType, in.PartyID, in.Kind = core.S(old, "party_type"), core.I(old, "party_id"), core.S(old, "kind")
	if _, err := saveAdjustment(c, id, in); err != nil {
		return nil, err
	}
	now, err := getAdjustment(c, id)
	c.Audit("edit", in.PartyType, in.PartyID, fmt.Sprintf("ویرایش %s شمارهٔ %d", adjustmentTitles[in.Kind], core.I(old, "number")), old, now)
	return now, err
}

func voidAdjustment(c *Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct{ Reason string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if in.Reason = strings.TrimSpace(in.Reason); in.Reason == "" {
		return nil, core.Errf("دلیل ابطال را بنویسید.")
	}
	old, err := undoAdjustment(c, id, in.Reason)
	if err != nil {
		return nil, err
	}
	c.Audit("void", core.S(old, "party_type"), core.I(old, "party_id"), fmt.Sprintf("ابطال %s شمارهٔ %d: %s", adjustmentTitles[core.S(old, "kind")], core.I(old, "number"), in.Reason), old, nil)
	return nil, c.Tx.Update("party_adjustments", id, M{"status": "void"})
}
