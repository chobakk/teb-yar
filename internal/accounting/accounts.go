package accounting

import (
	"strings"

	"tebyar/internal/core"
)

func listAccounts(c *core.Ctx) (any, error) {
	branch, err := branchOf(c)
	if err != nil {
		return nil, err
	}
	bs, args := branchCond(branch)
	rows, err := c.Tx.Rows(`SELECT a.id,a.code,a.name,a.level,a.parent_id,a.type,a.nature,a.sys_key,a.active,COALESCE(t.debit,0) AS debit,COALESCE(t.credit,0) AS credit,
		EXISTS(SELECT 1 FROM journal_lines x WHERE x.account_id=a.id) AS used
		FROM accounts a LEFT JOIN (SELECT l.account_id,SUM(l.debit) AS debit,SUM(l.credit) AS credit FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id WHERE `+live+bs+` GROUP BY 1) t ON t.account_id=a.id
		ORDER BY a.code`, args...)
	if err != nil {
		return nil, err
	}
	byID := map[int64]core.M{}
	for _, r := range rows {
		byID[core.I(r, "id")] = r
	}
	for _, r := range rows {
		if core.I(r, "level") != 3 {
			continue
		}
		for p := byID[core.I(r, "parent_id")]; p != nil; p = byID[core.I(p, "parent_id")] {
			p["debit"], p["credit"] = core.I(p, "debit")+core.I(r, "debit"), core.I(p, "credit")+core.I(r, "credit")
		}
	}
	for _, r := range rows {
		r["balance"] = core.I(r, "debit") - core.I(r, "credit")
	}
	return core.M{"rows": rows}, nil
}

type accountInput struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	ParentID int64  `json:"parent_id"`
	Type     string `json:"type"` // only for a new group; others inherit it
	Active   *bool  `json:"active"`
}

var typeNature = map[string]string{"asset": "debit", "expense": "debit", "liability": "credit", "equity": "credit", "revenue": "credit"}

// values checks the code and name against the parent and returns the columns to store.
func (in *accountInput) values(c *core.Ctx, id int64) (core.M, error) {
	in.Name, in.Code = strings.TrimSpace(in.Name), core.Norm(in.Code)
	if in.Name == "" {
		return nil, core.Errf("نام حساب را بنویسید.")
	}
	if in.Code == "" || len(in.Code) > 12 || strings.Trim(in.Code, "0123456789") != "" {
		return nil, core.Errf("کد حساب باید فقط رقم باشد و حداکثر ۱۲ رقم داشته باشد.")
	}
	m := core.M{"code": in.Code, "name": in.Name, "parent_id": nil, "level": 1, "type": in.Type, "nature": typeNature[in.Type]}
	if in.ParentID != 0 {
		p, err := c.Tx.Row("SELECT * FROM accounts WHERE id=?", in.ParentID)
		if err != nil {
			return nil, err
		}
		if core.I(p, "level") == 3 {
			return nil, core.Errf("زیر حساب معین حساب دیگری ساخته نمی‌شود. یک گروه یا حساب کل انتخاب کنید.")
		}
		if core.I(p, "active") == 0 {
			return nil, core.Errf("حساب بالادست غیرفعال است. اول آن را فعال کنید.")
		}
		if code := core.S(p, "code"); !strings.HasPrefix(in.Code, code) || in.Code == code {
			return nil, core.Errf("کد حساب باید با کد حساب بالادست (%s) شروع شود و از آن بلندتر باشد.", code)
		}
		m["parent_id"], m["level"], m["type"], m["nature"] = in.ParentID, core.I(p, "level")+1, p["type"], p["nature"]
	} else if typeNature[in.Type] == "" {
		return nil, core.Errf("نوع گروه حساب را انتخاب کنید.")
	}
	dup, err := c.Tx.Str("SELECT name FROM accounts WHERE code=? AND id<>?", in.Code, id)
	if err != nil {
		return nil, err
	}
	if dup != "" {
		return nil, core.Errf("کد %s برای حساب «%s» استفاده شده است. کد دیگری بنویسید.", in.Code, dup)
	}
	return m, nil
}

func createAccount(c *core.Ctx) (any, error) {
	var in accountInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	m, err := in.values(c, 0)
	if err != nil {
		return nil, err
	}
	id, err := c.Tx.Insert("accounts", m)
	if err != nil {
		return nil, err
	}
	c.Audit("create", "account", id, "ساخت حساب "+in.Code+" "+in.Name, nil, m)
	return core.M{"id": id}, nil
}

