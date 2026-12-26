package admin

import (
	"encoding/json"
	"strings"

	"tebyar/internal/core"
)

func registerActivity(a *core.App) {
	const perm = "audit.view"
	a.Handle("GET /api/audit", perm, listAudit)
	a.Handle("GET /api/audit/filters", perm, func(c *core.Ctx) (any, error) {
		out := core.M{}
		for _, col := range []string{"action", "entity"} {
			rows, err := c.Tx.Rows("SELECT DISTINCT " + col + " AS v FROM audit_logs WHERE " + col + "<>'' ORDER BY 1")
			if err != nil {
				return nil, err
			}
			out[col] = rows
		}
		bs, args := c.BranchSQL("branch_id")
		users, err := c.Tx.Rows("SELECT id,full_name AS name FROM users WHERE 1"+bs+" ORDER BY full_name COLLATE FA", args...)
		out["users"] = users
		return out, err
	})
	a.Handle("GET /api/audit/{id}", perm, auditDetail)
	a.Handle("GET /api/logs", perm, listLogs)
}

// auditBranch hides the work of other branches from a user who belongs to one branch.
func auditBranch(c *core.Ctx) (string, []any) {
	bs, args := c.BranchSQL("branch_id")
	if bs == "" {
		return "", nil
	}
	return " AND a.user_id IN (SELECT id FROM users WHERE 1" + bs + ")", args
}

// spaced makes a text column comparable with core.Norm, which turns half-spaces into spaces.
func spaced(col string) string { return "REPLACE(" + col + ",char(8204),' ')" }

func dateFilter(c *core.Ctx, col string) (string, []any) {
	var sql string
	var args []any
	if d := c.Q("from"); core.ValidDate(d) {
		sql, args = sql+" AND "+col+">=?", append(args, d)
	}
	if d := c.Q("to"); core.ValidDate(d) {
		sql, args = sql+" AND "+col+"<?", append(args, core.AddDays(d, 1))
	}
	return sql, args
}

// actor finds the person behind an entry; a failed login has no user yet, only the account that was tried.
const actor = "LEFT JOIN users u ON u.id=CASE WHEN a.action='login_failed' THEN a.entity_id ELSE a.user_id END"

func listAudit(c *core.Ctx) (any, error) {
	where, args := auditBranch(c)
	add := func(sql string, a ...any) { where, args = where+sql, append(args, a...) }
	if c.Q("kind") == "session" {
		add(" AND a.action IN('login','login_failed','logout','end_session')")
	}
	if n := c.QInt("user_id"); n != 0 {
		add(" AND a.user_id=?", n)
	}
	for _, k := range []string{"action", "entity"} {
		if v := c.Q(k); v != "" {
			add(" AND a."+k+"=?", v)
		}
	}
	if n := c.QInt("entity_id"); n != 0 {
		add(" AND a.entity_id=?", n)
	}
	s, sa := dateFilter(c, "a.at")
	add(s, sa...)
	s, sa = core.SearchLike(spaced("a.summary||' '||a.username"), c.Q("q"))
	add(s, sa...)
	total, err := c.Tx.Int("SELECT COUNT(*) FROM audit_logs a WHERE 1"+where, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows(`SELECT a.id,a.at,a.user_id,COALESCE(u.full_name,a.username) AS user_name,a.username,a.action,a.entity,a.entity_id,a.summary,a.ip,a.device,
		a.before_json<>'' OR a.after_json<>'' AS has_detail FROM audit_logs a `+actor+` WHERE 1`+where+" ORDER BY a.id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	return core.M{"rows": rows, "total": total}, err
}

func auditDetail(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	where, args := auditBranch(c)
	r, err := c.Tx.Row("SELECT a.*,COALESCE(u.full_name,a.username) AS user_name FROM audit_logs a "+actor+" WHERE a.id=?"+where, append([]any{id}, args...)...)
	if err != nil {
		return nil, err
	}
	for _, k := range []string{"before", "after"} {
		var v any
		if s := core.S(r, k+"_json"); s != "" {
			if err := json.Unmarshal([]byte(s), &v); err != nil {
				return nil, err
			}
		}
		if !c.Can("products.cost") {
			if strings.HasPrefix(core.S(r, "entity"), "purchase") { // every amount of a purchase tells its price
				v = nil
			}
			hideCosts(v)
		}
		delete(r, k+"_json")
		r[k] = v
	}
	return r, nil
}

// hideCosts removes purchase prices and profit from a stored snapshot.
func hideCosts(v any) {
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			hideCosts(e)
		}
	case map[string]any:
		for k, e := range x {
			if k == "value" || k == "purchase_price" || strings.Contains(k, "cost") || strings.Contains(k, "profit") {
				delete(x, k)
			} else {
				hideCosts(e)
			}
		}
	}
}

func listLogs(c *core.Ctx) (any, error) {
	where, args := dateFilter(c, "at")
	if v := c.Q("level"); v != "" {
		where, args = where+" AND level=?", append(args, v)
	}
	s, sa := core.SearchLike(spaced("source||' '||message"), c.Q("q"))
	where, args = where+s, append(args, sa...)
	total, err := c.Tx.Int("SELECT COUNT(*) FROM system_logs WHERE 1"+where, args...)
	if err != nil {
		return nil, err
	}
	limit, offset := c.Page()
	rows, err := c.Tx.Rows("SELECT id,at,level,source,message FROM system_logs WHERE 1"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", append(args, limit, offset)...)
	return core.M{"rows": rows, "total": total}, err
}
