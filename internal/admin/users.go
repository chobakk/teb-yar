package admin

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"tebyar/internal/core"
)

const stampFmt = "2006-01-02 15:04:05"

type userInput struct {
	Username string  `json:"username"`
	FullName string  `json:"full_name"`
	Phone    string  `json:"phone"`
	Password string  `json:"password"`
	BranchID *int64  `json:"branch_id"`
	RoleIDs  []int64 `json:"role_ids"`
	Active   *bool   `json:"active"`
}

func registerUsers(a *core.App) {
	const perm = "users.manage"
	a.Handle("GET /api/users", perm, listUsers)
	a.Handle("POST /api/users", perm, createUser)
	a.Handle("PUT /api/users/{id}", perm, updateUser)
	a.Handle("POST /api/users/{id}/password", perm, resetPassword)
	a.Handle("GET /api/sessions", perm, listSessions)
	a.Handle("DELETE /api/sessions/{id}", perm, endSession)
}

func sessionCutoff(c *core.Ctx) string {
	mins := c.SettingInt("session_minutes")
	if mins < 5 { // the same rule as core.authenticate
		mins = 720
	}
	return c.Now.Add(-time.Duration(mins) * time.Minute).Format(stampFmt)
}

func listUsers(c *core.Ctx) (any, error) {
	bs, args := c.BranchSQL("u.branch_id")
	rows, err := c.Tx.Rows(`SELECT u.id,u.username,u.full_name,u.phone,u.branch_id,COALESCE(b.name,'') AS branch_name,u.active,u.must_change_password,u.created_at,u.last_login_at,
		u.locked_until>? AS locked,(SELECT COUNT(*) FROM sessions s WHERE s.user_id=u.id AND s.last_seen>=?) AS sessions
		FROM users u LEFT JOIN branches b ON b.id=u.branch_id WHERE 1`+bs+` ORDER BY u.active DESC,u.full_name COLLATE FA`, append([]any{c.Stamp(), sessionCutoff(c)}, args...)...)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r["roles"], err = userRoles(c, core.I(r, "id")); err != nil {
			return nil, err
		}
	}
	return rows, nil
}

func userRoles(c *core.Ctx, id int64) ([]core.M, error) {
	return c.Tx.Rows("SELECT r.id,r.name,r.key FROM user_roles ur JOIN roles r ON r.id=ur.role_id WHERE ur.user_id=? ORDER BY r.id", id)
}

// userSnapshot is what the audit trail keeps about a user.
func userSnapshot(c *core.Ctx, id int64) (core.M, error) {
	m, err := c.Tx.Row(`SELECT u.username,u.full_name,u.phone,COALESCE(b.name,'همهٔ شعبه‌ها') AS branch_name,u.active FROM users u LEFT JOIN branches b ON b.id=u.branch_id WHERE u.id=?`, id)
	if err != nil {
		return nil, err
	}
	roles, err := userRoles(c, id)
	names := make([]string, len(roles))
	for i, r := range roles {
		names[i] = core.S(r, "name")
	}
	m["roles"] = strings.Join(names, "، ")
	return m, err
}

// mayGive refuses to hand out permissions the current user does not have.
func mayGive(c *core.Ctx, perms []core.M) error {
	for _, p := range perms {
		if !c.Can(core.S(p, "permission")) {
			return core.Errf("شما دسترسی «%s» را ندارید و نمی‌توانید آن را به کسی بدهید یا کاربر دارای آن را تغییر دهید.", core.S(p, "title"))
		}
	}
	return nil
}

const permSelect = "SELECT DISTINCT rp.permission,p.title FROM role_permissions rp JOIN permissions p ON p.key=rp.permission "

func mayGiveRole(c *core.Ctx, role int64) error {
	perms, err := c.Tx.Rows(permSelect+"WHERE rp.role_id=?", role)
	if err != nil {
		return err
	}
	return mayGive(c, perms)
}

