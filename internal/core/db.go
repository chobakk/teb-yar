package core

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed schema.sql
var schemaV1 string

// migrations[i] upgrades user_version i to i+1. Never edit a released entry: append a new one.
var migrations = []func(*Tx) error{
	func(tx *Tx) error {
		if _, err := tx.Exec(schemaV1); err != nil {
			return err
		}
		return seedBase(tx)
	},
	func(tx *Tx) error { // indexes only: with some years of data the lists and reports read whole tables without them
		_, err := tx.Exec(indexesV2)
		return err
	},
	func(tx *Tx) error { // 1.1.0 looked for updates in a separate repository while the source was private; undone below
		_, err := tx.Exec("UPDATE system_settings SET value='chobakk/teb-yar-release' WHERE key='update_repo' AND value='chobakk/teb-yar' AND NOT EXISTS(SELECT 1 FROM system_settings WHERE key='update_token' AND value<>'')")
		return err
	},
	func(tx *Tx) error { // what a branch prints in place of the shop's own, and the keys of other programs
		_, err := tx.Exec(`
ALTER TABLE branches ADD COLUMN shop_name TEXT NOT NULL DEFAULT '';
ALTER TABLE branches ADD COLUMN economic_code TEXT NOT NULL DEFAULT '';
ALTER TABLE branches ADD COLUMN logo_attachment_id INTEGER REFERENCES attachments(id) ON DELETE SET NULL;
ALTER TABLE branches ADD COLUMN print_footer TEXT NOT NULL DEFAULT '';
CREATE TABLE api_keys (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL UNIQUE, key_hash TEXT NOT NULL UNIQUE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL, last_used_at TEXT NOT NULL DEFAULT '');`)
		return err
	},
	func(tx *Tx) error { // discount rules, and on each sold line whether its discount was automatic and which rule gave it
		_, err := tx.Exec(discountRules)
		return err
	},
	func(tx *Tx) error { // the source repository is public now and holds the releases
		_, err := tx.Exec("UPDATE system_settings SET value='chobakk/teb-yar' WHERE key='update_repo' AND value='chobakk/teb-yar-release'")
		return err
	},
}

// The journal indexes carry the amounts, so balances are added up from the index alone.
const indexesV2 = `
DROP INDEX journal_date;
CREATE INDEX journal_date ON journal_entries(entry_date, number);
CREATE INDEX journal_reversed_by ON journal_entries(reversed_by) WHERE reversed_by IS NOT NULL;
DROP INDEX journal_lines_entry;
CREATE INDEX journal_lines_entry ON journal_lines(entry_id, account_id, debit, credit);
DROP INDEX journal_lines_account;
CREATE INDEX journal_lines_account ON journal_lines(account_id, entry_id, debit, credit);
DROP INDEX journal_lines_party;
CREATE INDEX journal_lines_party ON journal_lines(party_type, party_id, account_id, entry_id, debit, credit);
DROP INDEX allocations_doc;
CREATE INDEX allocations_doc ON allocations(doc_type, doc_id, amount);
CREATE INDEX products_category ON products(category_id);
CREATE INDEX products_brand ON products(brand_id);
CREATE INDEX sales_returns_sale ON sales_returns(sale_id);
CREATE INDEX sales_returns_date ON sales_returns(doc_date);
CREATE INDEX sales_return_items_return ON sales_return_items(return_id);
CREATE INDEX sales_return_items_item ON sales_return_items(sale_item_id);
CREATE INDEX sales_return_items_product ON sales_return_items(product_id);
CREATE INDEX purchase_returns_purchase ON purchase_returns(purchase_id);
CREATE INDEX purchase_return_items_return ON purchase_return_items(return_id);
CREATE INDEX purchase_return_items_item ON purchase_return_items(purchase_item_id);
CREATE INDEX purchase_order_items_order ON purchase_order_items(order_id);
CREATE INDEX purchase_order_items_product ON purchase_order_items(product_id);
CREATE INDEX installments_customer ON installments(customer_id);
CREATE INDEX installments_due ON installments(status, due_date);
CREATE INDEX installment_payments_installment ON installment_payments(installment_id);
CREATE INDEX installment_payments_receipt ON installment_payments(receipt_id);
CREATE INDEX loyalty_points_customer ON loyalty_points(customer_id);
CREATE INDEX loyalty_points_source ON loyalty_points(source_type, source_id);
CREATE INDEX receipts_date ON receipts(doc_date);
CREATE INDEX receipts_check ON receipts(check_id) WHERE check_id IS NOT NULL;
CREATE INDEX payments_check ON payments(check_id) WHERE check_id IS NOT NULL;
CREATE INDEX checks_party ON checks(party_type, party_id);
CREATE INDEX check_events_check ON check_events(check_id);
CREATE INDEX stock_document_items_document ON stock_document_items(document_id);
CREATE INDEX transfer_items_transfer ON transfer_items(transfer_id);
CREATE INDEX stock_consumptions_layer ON stock_consumptions(layer_id);
`

