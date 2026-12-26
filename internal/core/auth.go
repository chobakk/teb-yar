package core

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type User struct {
	ID         int64  `json:"id"`
	Username   string `json:"username"`
	FullName   string `json:"full_name"`
	BranchID   *int64 `json:"branch_id"` // nil = every branch
	perms      map[string]bool
	mustChange bool // the password was given by someone else and is not changed yet
}

func (u *User) Has(p string) bool { return u != nil && u.perms[p] }

// HashIterations is lowered only by tests.
var HashIterations = 600_000

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// passwordKey treats Persian digits as Latin ones: the same number key gives the one or the other, depending on the keyboard layout.
func passwordKey(pw, salt string, iterations int) ([]byte, error) {
	return pbkdf2.Key(sha256.New, strings.Map(latinDigit, pw), []byte(salt), iterations, 32)
}

func HashPassword(pw string) (string, error) {
	salt := randomHex(16)
	k, err := passwordKey(pw, salt, HashIterations)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%x", HashIterations, salt, k), nil
}

func CheckPassword(hash, pw string) bool {
	p := strings.Split(hash, "$")
	if len(p) != 4 {
		return false
	}
	it, err := strconv.Atoi(p[1])
	if err != nil || it < 1 {
		return false
	}
	want, err := hex.DecodeString(p[3])
	if err != nil {
		return false
	}
	k, err := passwordKey(pw, p[2], it)
	return err == nil && subtle.ConstantTimeCompare(k, want) == 1
}

func ValidatePassword(pw string) error {
	if len([]rune(pw)) < 6 {
		return Errf("رمز عبور باید دست‌کم ۶ نویسه باشد.")
	}
	return nil
}

func loadUser(tx *Tx, id int64) (*User, error) {
	u := &User{perms: map[string]bool{}}
	var active bool
	err := tx.QueryRow("SELECT id,username,full_name,branch_id,active,must_change_password FROM users WHERE id=?", id).Scan(&u.ID, &u.Username, &u.FullName, &u.BranchID, &active, &u.mustChange)
	if err != nil || !active {
		return nil, errStatus(401, "کاربر فعال نیست.")
	}
	rows, err := tx.Rows("SELECT DISTINCT rp.permission FROM user_roles ur JOIN role_permissions rp ON rp.role_id=ur.role_id WHERE ur.user_id=?", id)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		u.perms[r["permission"].(string)] = true
	}
	return u, nil
}

func (u *User) permList() []string {
	out := []string{}
	for _, p := range Permissions {
		if u.perms[p.key] {
			out = append(out, p.key)
		}
	}
	return out
}

func tokenHash(tok string) string { h := sha256.Sum256([]byte(tok)); return hex.EncodeToString(h[:]) }

const stampFmt = "2006-01-02 15:04:05"