// mayManage checks that the user exists, belongs to the caller's branch and has no more permissions than the caller.
func mayManage(c *core.Ctx, id int64) (core.M, error) {
	u, err := c.Tx.Row("SELECT id,username,full_name,branch_id FROM users WHERE id=?", id)
	if err != nil {
		return nil, err
	}
	if err := c.CheckBranch(core.I(u, "branch_id")); err != nil {
		return nil, err
	}
	perms, err := c.Tx.Rows(permSelect+"JOIN user_roles ur ON ur.role_id=rp.role_id WHERE ur.user_id=?", id)
	if err != nil {
		return nil, err
	}
	return u, mayGive(c, perms)
}

func checkUserBranch(c *core.Ctx, branch *int64) error {
	if branch == nil {
		return c.CheckBranch(0)
	}
	n, err := c.Tx.Int("SELECT COUNT(*) FROM branches WHERE id=? AND active=1", *branch)
	if err == nil && n == 0 {
		return core.Errf("شعبهٔ انتخاب‌شده فعال نیست.")
	}
	if err != nil {
		return err
	}
	return c.CheckBranch(*branch)
}

func checkUsername(c *core.Ctx, name string, id int64) error {
	n, err := c.Tx.Int("SELECT COUNT(*) FROM users WHERE username=? AND id<>?", name, id)
	if err == nil && n > 0 {
		return core.Errf("نام کاربری «%s» قبلاً استفاده شده است. نام دیگری بنویسید.", name)
	}
	return err
}

func createUser(c *core.Ctx) (any, error) {
	var in userInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if err := checkUserBranch(c, in.BranchID); err != nil {
		return nil, err
	}
	if err := checkUsername(c, core.Norm(in.Username), 0); err != nil {
		return nil, err
	}
	slices.Sort(in.RoleIDs)
	in.RoleIDs = slices.Compact(in.RoleIDs)
	for _, r := range in.RoleIDs {
		if err := mayGiveRole(c, r); err != nil {
			return nil, err
		}
	}
	id, err := c.CreateUser(in.Username, in.FullName, in.Password, in.BranchID, in.RoleIDs)
	if err != nil {
		return nil, err
	}
	// The first password is known to the manager, so the user has to choose an own one.
	if err := c.Tx.Update("users", id, core.M{"must_change_password": 1, "phone": strings.TrimSpace(in.Phone)}); err != nil {
		return nil, err
	}
	after, err := userSnapshot(c, id)
	if err != nil {
		return nil, err
	}
	c.Audit("create", "user", id, "ثبت کاربر "+core.S(after, "full_name"), nil, after)
	return core.M{"id": id}, nil
}

func updateUser(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in userInput
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	old, err := mayManage(c, id)
	if err != nil {
		return nil, err
	}
	name, full := core.Norm(in.Username), strings.TrimSpace(in.FullName)
	if name == "" || full == "" {
		return nil, core.Errf("نام کاربری و نام کامل را وارد کنید.")
	}
	if len(in.RoleIDs) == 0 {
		return nil, core.Errf("دست‌کم یک نقش برای کاربر انتخاب کنید.")
	}
	if err := checkUsername(c, name, id); err != nil {
		return nil, err
	}
	if in.BranchID == nil && old["branch_id"] != nil || in.BranchID != nil && *in.BranchID != core.I(old, "branch_id") {
		if err := checkUserBranch(c, in.BranchID); err != nil {
			return nil, err
		}
	}
	before, err := userSnapshot(c, id)
	if err != nil {
		return nil, err
	}
	active := in.Active == nil && core.I(before, "active") == 1 || in.Active != nil && *in.Active
	if err := setRoles(c, id, in.RoleIDs); err != nil {
		return nil, err
	}
	if !active && id == c.User.ID {
		return nil, core.Errf("حساب کاربری خودتان را نمی‌توانید غیرفعال کنید.")
	}
	if err := c.Tx.Update("users", id, core.M{"username": name, "full_name": full, "phone": strings.TrimSpace(in.Phone), "branch_id": in.BranchID, "active": active}); err != nil {
		return nil, err
	}
	admins, err := c.Tx.Int("SELECT COUNT(DISTINCT u.id) FROM users u JOIN user_roles ur ON ur.user_id=u.id JOIN roles r ON r.id=ur.role_id WHERE r.key='admin' AND u.active=1 AND u.branch_id IS NULL")
	if err != nil {
		return nil, err
	}
	if admins == 0 {
		return nil, core.Errf("این کاربر تنها مدیر سیستم است. اول برای یک کاربر فعال دیگر، نقش «مدیر سیستم» با دسترسی به همهٔ شعبه‌ها تعیین کنید.")
	}
	if !active {
		if _, err := c.Tx.Exec("DELETE FROM sessions WHERE user_id=?", id); err != nil {
			return nil, err
		}
	}
	after, err := userSnapshot(c, id)
	if err != nil {
		return nil, err
	}
	action, summary := "edit", "ویرایش کاربر "
	if active != (core.I(before, "active") == 1) {
		if action, summary = "deactivate", "غیرفعال کردن کاربر "; active {
			action, summary = "activate", "فعال کردن کاربر "
		}
	}
	b, a := changes(before, after)
	c.Audit(action, "user", id, summary+full, b, a)
	return nil, nil
}