// A rule covers one product, one brand, one category with its sub-categories, or everything when all three are NULL.
const discountRules = `
CREATE TABLE discount_rules (
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN('percent','amount','free')),
  discount_rate INTEGER NOT NULL DEFAULT 0, amount INTEGER NOT NULL DEFAULT 0,             -- percent: basis points; amount: rial off each base unit
  buy_qty INTEGER NOT NULL DEFAULT 0, free_qty INTEGER NOT NULL DEFAULT 0,                 -- free: base thousandths paid and given free
  category_id INTEGER REFERENCES product_categories(id), brand_id INTEGER REFERENCES brands(id), product_id INTEGER REFERENCES products(id),
  group_id INTEGER REFERENCES customer_groups(id), from_date TEXT NOT NULL DEFAULT '', to_date TEXT NOT NULL DEFAULT '', -- both days included
  min_qty INTEGER NOT NULL DEFAULT 0, active INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
ALTER TABLE sale_items ADD COLUMN discount_auto INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sale_items ADD COLUMN discount_rule_id INTEGER REFERENCES discount_rules(id);
CREATE INDEX sale_items_discount_rule ON sale_items(discount_rule_id) WHERE discount_rule_id IS NOT NULL;
`

const appID = 0x54594231 // "TYB1", marks the file as a Teb Yar database

type App struct {
	Path    string
	Version string
	Now     func() time.Time
	// BeforeMigrate is called with the database file still in its old version.
	BeforeMigrate func(path string) error
	// OpenDrawer opens the cash drawer on a receipt printer; nil where that is not possible.
	OpenDrawer func(printer string) error
	// OnPanic is told about a fault in the program itself, inside the transaction of the request; nil when nobody listens.
	OnPanic func(where string, p any, stack []byte)

	mu     sync.RWMutex // write-locked while the database file is replaced
	db     *sql.DB
	routes *router
}

// Open opens or creates the database file and brings its schema up to date.
func Open(path string) (*App, error) {
	return OpenWith(path, nil)
}

func OpenWith(path string, beforeMigrate func(string) error) (*App, error) {
	a := &App{Path: path, Now: time.Now, BeforeMigrate: beforeMigrate, Version: "dev"}
	a.routes = newRouter(a)
	os.Remove(path + restoreSuffix) // left behind when the power failed during a restore
	if err := a.connect(); err != nil {
		return nil, err
	}
	registerBaseRoutes(a)
	return a, nil
}

func openFile(path string) (*sql.DB, error) {
	// Rollback journal, not WAL: no -wal/-shm files stay beside the database.
	db, err := sqlOpen(path, "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(DELETE)&_pragma=synchronous(FULL)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, db.Ping()
}

func (a *App) connect() error {
	db, err := openFile(a.Path)
	if err != nil {
		if m := fileTrouble(err); m != "" {
			err = Errf("%s", m)
		}
		return fmt.Errorf("باز کردن فایل اطلاعات ممکن نشد: %w", err)
	}
	var v, id, tables int
	err = db.QueryRow("SELECT (SELECT user_version FROM pragma_user_version), (SELECT application_id FROM pragma_application_id), (SELECT COUNT(*) FROM sqlite_master)").Scan(&v, &id, &tables)
	switch {
	case err != nil:
	case tables > 0 && id != appID:
		err = Errf("این فایل، فایل اطلاعات طب یار نیست.")
	case v > len(migrations):
		err = Errf("این فایل اطلاعات با نسخهٔ جدیدتری از برنامه ساخته شده است. اول برنامه را به‌روزرسانی کنید.")
	case v < len(migrations) && tables > 0 && a.BeforeMigrate != nil:
		err = a.BeforeMigrate(a.Path)
	}
	for ; err == nil && v < len(migrations); v++ {
		err = withTx(db, func(tx *Tx) error {
			if err := migrations[v](tx); err != nil {
				return err
			}
			_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d; PRAGMA application_id = %d", v+1, appID))
			return err
		})
	}
	if err == nil {
		err = withTx(db, syncPermissions)
	}
	if err != nil {
		db.Close()
		if m := fileTrouble(err); m != "" {
			return Errf("%s", m)
		}
		return err
	}
	a.db = db
	return nil
}

func (a *App) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.db == nil {
		return nil
	}
	err := a.db.Close()
	a.db = nil
	return err
}

