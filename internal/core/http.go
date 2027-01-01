package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
)

// Ctx is one unit of work: a request, or a call through App.Do. Everything it does shares one transaction.
type Ctx struct {
	App  *App
	Tx   *Tx
	User *User // nil for the program itself
	Now  time.Time
	W    http.ResponseWriter
	R    *http.Request

	sessionHash, lastSeen string
	keyHash, keyName      string // set when another program works with a key
	handled               bool
	secret                bool // the answer must not be stored
	after                 []func()
	accounts              map[string]int64
}

type Handler func(c *Ctx) (any, error)

type router struct {
	app  *App
	mux  *http.ServeMux
	list []Route
}

// Route is one registered address; docs/API.md is checked against the full list.
type Route struct{ Pattern, Perm string }

func (a *App) Routes() []Route { return a.routes.list }

func newRouter(a *App) *router {
	r := &router{app: a, mux: http.NewServeMux()}
	r.mux.HandleFunc("/api/", func(w http.ResponseWriter, req *http.Request) {
		a.respond(&Ctx{App: a, W: w, R: req}, nil, errStatus(404, "این بخش پیدا نشد."))
	})
	return r
}

// Handle registers "METHOD /api/path/{id}". perm is a permission key, "a|b" for any of several,
// "" for any signed-in user, "-" for public. The handler runs in one transaction: GET is rolled back,
// other methods commit when the error is nil.
func (a *App) Handle(pattern, perm string, fn Handler) {
	a.routes.list = append(a.routes.list, Route{pattern, perm})
	a.routes.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) { a.serve(w, r, perm, fn) })
}

// HandleRaw is for long work (backup, download) that must not hold the transaction.
// The permission is checked first, then fn runs without c.Tx; use c.App.Do for database work.
func (a *App) HandleRaw(pattern, perm string, fn Handler) {
	a.routes.list = append(a.routes.list, Route{pattern, perm})
	a.routes.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		a.serveRaw(w, r, perm, fn)
	})
}

func (c *Ctx) allowed(perm string) error {
	if perm == "-" {
		return nil
	}
	if key := c.R.Header.Get("X-Api-Key"); key != "" {
		if err := c.authenticateKey(key); err != nil {
			return err
		}
		if closedToKeys(c.R.Pattern, perm) {
			return errStatus(403, "این کار با کلید اتصال ممکن نیست. باید با نام کاربری وارد برنامه شوید.")
		}
	} else if err := c.authenticate(c.R.Header.Get("X-Token")); err != nil {
		return err
	}
	if perm == "" {
		return nil
	}
	if c.User.mustChange && c.keyName == "" { // the key was not given out with the first password
		return errStatus(403, "اول گذرواژهٔ خود را عوض کنید.")
	}
	return c.Need(strings.Split(perm, "|")...)
}

func (a *App) serveRaw(w http.ResponseWriter, r *http.Request, perm string, fn Handler) {
	c := &Ctx{App: a, W: w, R: r, Now: a.Now()}
	err := a.Do(0, func(d *Ctx) error {
		d.R = r
		err := d.allowed(perm)
		if err == nil {
			_, err = d.touch()
		}
		c.User = d.User
		return err
	})
	var v any
	if err == nil {
		v, err = protect(fn, c)
	}
	a.respond(c, v, err)
}

func protect(fn Handler, c *Ctx) (v any, err error) {
	defer func() {
		if p := recover(); p != nil {
			stack := debug.Stack()
			err = fmt.Errorf("panic: %v\n%s", p, stack)
			if c.App.OnPanic != nil {
				c.App.OnPanic(c.R.Pattern, p, stack)
			}
		}
	}()
	return fn(c)
}

func (a *App) serve(w http.ResponseWriter, r *http.Request, perm string, fn Handler) {
	c := &Ctx{App: a, W: w, R: r, Now: a.Now()}
	var v any
	err := func() error {
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.db == nil {
			return errStatus(503, "فایل اطلاعات در دسترس نیست.")
		}
		stx, err := a.db.Begin()
		if err != nil {
			return err
		}
		defer stx.Rollback()
		c.Tx = &Tx{stx}
		if err := c.allowed(perm); err != nil {
			return err
		}
		touched, err := c.touch()
		if err != nil {
			return err
		}
		if r.Method == http.MethodGet {
			if touched { // keep the session alive, then read in a fresh transaction
				if err := stx.Commit(); err != nil {
					return err
				}
				if stx, err = a.db.Begin(); err != nil {
					return err
				}
				defer stx.Rollback()
				c.Tx = &Tx{stx}
			}
			v, err = protect(fn, c)
			return err
		}
		key := r.Header.Get("X-Request-Id")
		if c.User == nil {
			key = "" // sign-in and setup answers hold the session token, which must not be stored
		}
		if key != "" {
			key = fmt.Sprintf("%d %s %s %s", c.User.ID, r.Method, r.URL.Path, key)
			old, err := c.Tx.Str("SELECT response FROM idempotency_keys WHERE key=?", key)
			if err != nil {
				return err
			}
			if old != "" {
				v = json.RawMessage(old)
				return nil
			}
		}
		if v, err = protect(fn, c); err != nil {
			return err
		}
		if v == nil {
			v = M{"ok": true}
		}
		if key != "" && !c.handled && !c.secret {
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			if _, err := c.Tx.Insert("idempotency_keys", M{"key": key, "response": string(b), "created_at": c.Stamp()}); err != nil {
				return err
			}
		}
		return stx.Commit()
	}()
	if err == nil {
		for _, f := range c.after {
			f()
		}
	}
	a.respond(c, v, err)
}

