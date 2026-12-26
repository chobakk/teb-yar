package modules

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// byKey is a request of another program: it knows the key and has never signed in.
func byKey(h http.Handler, key, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, strings.NewReader(body))
	r.Header.Set("X-Api-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestAPIKeys(t *testing.T) {
	a := coretest.New(t)
	RegisterAll(a)
	h := a.Server(http.NotFoundHandler())
	branch := int64(2)
	coretest.Must(t, a, func(c *core.Ctx) error {
		_, err := c.Tx.Exec("INSERT INTO branches(id,name) VALUES(2,'شعبهٔ دو'); INSERT INTO roles(key,name) VALUES('usersonly','فقط کاربران'); INSERT INTO role_permissions SELECT id,'users.manage' FROM roles WHERE key='usersonly'")
		return err
	})
	addUser(t, a, "seller", &branch)
	addUser(t, a, "usersonly", nil)
	admin := coretest.Login(t, a, "admin", "secret1")
	id := func(username string) (n int64) {
		coretest.Must(t, a, func(c *core.Ctx) (err error) {
			n, err = c.Tx.Int("SELECT id FROM users WHERE username=?", username)
			return err
		})
		return n
	}
	var made []string
	create := func(by *coretest.Client, name string, user int64) string {
		var out struct{ Key string }
		by.Do("POST", "/api/api-keys", core.M{"name": name, "user_id": user}, 200, &out)
		if len(out.Key) != 64 {
			t.Fatalf("key %q", out.Key)
		}
		made = append(made, out.Key)
		return out.Key
	}
	expect := func(code int, key, method, path, body string) string {
		t.Helper()
		w := byKey(h, key, method, path, body)
		if w.Code != code {
			t.Fatalf("%s %s: %d, want %d: %s", method, path, w.Code, code, w.Body)
		}
		return w.Body.String()
	}

	admin.RequestID = "one" // the answer of a request with an id is normally stored
	full := create(admin, "نرم‌افزار سایت", 1)
	admin.RequestID = ""
	admin.Do("POST", "/api/api-keys", core.M{"name": "نرم‌افزار  سایت", "user_id": 1}, 400, nil)
	admin.Do("POST", "/api/api-keys", core.M{"name": " ", "user_id": 1}, 400, nil)
	admin.Do("POST", "/api/api-keys", core.M{"name": "بی‌کاربر", "user_id": 99}, 400, nil)

	// The rights and the branch are those of the user, also when the first password was never changed.
	seller := create(admin, "صندوق دوم", id("u-seller"))
	coretest.Must(t, a, func(c *core.Ctx) error {
		return c.Tx.Update("users", id0(c, "u-seller"), core.M{"must_change_password": 1})
	})
	expect(200, seller, "GET", "/api/sales", "")
	expect(403, seller, "GET", "/api/journal", "")
	if s := expect(200, seller, "GET", "/api/lookups/branches", ""); strings.Contains(s, `"id":1`) || !strings.Contains(s, `"id":2`) {
		t.Error("the key sees another branch:", s)
	}
	expect(401, "", "GET", "/api/sales", "")
	expect(401, strings.Repeat("0", 64), "GET", "/api/sales", "")

	// Accounts, the database file and the program are closed even to the key of an administrator.
	closed := 0
	for _, r := range a.Routes() {
		m, path, _ := strings.Cut(r.Pattern, " ")
		for _, p := range strings.Fields("/api/users /api/roles /api/sessions /api/api-keys /api/me/password /api/logout /api/backup /api/update") {
			if path == p || strings.HasPrefix(path, p+"/") {
				closed++
				expect(403, full, m, strings.Replace(path, "{id}", "1", 1), `{"old":"secret1","new":"secret9","username":"x"}`)
			}
		}
	}
	if closed < 25 {
		t.Errorf("only %d closed addresses were tried", closed)
	}

	// Nobody gives out rights they lack.
	limited := coretest.Login(t, a, "u-usersonly", "secret1")
	limited.Do("POST", "/api/api-keys", core.M{"name": "بیشتر", "user_id": 1}, 400, nil)
	create(limited, "خودم", id("u-usersonly"))
	var keys []core.M
	list := admin.Do("GET", "/api/api-keys", nil, 200, &keys)
	if len(keys) != 3 {
		t.Fatal(list)
	}
	path := func(name string) string {
		for _, k := range keys {
			if k["name"] == name {
				return fmt.Sprintf("/api/api-keys/%v", k["id"])
			}
		}
		t.Fatal("no key ", name)
		return ""
	}
	limited.Do("DELETE", path("نرم‌افزار سایت"), nil, 400, nil)

	// The history names the key.
	expect(200, full, "POST", "/api/customers", `{"name":"مشتری سایت"}`)
	coretest.Must(t, a, func(c *core.Ctx) error {
		r, err := c.Tx.Row("SELECT username,summary FROM audit_logs ORDER BY id DESC LIMIT 1")
		if r["username"] != "admin" || !strings.Contains(core.S(r, "summary"), "(با کلید «نرم‌افزار سایت»)") {
			t.Error(r)
		}
		return err
	})

	// Keys outlive a session, and the last use is kept for reads too, also for those without a transaction.
	for _, p := range []string{"/api/sales", "/api/notifications"} {
		now := a.Now().Add(40 * 24 * time.Hour)
		a.Now = func() time.Time { return now }
		expect(200, full, "GET", p, "")
		coretest.Must(t, a, func(c *core.Ctx) error {
			last, err := c.Tx.Str("SELECT last_used_at FROM api_keys WHERE name='نرم‌افزار سایت'")
			if last != c.Stamp() {
				t.Errorf("last use after %s: %s", p, last)
			}
			return err
		})
	}

	// The key opens nothing for another computer or a web page.
	for k, v := range map[string]string{"Host": "example.com", "Origin": "http://example.com"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1/api/sales", nil)
		r.Header.Set("X-Api-Key", full)
		if r.Header.Set(k, v); k == "Host" {
			r.Host = v
		}
		w := httptest.NewRecorder()
		if h.ServeHTTP(w, r); w.Code != 403 {
			t.Errorf("%s %s: %d", k, v, w.Code)
		}
	}

	active := func(on bool) {
		admin = coretest.Login(t, a, "admin", "secret1")
		admin.Do("PUT", fmt.Sprintf("/api/users/%d", id("u-seller")), core.M{"username": "u-seller", "full_name": "فروشنده", "branch_id": 2, "role_ids": []int64{4}, "active": on}, 200, nil)
	}
	active(false)
	expect(401, seller, "GET", "/api/sales", "")
	admin.Do("POST", "/api/api-keys", core.M{"name": "غیرفعال", "user_id": id("u-seller")}, 400, nil)
	active(true)
	expect(200, seller, "GET", "/api/sales", "")
	admin.Do("DELETE", path("صندوق دوم"), nil, 200, nil)
	expect(401, seller, "GET", "/api/sales", "")

	// No key is anywhere in the database file: history, stored answers, logs, or the table of the keys itself.
	b, err := os.ReadFile(a.Path)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range made {
		if strings.Contains(string(b), k) || strings.Contains(list, k) {
			t.Error("a key is stored or listed")
		}
	}
	if !json.Valid([]byte(list)) || strings.Contains(list, "hash") {
		t.Error(list)
	}
}

func id0(c *core.Ctx, username string) int64 {
	n, _ := c.Tx.Int("SELECT id FROM users WHERE username=?", username)
	return n
}