func withTx(db *sql.DB, fn func(*Tx) error) error {
	stx, err := db.Begin()
	if err != nil {
		return err
	}
	defer stx.Rollback()
	if err := fn(&Tx{stx}); err != nil {
		return err
	}
	return stx.Commit()
}

// Do runs fn in one write transaction as the given user (0 = the program itself).
// Never call it from inside a request handler: there is a single connection, so it would wait forever.
func (a *App) Do(userID int64, fn func(c *Ctx) error) error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.db == nil {
		return Errf("فایل اطلاعات باز نیست.")
	}
	return withTx(a.db, func(tx *Tx) error {
		c := &Ctx{App: a, Tx: tx, Now: a.Now()}
		if userID != 0 {
			u, err := loadUser(tx, userID)
			if err != nil {
				return err
			}
			c.User = u
		}
		return fn(c)
	})
}

// Log stores a technical message (never secrets) for the system log page.
func (a *App) Log(level, source, msg string) {
	_ = a.Do(0, func(c *Ctx) error {
		_, err := c.Tx.Exec("INSERT INTO system_logs(at,level,source,message) VALUES(?,?,?,?)", c.Stamp(), level, source, msg)
		return err
	})
}

type BackupInfo struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// BackupTo writes a consistent copy of the database to path (which must not exist) and verifies it.
func (a *App) BackupTo(path string) (BackupInfo, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	info := BackupInfo{Path: path}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return info, Errf("پوشهٔ پشتیبان ساخته نشد: %v", err)
	}
	if _, err := os.Stat(path); err == nil {
		return info, Errf("فایلی با این نام از قبل وجود دارد.")
	}
	tmp := path + ".tmp"
	os.Remove(tmp)
	defer os.Remove(tmp)
	if _, err := a.db.Exec("VACUUM INTO ?", tmp); err != nil {
		return info, fmt.Errorf("backup: %w", err)
	}
	if err := VerifyFile(tmp); err != nil {
		return info, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return info, err
	}
	var err error
	info.Size, info.SHA256, err = HashFile(path)
	return info, err
}

func HashFile(path string) (int64, string, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, "", err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return n, hex.EncodeToString(h.Sum(nil)), err
}

// VerifyFile checks that path is an intact Teb Yar database of a version this program can open.
func VerifyFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		return Errf("فایل پشتیبان پیدا نشد.")
	}
	db, err := sqlOpen(path, "?_pragma=query_only(1)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var id, v int
	if err := db.QueryRow("SELECT (SELECT application_id FROM pragma_application_id), (SELECT user_version FROM pragma_user_version)").Scan(&id, &v); err != nil || id != appID {
		return Errf("این فایل، پشتیبان سالم طب یار نیست.")
	}
	if v > len(migrations) {
		return Errf("این پشتیبان با نسخهٔ جدیدتری از برنامه ساخته شده است.")
	}
	var res string
	if err := db.QueryRow("PRAGMA integrity_check(1)").Scan(&res); err != nil || res != "ok" {
		return Errf("فایل پشتیبان خراب است.")
	}
	var fk int
	if err := db.QueryRow("SELECT COUNT(*) FROM pragma_foreign_key_check").Scan(&fk); err != nil || fk > 0 {
		return Errf("ارتباط اطلاعات در فایل پشتیبان ناقص است.")
	}
	return nil
}