func (a *App) respond(c *Ctx, v any, err error) {
	if e, ok := v.(error); ok && err == nil { // an answer that is an error but whose changes are kept (failed login)
		err = e
	}
	if c.handled && err == nil {
		return
	}
	c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
	c.W.Header().Set("Cache-Control", "no-store")
	if err != nil {
		status, msg := 500, "خطای داخلی برنامه. جزئیات در گزارش سیستم ثبت شد."
		if ue, ok := isUserError(err); ok {
			status, msg = ue.Status, ue.Msg
		} else if m := constraintMessage(err); m != "" {
			status, msg = 409, m
		} else if m := fileTrouble(err); m != "" {
			msg = m
		}
		if status >= 500 || status == 409 {
			a.Log("error", c.R.Method+" "+c.R.URL.Path, err.Error())
		}
		c.W.WriteHeader(status)
		json.NewEncoder(c.W).Encode(M{"error": msg})
		return
	}
	if v == nil {
		v = M{"ok": true}
	}
	json.NewEncoder(c.W).Encode(v)
}

// fileTrouble says what keeps the database file from being used, when the user can do something about it; "" for other errors.
func fileTrouble(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "database is locked"):
		return "برنامهٔ دیگری فایل اطلاعات را باز نگه داشته است. آن برنامه را ببندید و دوباره امتحان کنید."
	case strings.Contains(s, "disk is full"):
		return "دیسک پر است و چیزی ثبت نشد. کمی جا باز کنید و دوباره امتحان کنید."
	case strings.Contains(s, "readonly database"), strings.Contains(s, "unable to open database file"):
		return "در پوشهٔ برنامه نمی‌توان نوشت. پوشهٔ برنامه را به جایی مثل Documents ببرید و دوباره امتحان کنید."
	case strings.Contains(s, "disk image is malformed"), strings.Contains(s, "file is not a database"):
		return "فایل اطلاعات خراب شده است. آخرین فایل پشتیبان را بازیابی کنید. اگر برنامه باز نمی‌شود، فایل خراب را از پوشهٔ برنامه بردارید و فایل پشتیبان را با همان نام جای آن بگذارید."
	}
	return ""
}

func constraintMessage(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "UNIQUE constraint failed: stock_movements.reversal_of"):
		return "این سند قبلاً برگشت خورده است."
	case strings.Contains(s, "UNIQUE constraint failed: products.code"):
		return "کد کالا تکراری است."
	case strings.Contains(s, "UNIQUE constraint failed: product_barcodes"):
		return "این بارکد برای کالای دیگری ثبت شده است."
	case strings.Contains(s, "UNIQUE constraint failed"):
		return "موردی با همین مشخصات از قبل وجود دارد."
	case strings.Contains(s, "FOREIGN KEY constraint failed"):
		return "این مورد در سندهای دیگر استفاده شده یا مرجع آن پیدا نشد."
	}
	return ""
}

// Server returns the HTTP handler for the API plus static files.
func (a *App) Server(static http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Only this computer may talk to the program: blocks DNS rebinding and other web pages in a browser.
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "127.0.0.1" && host != "localhost" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+r.Host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-src 'self' blob:; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; font-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			r.Body = http.MaxBytesReader(w, r.Body, 64<<20)
			a.routes.mux.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})
}

// ---- request helpers ----

func (c *Ctx) Stamp() string { return c.Now.Format(stampFmt) }
func (c *Ctx) Today() string { return c.Now.Format("2006-01-02") }

// Bind decodes the JSON body into v.
func (c *Ctx) Bind(v any) error {
	var body bytes.Buffer
	if err := checkNumbers(io.TeeReader(c.R.Body, &body)); err != nil {
		return err
	}
	if err := json.Unmarshal(body.Bytes(), v); err != nil && body.Len() > 0 {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			return Errf("مقدار «%s» درست نیست.", te.Field)
		}
		return Errf("اطلاعات فرستاده‌شده درست نیست.")
	}
	return nil
}