func setRoles(c *core.Ctx, user int64, roles []int64) error {
	old, err := userRoles(c, user)
	if err != nil {
		return err
	}
	for _, r := range old {
		if slices.Contains(roles, core.I(r, "id")) {
			continue
		}
		if user == c.User.ID && core.S(r, "key") == "admin" {
			return core.Errf("نقش «مدیر سیستم» را نمی‌توانید از خودتان بردارید. این کار را باید مدیر دیگری انجام دهد.")
		}
		if _, err := c.Tx.Exec("DELETE FROM user_roles WHERE user_id=? AND role_id=?", user, r["id"]); err != nil {
			return err
		}
	}
	for _, id := range roles {
		if slices.ContainsFunc(old, func(r core.M) bool { return core.I(r, "id") == id }) {
			continue
		}
		if err := mayGiveRole(c, id); err != nil {
			return err
		}
		if _, err := c.Tx.Exec("INSERT OR IGNORE INTO user_roles(user_id,role_id) VALUES(?,?)", user, id); err != nil {
			return err
		}
	}
	return nil
}

func resetPassword(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	var in struct{ Password string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	if id == c.User.ID {
		return nil, core.Errf("رمز خودتان را از منوی حساب کاربری در بالای صفحه تغییر دهید.")
	}
	if _, err := mayManage(c, id); err != nil {
		return nil, err
	}
	return nil, c.SetPassword(id, in.Password, true)
}

// tokenHash is the key of the caller's own session, computed as in core.
func tokenHash(c *core.Ctx) string {
	h := sha256.Sum256([]byte(c.R.Header.Get("X-Token")))
	return hex.EncodeToString(h[:])
}

func listSessions(c *core.Ctx) (any, error) {
	bs, args := c.BranchSQL("u.branch_id")
	return c.Tx.Rows(`SELECT s.rowid AS id,u.id AS user_id,u.full_name,u.username,s.created_at,s.last_seen,s.ip,s.device,s.token_hash=? AS current
		FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.last_seen>=?`+bs+` ORDER BY s.last_seen DESC`,
		append([]any{tokenHash(c), sessionCutoff(c)}, args...)...)
}

func endSession(c *core.Ctx) (any, error) {
	id, err := c.ID()
	if err != nil {
		return nil, err
	}
	s, err := c.Tx.Row("SELECT user_id,token_hash FROM sessions WHERE rowid=?", id)
	if err != nil {
		return nil, err
	}
	u, err := mayManage(c, core.I(s, "user_id"))
	if err != nil {
		return nil, err
	}
	c.Audit("end_session", "user", core.I(s, "user_id"), "پایان دادن به ورود "+core.S(u, "full_name"), nil, nil)
	_, err = c.Tx.Exec("DELETE FROM sessions WHERE token_hash=?", s["token_hash"])
	return nil, err
}