// RestoreFrom replaces the live database with a verified backup. The current file is first kept at safetyCopy.
// On any failure the current database stays in use.
func (a *App) RestoreFrom(src, safetyCopy string) error {
	if err := VerifyFile(src); err != nil {
		return err
	}
	a.mu.Lock() // before the safety copy, so that no sale is saved between the copy and the exchange
	defer a.mu.Unlock()
	incoming := a.Path + restoreSuffix
	defer os.Remove(incoming)
	if err := copyFile(src, incoming); err != nil {
		return err
	}
	if err := a.db.Close(); err != nil {
		return err
	}
	// A plain copy also works when the current file is damaged, which is when a restore is needed most.
	tmp := safetyCopy + ".tmp"
	defer os.Remove(tmp)
	err := os.MkdirAll(filepath.Dir(safetyCopy), 0o755)
	if err == nil {
		err = copyFile(a.Path, tmp)
	}
	if err == nil {
		err = os.Rename(tmp, safetyCopy)
	}
	if err != nil {
		return fmt.Errorf("از اطلاعات فعلی پشتیبان گرفته نشد: %w", errors.Join(err, a.connect()))
	}
	// One rename replaces the file: whenever the power fails, a complete database is in place.
	if err := os.Rename(incoming, a.Path); err != nil {
		return errors2(err, a.connect())
	}
	if err := a.connect(); err != nil {
		if back := copyFile(safetyCopy, incoming); back != nil {
			return errors2(err, back)
		}
		return errors2(err, os.Rename(incoming, a.Path), a.connect())
	}
	return nil
}

// restoreSuffix names the short-lived copy beside the database during a restore.
const restoreSuffix = ".restore"

func errors2(errs ...error) error {
	var msgs []string
	for _, e := range errs {
		if e != nil {
			msgs = append(msgs, e.Error())
		}
	}
	return Errf("بازیابی انجام نشد: %s", strings.Join(msgs, " / "))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// ---- query helpers ----

// M is one row or JSON object.
type M = map[string]any

type Tx struct{ *sql.Tx }

// Rows returns every row as a map keyed by column name. Never nil, so it encodes as [].
func (t *Tx) Rows(q string, args ...any) ([]M, error) {
	rs, err := t.QueryContext(context.Background(), q, args...)
	if err != nil {
		return nil, fmt.Errorf("%w in %s", err, q)
	}
	defer rs.Close()
	cols, err := rs.Columns()
	if err != nil {
		return nil, err
	}
	out := []M{}
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		m := make(M, len(cols))
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				m[c] = string(b)
			} else {
				m[c] = vals[i]
			}
		}
		out = append(out, m)
	}
	return out, rs.Err()
}

// Row returns the first row, or ErrNotFound.
func (t *Tx) Row(q string, args ...any) (M, error) {
	rows, err := t.Rows(q, args...)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0], nil
}

// Int returns a single integer; no row or NULL gives 0.
func (t *Tx) Int(q string, args ...any) (int64, error) {
	var n sql.NullInt64
	err := t.QueryRow(q, args...).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("%w in %s", err, q)
	}
	return n.Int64, nil
}

// Str returns a single text; no row or NULL gives "".
func (t *Tx) Str(q string, args ...any) (string, error) {
	var s sql.NullString
	err := t.QueryRow(q, args...).Scan(&s)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w in %s", err, q)
	}
	return s.String, nil
}

func sortedKeys(m M) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// Insert adds a row. Column names come from code, never from user input.
func (t *Tx) Insert(table string, m M) (int64, error) {
	ks := sortedKeys(m)
	args := make([]any, len(ks))
	for i, k := range ks {
		args[i] = m[k]
	}
	r, err := t.Exec("INSERT INTO "+table+"("+strings.Join(ks, ",")+") VALUES(?"+strings.Repeat(",?", len(ks)-1)+")", args...)
	if err != nil {
		return 0, fmt.Errorf("insert %s: %w", table, err)
	}
	return r.LastInsertId()
}

// Update changes the row with this id; ErrNotFound when it does not exist.
func (t *Tx) Update(table string, id int64, m M) error {
	ks := sortedKeys(m)
	args := make([]any, 0, len(ks)+1)
	for _, k := range ks {
		args = append(args, m[k])
	}
	r, err := t.Exec("UPDATE "+table+" SET "+strings.Join(ks, "=?,")+"=? WHERE id=?", append(args, id)...)
	if err != nil {
		return fmt.Errorf("update %s: %w", table, err)
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func toJSON(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}
