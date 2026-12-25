package core_test

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

func products(t *testing.T, a *core.App) (n int64) {
	coretest.Must(t, a, func(c *core.Ctx) (err error) { n, err = c.Tx.Int("SELECT COUNT(*) FROM products"); return })
	return n
}

func TestRestoreRefusesAndRecovers(t *testing.T) {
	a := coretest.New(t)
	dir := t.TempDir()
	add := func(code string) {
		coretest.Must(t, a, func(c *core.Ctx) error { _, err := c.AddProduct(code, "کالا"+code, 1, 2, nil); return err })
	}
	add("1")
	good := filepath.Join(dir, "good.db")
	if _, err := a.BackupTo(good); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(good)
	changed := func(name, q string) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o600)
		db, _ := sql.Open("sqlite", p)
		defer db.Close()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
		return p
	}
	raw := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		os.WriteFile(p, b, 0o600)
		return p
	}
	holed := append([]byte{}, b...)
	for i := len(holed) / 3; i < len(holed)/3+20000; i++ {
		holed[i] = 0x5a
	}
	add("2")
	for name, p := range map[string]string{
		"another program's database":    changed("foreign.db", "PRAGMA application_id=5"),
		"a newer version":               changed("newer.db", "PRAGMA user_version=999"),
		"a database that will not open": changed("broken.db", "DROP TABLE role_permissions"),
		"half a file":                   raw("half.db", b[:len(b)/2]),
		"a damaged file":                raw("holed.db", holed),
		"text":                          raw("text.db", []byte("سلام")),
		"nothing":                       raw("empty.db", nil),
	} {
		if err := a.RestoreFrom(p, filepath.Join(dir, "safe-"+filepath.Base(p))); err == nil {
			t.Errorf("%s was restored", name)
		}
		if n := products(t, a); n != 2 {
			t.Fatalf("after refusing %s there are %d products", name, n)
		}
	}
	add("3") // the work goes on

	// A restore is needed most when the current file is damaged.
	var page int64
	coretest.Must(t, a, func(c *core.Ctx) (err error) {
		page, err = c.Tx.Int("SELECT rootpage FROM sqlite_schema WHERE name='price_history'")
		return
	})
	f, err := os.OpenFile(a.Path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteAt([]byte(strings.Repeat("Z", 4096)), (page-1)*4096)
	f.Close()
	if err := a.RestoreFrom(good, filepath.Join(dir, "safe.db")); err != nil {
		t.Fatal(err)
	}
	if n := products(t, a); n != 1 {
		t.Errorf("after the restore %d products", n)
	}
	if st, err := os.Stat(filepath.Join(dir, "safe.db")); err != nil || st.Size() == 0 {
		t.Error("the damaged file was not kept")
	}
	if files, _ := filepath.Glob(a.Path + "*"); len(files) != 1 {
		t.Errorf("extra files beside the database: %v", files)
	}
}

func TestStartRemovesHalfRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	os.WriteFile(path+".restore", []byte("x"), 0o600)
	a, err := core.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if files, _ := filepath.Glob(path + "*"); len(files) != 1 {
		t.Errorf("files: %v", files)
	}
}

// A computer whose clock was wrong (an empty BIOS battery) and is then corrected must neither lock people out nor keep them signed in for ever.
func TestClockSetBack(t *testing.T) {
	a := coretest.New(t)
	real := a.Now()
	at := func(d time.Duration) { a.Now = func() time.Time { return real.Add(d) } }
	at(1000 * 24 * time.Hour)
	admin := coretest.Login(t, a, "admin", "secret1")
	coretest.Must(t, a, func(c *core.Ctx) error { _, err := c.AddUser("ali", "seller", nil); return err })
	for range 5 {
		admin.Do("POST", "/api/login", core.M{"username": "ali", "password": "nope"}, 400, nil)
	}
	if s := admin.Do("POST", "/api/login", core.M{"username": "ali", "password": "secret1"}, 400, nil); !strings.Contains(s, "بسته") {
		t.Error("not locked")
	}
	at(0)
	admin.Do("POST", "/api/login", core.M{"username": "ali", "password": "secret1"}, 200, nil)
	admin.Do("GET", "/api/me", nil, 200, nil)
	at(8 * 24 * time.Hour)
	admin.Do("GET", "/api/me", nil, 401, nil)
}

func TestFullDiskIsExplained(t *testing.T) {
	a := coretest.New(t)
	c := coretest.Login(t, a, "admin", "secret1")
	coretest.Must(t, a, func(c *core.Ctx) error {
		_, err := c.Tx.Exec("CREATE TABLE filler(x)")
		return err
	})
	a.Handle("POST /api/test/fill", "", func(c *core.Ctx) (any, error) {
		if _, err := c.Tx.Exec("PRAGMA max_page_count=1"); err != nil { // SQLite then behaves as on a full disk
			return nil, err
		}
		_, err := c.Tx.Exec("INSERT INTO filler VALUES(zeroblob(5000000))")
		return nil, err
	})
	if s := c.Do("POST", "/api/test/fill", nil, 500, nil); !strings.Contains(s, "دیسک پر است") {
		t.Error(s)
	}
}