// MaxNumber is the largest amount (rial) or quantity (thousandths) the program works with. Thousands of such numbers can be added up without overflow.
const MaxNumber = 1_000_000_000_000_000

var errTooBig = Errf("یکی از عددها بیش از اندازه بزرگ است. شاید بارکد در خانهٔ مبلغ یا تعداد خوانده شده باشد.")

// checkNumbers refuses a request with an absurd number: once such a number is in the books, their sums overflow and no report opens any more.
func checkNumbers(body io.Reader) error {
	d := json.NewDecoder(body)
	d.UseNumber()
	for {
		t, err := d.Token()
		if err != nil { // the end, or a mistake that decoding reports
			io.Copy(io.Discard, body)
			return nil
		}
		if n, ok := t.(json.Number); ok {
			if f, err := n.Float64(); err != nil || math.Abs(f) > MaxNumber {
				return errTooBig
			}
		}
	}
}

func (c *Ctx) Q(name string) string { return strings.TrimSpace(c.R.URL.Query().Get(name)) }
func (c *Ctx) QInt(name string) int64 {
	n, _ := strconv.ParseInt(Norm(c.Q(name)), 10, 64)
	return n
}

// ID reads the {id} part of the path.
func (c *Ctx) ID() (int64, error) { return c.PathInt("id") }
func (c *Ctx) PathInt(name string) (int64, error) {
	n, err := strconv.ParseInt(c.R.PathValue(name), 10, 64)
	if err != nil {
		return 0, ErrNotFound
	}
	return n, nil
}

// Page returns LIMIT and OFFSET from ?limit=&offset= (default 50, at most 5000).
func (c *Ctx) Page() (limit, offset int64) {
	limit, offset = c.QInt("limit"), c.QInt("offset")
	if limit <= 0 {
		limit = 50
	}
	return min(limit, 5000), max(offset, 0)
}

// Can reports a permission. The program itself (nil user) may do everything.
func (c *Ctx) Can(p string) bool { return c.User == nil || c.User.Has(p) }

// Need returns a 403 error unless the user has at least one of the permissions.
func (c *Ctx) Need(perms ...string) error {
	for _, p := range perms {
		if c.Can(p) {
			return nil
		}
	}
	return errStatus(403, "شما به این بخش دسترسی ندارید.")
}

// BranchSQL limits a query to the user's branch: append to WHERE. col is the branch column.
func (c *Ctx) BranchSQL(col string) (string, []any) {
	if c.User == nil || c.User.BranchID == nil {
		return "", nil
	}
	return " AND " + col + "=?", []any{*c.User.BranchID}
}

// CheckBranch refuses work on another branch.
func (c *Ctx) CheckBranch(id int64) error {
	if c.User != nil && c.User.BranchID != nil && *c.User.BranchID != id {
		return errStatus(403, "این سند مربوط به شعبهٔ دیگری است.")
	}
	return nil
}

// WarehouseBranch returns the branch of an active warehouse the user may use.
func (c *Ctx) WarehouseBranch(warehouseID int64) (int64, error) {
	r, err := c.Tx.Row("SELECT branch_id,active FROM warehouses WHERE id=?", warehouseID)
	if err == ErrNotFound || err == nil && I(r, "active") == 0 {
		return 0, Errf("انبار انتخاب‌شده فعال نیست.")
	}
	if err != nil {
		return 0, err
	}
	return I(r, "branch_id"), c.CheckBranch(I(r, "branch_id"))
}

func (c *Ctx) UserID() any {
	if c.User == nil {
		return nil
	}
	return c.User.ID
}

func (c *Ctx) IP() string {
	if c.R == nil {
		return ""
	}
	h, _, _ := net.SplitHostPort(c.R.RemoteAddr)
	if ip := net.ParseIP(h); ip != nil && !ip.IsLoopback() {
		return h
	}
	// The window runs on this computer, so its address in the shop's network says more than 127.0.0.1.
	// Dialling UDP only picks the network card, nothing is sent; it fails without a network.
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return h
	}
	defer conn.Close()
	h, _, _ = net.SplitHostPort(conn.LocalAddr().String())
	return h
}

func (c *Ctx) Device() string {
	if c.R == nil {
		return ""
	}
	return hostname + " / " + c.R.UserAgent()
}

// AfterCommit runs f once the transaction is safely stored.
func (c *Ctx) AfterCommit(f func()) { c.after = append(c.after, f) }

