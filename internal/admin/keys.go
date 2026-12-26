package admin

import (
	"strings"

	"tebyar/internal/core"
)

// Keys with which other programs on this computer work as one of the users.
func registerKeys(a *core.App) {
	const perm = "users.manage"
	a.Handle("GET /api/api-keys", perm, func(c *core.Ctx) (any, error) {
		bs, args := c.BranchSQL("u.branch_id")
		return c.Tx.Rows("SELECT k.id,k.name,k.user_id,u.full_name,u.username,u.active AS user_active,k.created_at,k.last_used_at FROM api_keys k JOIN users u ON u.id=k.user_id WHERE 1"+bs+" ORDER BY k.id DESC", args...)
	})
	a.Handle("POST /api/api-keys", perm, createKey)
	a.Handle("DELETE /api/api-keys/{id}", perm, deleteKey)
}

func createKey(c *core.Ctx) (any, error) {
	var in struct {
		Name   string `json:"name"`
		UserID int64  `json:"user_id"`
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	name, err := text(100, true)(c, strings.Join(strings.Fields(in.Name), " "))
	if err != nil {
		return nil, titled("نام کلید", err)
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM api_keys WHERE name=?", name); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, core.Errf("کلیدی با نام «%s» از قبل وجود دارد. نام دیگری بنویسید یا اول آن را حذف کنید.", name)
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM users WHERE id=? AND active=1", in.UserID); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, core.Errf("یک کاربر فعال برای کلید انتخاب کنید.")
	}
	u, err := mayManage(c, in.UserID)
	if err != nil {
		return nil, err
	}
	id, key, err := c.CreateAPIKey(name, in.UserID)
	if err != nil {
		return nil, err
	}
	c.Audit("create", "api_key", id, "ساخت کلید اتصال «"+name+"» برای "+core.S(u, "full_name"), nil, core.M{"name": name, "username": u["username"]})
	return core.M{"id": id, "key": key}, nil
}

func deleteKey(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	k, err := c.Tx.Row("SELECT name,user_id FROM api_keys WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	u, err := mayManage(c, core.I(k, "user_id"))
	if err != nil {
		return nil, err
	}
	c.Audit("delete", "api_key", id, "حذف کلید اتصال «"+core.S(k, "name")+"»", core.M{"name": k["name"], "username": u["username"]}, nil)
	_, err = c.Tx.Exec("DELETE FROM api_keys WHERE id=?", id)
	return nil, err
}