// CreateUser adds a user with the given role ids.
func (c *Ctx) CreateUser(username, fullName, password string, branchID *int64, roleIDs []int64) (int64, error) {
	username = strings.TrimSpace(Norm(username))
	if username == "" || strings.TrimSpace(fullName) == "" {
		return 0, Errf("نام کاربری و نام کامل را وارد کنید.")
	}
	if len(roleIDs) == 0 {
		return 0, Errf("دست‌کم یک نقش برای کاربر انتخاب کنید.")
	}
	if err := ValidatePassword(password); err != nil {
		return 0, err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return 0, err
	}
	id, err := c.Tx.Insert("users", M{"username": username, "full_name": strings.TrimSpace(fullName), "password_hash": hash, "branch_id": branchID, "created_at": c.Stamp()})
	if err != nil {
		return 0, err
	}
	for _, r := range roleIDs {
		if _, err := c.Tx.Insert("user_roles", M{"user_id": id, "role_id": r}); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func (c *Ctx) startSession(userID int64) (M, error) {
	tok := randomHex(32)
	if _, err := c.Tx.Insert("sessions", M{"token_hash": tokenHash(tok), "user_id": userID, "created_at": c.Stamp(), "last_seen": c.Stamp(), "ip": c.IP(), "device": c.Device()}); err != nil {
		return nil, err
	}
	u, err := loadUser(c.Tx, userID)
	if err != nil {
		return nil, err
	}
	c.User = u
	m, err := c.sessionInfo()
	if err != nil {
		return nil, err
	}
	m["token"] = tok
	return m, nil
}

// CreateAPIKey makes a key for another program that works as the given user. The key is in the answer only; the database keeps its hash.
func (c *Ctx) CreateAPIKey(name string, userID int64) (id int64, key string, err error) {
	key, c.secret = randomHex(32), true
	id, err = c.Tx.Insert("api_keys", M{"name": name, "key_hash": tokenHash(key), "user_id": userID, "created_at": c.Stamp()})
	return id, key, err
}

func (c *Ctx) sessionInfo() (M, error) {
	set, err := c.PublicSettings()
	return M{"user": c.User, "permissions": c.User.permList(), "settings": set, "must_change_password": c.User.mustChange}, err
}

// login returns the answer or a user error. Failed attempts must be committed, so the error is carried in the second value.
func (c *Ctx) login(username, password string) (M, error, error) {
	fail := errStatus(400, "نام کاربری یا رمز عبور درست نیست.")
	row, err := c.Tx.Row("SELECT id,password_hash,active,failed_logins,locked_until FROM users WHERE username=?", Norm(username))
	if err == ErrNotFound {
		CheckPassword("pbkdf2-sha256$"+strconv.Itoa(HashIterations)+"$00$00", password) // same delay for unknown names
		c.Audit("login_failed", "user", 0, "نام کاربری ناشناس", nil, nil)
		return nil, fail, nil
	}
	if err != nil {
		return nil, nil, err
	}
	id := I(row, "id")
	// A later time than five minutes from now means that the computer's clock was set back.
	if u := S(row, "locked_until"); u > c.Stamp() && u <= c.Now.Add(5*time.Minute).Format(stampFmt) {
		return nil, errStatus(400, "به‌خاطر چند بار رمز اشتباه، ورود چند دقیقه بسته است."), nil
	}
	if !CheckPassword(S(row, "password_hash"), password) {
		n, until := I(row, "failed_logins")+1, ""
		if n >= 5 {
			n, until = 0, c.Now.Add(5*time.Minute).Format(stampFmt)
		}
		c.Audit("login_failed", "user", id, "رمز اشتباه", nil, nil)
		return nil, fail, c.Tx.Update("users", id, M{"failed_logins": n, "locked_until": until})
	}
	if I(row, "active") == 0 {
		return nil, errStatus(400, "این کاربر غیرفعال است."), nil
	}
	if err := c.Tx.Update("users", id, M{"failed_logins": 0, "locked_until": "", "last_login_at": c.Stamp()}); err != nil {
		return nil, nil, err
	}
	m, err := c.startSession(id)
	if err == nil {
		c.Audit("login", "user", id, "ورود به برنامه", nil, nil)
	}
	return m, nil, err
}

func (c *Ctx) authenticate(token string) error {
	unauth := errStatus(401, "برای ادامه وارد برنامه شوید.")
	if token == "" {
		return unauth
	}
	h := tokenHash(token)
	row, err := c.Tx.Row("SELECT user_id,last_seen FROM sessions WHERE token_hash=?", h)
	if err == ErrNotFound {
		return unauth
	}
	if err != nil {
		return err
	}
	mins := atoi(c.Setting("session_minutes"))
	if mins < 5 {
		mins = 720
	}
	if S(row, "last_seen") < c.Now.Add(-time.Duration(mins)*time.Minute).Format(stampFmt) {
		return unauth
	}
	if c.User, err = loadUser(c.Tx, I(row, "user_id")); err != nil {
		return err
	}
	c.sessionHash, c.lastSeen = h, S(row, "last_seen")
	return nil
}

// authenticateKey signs in another program by its key, with the rights of the user the key belongs to.
func (c *Ctx) authenticateKey(key string) error {
	h := tokenHash(key)
	row, err := c.Tx.Row("SELECT name,user_id,last_used_at FROM api_keys WHERE key_hash=?", h)
	if err == ErrNotFound {
		return errStatus(401, "کلید اتصال درست نیست یا حذف شده است.")
	}
	if err != nil {
		return err
	}
	if c.User, err = loadUser(c.Tx, I(row, "user_id")); err != nil {
		return err
	}
	c.keyHash, c.keyName, c.lastSeen = h, S(row, "name"), S(row, "last_used_at")
	return nil
}

// closedToKeys tells what a key may never do, whatever its user may: accounts, the database file, the program itself.
func closedToKeys(pattern, perm string) bool {
	return perm == "users.manage" || perm == "backup.manage" || pattern == "POST /api/me/password" || pattern == "POST /api/logout"
}

// touch keeps the time of the last use, at most once a minute, and tells whether it wrote something.
func (c *Ctx) touch() (bool, error) {
	// A last use in the future means that the clock was set back; the session would otherwise not end until then.
	if c.sessionHash+c.keyHash == "" || c.lastSeen >= c.Now.Add(-time.Minute).Format(stampFmt) && c.lastSeen <= c.Stamp() {
		return false, nil
	}
	q, hash := "UPDATE sessions SET last_seen=? WHERE token_hash=?", c.sessionHash
	if c.keyHash != "" {
		q, hash = "UPDATE api_keys SET last_used_at=? WHERE key_hash=?", c.keyHash
	}
	_, err := c.Tx.Exec(q, c.Stamp(), hash)
	return true, err
}