// Audit records who did what. before/after may be nil. A failure here shows up as a failed commit.
func (c *Ctx) Audit(action, entity string, id int64, summary string, before, after any) {
	name := "سیستم"
	if c.User != nil {
		name = c.User.Username
	}
	if c.keyName != "" { // in the text, so that every list that shows the event tells it
		summary += " (با کلید «" + c.keyName + "»)"
	}
	c.Tx.Insert("audit_logs", M{"at": c.Stamp(), "user_id": c.UserID(), "username": name, "action": action, "entity": entity, "entity_id": id, "summary": summary, "before_json": toJSON(before), "after_json": toJSON(after), "ip": c.IP(), "device": c.Device()})
}

// SaveVersion keeps the state of a document before it is edited or voided.
func (c *Ctx) SaveVersion(docType string, docID, version int64, snapshot any, reason string) error {
	_, err := c.Tx.Insert("document_versions", M{"doc_type": docType, "doc_id": docID, "version": version, "snapshot": toJSON(snapshot), "reason": reason, "user_id": c.UserID(), "created_at": c.Stamp()})
	return err
}

// File answers with a file instead of JSON: return c.File(...).
func (c *Ctx) File(name, mime string, data []byte, inline bool) (any, error) {
	c.handled = true
	disp := "attachment"
	if inline {
		disp = "inline"
	}
	c.W.Header().Set("Content-Type", mime)
	c.W.Header().Set("Content-Disposition", disp+"; filename*=UTF-8''"+pathEscape(name))
	c.W.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, err := c.W.Write(data)
	return nil, err
}

// Try runs fn in a savepoint: on error its changes are undone while the surrounding transaction can go on.
func (c *Ctx) Try(fn func() error) error {
	if _, err := c.Tx.Exec("SAVEPOINT try"); err != nil {
		return err
	}
	err := fn()
	if err != nil {
		if _, e := c.Tx.Exec("ROLLBACK TO try"); e != nil {
			return e
		}
	}
	if _, e := c.Tx.Exec("RELEASE try"); e != nil {
		return e
	}
	return err
}

// ---- settings and sequences ----

func (c *Ctx) Setting(key string) string {
	s, err := c.Tx.Str("SELECT value FROM system_settings WHERE key=?", key)
	if err != nil {
		return DefaultSettings[key]
	}
	return s
}

func (c *Ctx) SettingInt(key string) int64 { return atoi(c.Setting(key)) }

func (c *Ctx) SetSetting(key, value string) error {
	_, err := c.Tx.Exec("INSERT INTO system_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}

func (c *Ctx) PublicSettings() (map[string]string, error) {
	rows, err := c.Tx.Rows("SELECT key,value FROM system_settings")
	out := map[string]string{"app_version": c.App.Version}
	for _, r := range rows {
		if k := S(r, "key"); !secretSettings[k] {
			out[k] = S(r, "value")
		}
	}
	return out, err
}

// Next returns the next number of a named sequence, starting at 1.
func (c *Ctx) Next(seq string) (int64, error) {
	return c.Tx.Int("INSERT INTO sequences(name,value) VALUES(?,1) ON CONFLICT(name) DO UPDATE SET value=value+1 RETURNING value", seq)
}

// DocNumber builds an invoice number from a pattern: {seq}, {seq:5} (zero padded), {yyyy}, {yy}, {mm} (Jalali).
// The sequence restarts when the pattern holds the year or month.
func (c *Ctx) DocNumber(seq, pattern, date string) (string, error) {
	y, m, _ := Jalali(date)
	if !strings.Contains(pattern, "{seq") {
		pattern += "{seq}"
	}
	name := seq
	if strings.Contains(pattern, "{yy") {
		name += fmt.Sprintf(":%d", y)
		if strings.Contains(pattern, "{mm}") {
			name += fmt.Sprintf("-%d", m)
		}
	}
	n, err := c.Next(name)
	if err != nil {
		return "", err
	}
	out := strings.NewReplacer("{yyyy}", fmt.Sprint(y), "{yy}", fmt.Sprintf("%02d", y%100), "{mm}", fmt.Sprintf("%02d", m), "{seq}", fmt.Sprint(n)).Replace(pattern)
	for w := 1; w <= 9; w++ {
		out = strings.ReplaceAll(out, fmt.Sprintf("{seq:%d}", w), fmt.Sprintf("%0*d", w, n))
	}
	return out, nil
}

// I and S read a value from a row map; missing or NULL gives 0 or "".
func I(m M, k string) int64 {
	switch v := m[k].(type) {
	case int64:
		return v
	case int:
		return int64(v)
	case float64:
		return int64(v)
	case bool:
		if v {
			return 1
		}
	}
	return 0
}

func S(m M, k string) string { s, _ := m[k].(string); return s }