func updateAccount(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	old, err := c.Tx.Row("SELECT * FROM accounts WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	in := accountInput{Code: core.S(old, "code"), Name: core.S(old, "name"), ParentID: core.I(old, "parent_id"), Type: core.S(old, "type")}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Code = core.Norm(in.Code)
	m := core.M{"name": strings.TrimSpace(in.Name)}
	if m["name"] == "" {
		return nil, core.Errf("نام حساب را بنویسید.")
	}
	if in.Code != core.S(old, "code") || in.ParentID != core.I(old, "parent_id") || in.Type != core.S(old, "type") {
		if old["sys_key"] != nil {
			return nil, core.Errf("«%s» حساب اصلی برنامه است. فقط نام آن را می‌توانید تغییر دهید.", core.S(old, "name"))
		}
		n, err := c.Tx.Int("SELECT COUNT(*) FROM accounts WHERE parent_id=?", id)
		if err != nil {
			return nil, err
		}
		if n > 0 {
			return nil, core.Errf("این حساب زیرمجموعه دارد و کد یا جای آن تغییر نمی‌کند.")
		}
		if m, err = in.values(c, id); err != nil {
			return nil, err
		}
		if m["level"] != core.I(old, "level") || m["type"] != old["type"] {
			return nil, core.Errf("حساب را فقط می‌توانید به حساب بالادستی از همان نوع و همان سطح ببرید.")
		}
	}
	if in.Active != nil && *in.Active != (core.I(old, "active") == 1) {
		if *in.Active {
			err = parentActive(c, old)
		} else {
			err = canDeactivate(c, old)
		}
		if err != nil {
			return nil, err
		}
		m["active"] = *in.Active
	}
	c.Audit("edit", "account", id, "ویرایش حساب "+in.Code+" "+core.S(m, "name"), old, m)
	return core.M{"id": id}, c.Tx.Update("accounts", id, m)
}

func parentActive(c *core.Ctx, a core.M) error {
	n, err := c.Tx.Int("SELECT COUNT(*) FROM accounts WHERE id=? AND active=0", a["parent_id"])
	if err == nil && n > 0 {
		err = core.Errf("حساب بالادست غیرفعال است. اول آن را فعال کنید.")
	}
	return err
}

func canDeactivate(c *core.Ctx, a core.M) error {
	if a["sys_key"] != nil {
		return core.Errf("«%s» حساب اصلی برنامه است و غیرفعال نمی‌شود.", core.S(a, "name"))
	}
	for _, k := range []struct{ q, msg string }{
		{"SELECT COUNT(*) FROM accounts WHERE parent_id=? AND active=1", "این حساب زیرمجموعهٔ فعال دارد. اول زیرمجموعه‌ها را غیرفعال کنید."},
		{"SELECT COUNT(*) FROM expense_categories WHERE account_id=? AND active=1", "این حساب به یک دستهٔ هزینه یا درآمد وصل است. اول آن دسته را غیرفعال کنید."},
		{"SELECT SUM(l.debit-l.credit) FROM journal_lines l JOIN accounts a ON a.id=l.account_id WHERE a.id=? AND a.type IN('asset','liability','equity')", "این حساب مانده دارد. اول مانده را با سند دستی به حساب دیگری ببرید."},
	} {
		if n, err := c.Tx.Int(k.q, a["id"]); err != nil {
			return err
		} else if n != 0 {
			return core.Errf("%s", k.msg)
		}
	}
	return nil
}

func deleteAccount(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	a, err := c.Tx.Row("SELECT * FROM accounts WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if a["sys_key"] != nil {
		return nil, core.Errf("«%s» حساب اصلی برنامه است و حذف نمی‌شود.", core.S(a, "name"))
	}
	used, err := c.Tx.Int(`SELECT EXISTS(SELECT 1 FROM accounts WHERE parent_id=?1) + EXISTS(SELECT 1 FROM journal_lines WHERE account_id=?1) + EXISTS(SELECT 1 FROM expense_categories WHERE account_id=?1)
		+ EXISTS(SELECT 1 FROM receipts WHERE account_id=?1) + EXISTS(SELECT 1 FROM payments WHERE account_id=?1)`, id)
	if err != nil {
		return nil, err
	}
	if used > 0 {
		return nil, core.Errf("حساب «%s» استفاده شده یا زیرمجموعه دارد و حذف نمی‌شود. می‌توانید آن را غیرفعال کنید.", core.S(a, "name"))
	}
	c.Audit("delete", "account", id, "حذف حساب "+core.S(a, "code")+" "+core.S(a, "name"), a, nil)
	_, err = c.Tx.Exec("DELETE FROM accounts WHERE id=?", id)
	return nil, err
}
