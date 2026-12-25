package admin

import (
	"strings"

	"tebyar/internal/core"
)

func registerRoles(a *core.App) {
	const perm = "users.manage"
	a.Handle("GET /api/roles", perm, listRoles)
	a.Handle("POST /api/roles", perm, func(c *core.Ctx) (any, error) { return saveRole(c, 0) })
	a.Handle("PUT /api/roles/{id}", perm, func(c *core.Ctx) (any, error) {
		id, err := c.ID()
		if err != nil {
			return nil, err
		}
		return saveRole(c, id)
	})
	a.Handle("DELETE /api/roles/{id}", perm, deleteRole)
}

func listRoles(c *core.Ctx) (any, error) {
	roles, err := c.Tx.Rows("SELECT r.id,r.key,r.name,r.is_system,(SELECT COUNT(*) FROM user_roles ur WHERE ur.role_id=r.id) AS users FROM roles r ORDER BY r.is_system DESC,r.id")
	if err != nil {
		return nil, err
	}
	for _, r := range roles {
		if r["permissions"], err = rolePerms(c, core.I(r, "id"), "rp.permission"); err != nil {
			return nil, err
		}
	}
	perms, err := c.Tx.Rows("SELECT key,title,section FROM permissions ORDER BY sort")
	return core.M{"roles": roles, "permissions": perms}, err
}

// rolePerms returns one column of a role's permissions; col comes from code.
func rolePerms(c *core.Ctx, role int64, col string) ([]string, error) {
	rows, err := c.Tx.Rows("SELECT "+col+" AS v FROM role_permissions rp JOIN permissions p ON p.key=rp.permission WHERE rp.role_id=? ORDER BY p.sort", role)
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = core.S(r, "v")
	}
	return out, err
}

func roleSnapshot(c *core.Ctx, id int64) (core.M, error) {
	r, err := c.Tx.Row("SELECT name FROM roles WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	titles, err := rolePerms(c, id, "p.title")
	r["permissions"] = strings.Join(titles, "، ")
	return r, err
}

func saveRole(c *core.Ctx, id int64) (any, error) {
	var in struct {
		Name        string
		Permissions []string
	}
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Name = strings.Join(strings.Fields(in.Name), " ")
	if in.Name == "" {
		return nil, core.Errf("نام نقش را بنویسید.")
	}
	if len(in.Permissions) == 0 {
		return nil, core.Errf("دست‌کم یک دسترسی برای این نقش انتخاب کنید.")
	}
	if n, err := c.Tx.Int("SELECT COUNT(*) FROM roles WHERE name=? AND id<>?", in.Name, id); err != nil {
		return nil, err
	} else if n > 0 {
		return nil, core.Errf("نقشی با نام «%s» از قبل وجود دارد.", in.Name)
	}
	var before core.M
	var err error
	if id == 0 {
		if id, err = c.Tx.Insert("roles", core.M{"name": in.Name}); err != nil {
			return nil, err
		}
	} else {
		key, err := c.Tx.Str("SELECT key FROM roles WHERE id=?", id)
		if err != nil {
			return nil, err
		}
		if key == "admin" {
			return nil, core.Errf("نقش «مدیر سیستم» همیشه همهٔ دسترسی‌ها را دارد و تغییر نمی‌کند. می‌توانید از آن یک نسخهٔ تازه بسازید.")
		}
		if before, err = roleSnapshot(c, id); err != nil {
			return nil, err
		}
		if err := mayGiveRole(c, id); err != nil {
			return nil, err
		}
		if err := c.Tx.Update("roles", id, core.M{"name": in.Name}); err != nil {
			return nil, err
		}
		if _, err := c.Tx.Exec("DELETE FROM role_permissions WHERE role_id=?", id); err != nil {
			return nil, err
		}
	}
	for _, p := range in.Permissions {
		if _, err := c.Tx.Exec("INSERT OR IGNORE INTO role_permissions(role_id,permission) VALUES(?,?)", id, p); err != nil {
			return nil, err
		}
	}
	if err := mayGiveRole(c, id); err != nil {
		return nil, err
	}
	after, err := roleSnapshot(c, id)
	if err != nil {
		return nil, err
	}
	if before == nil {
		c.Audit("create", "role", id, "ثبت نقش "+in.Name, nil, after)
	} else {
		b, a := changes(before, after)
		c.Audit("edit", "role", id, "ویرایش نقش "+in.Name, b, a)
	}
	return core.M{"id": id}, nil
}

func deleteRole(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	r, err := c.Tx.Row("SELECT name,is_system,(SELECT COUNT(*) FROM user_roles WHERE role_id=roles.id) AS users FROM roles WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if core.I(r, "is_system") == 1 {
		return nil, core.Errf("نقش‌های اصلی برنامه حذف نمی‌شوند.")
	}
	if n := core.I(r, "users"); n > 0 {
		return nil, core.Errf("این نقش به %d کاربر داده شده است. اول نقش آن کاربران را عوض کنید.", n)
	}
	before, err := roleSnapshot(c, id)
	if err != nil {
		return nil, err
	}
	c.Audit("delete", "role", id, "حذف نقش "+core.S(r, "name"), before, nil)
	_, err = c.Tx.Exec("DELETE FROM roles WHERE id=?", id)
	return nil, err
}
