// Package scenario_test drives the whole program over its HTTP API: random trade, then every figure is worked out again
// from the bare documents and compared with what the screens show.
package scenario_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
	"tebyar/internal/modules"
)

type M = core.M

type world struct {
	t     *testing.T
	a     *core.App
	h     http.Handler
	token string
	r     *rand.Rand
	log   []string       // what was done, for the report of a failure
	ok    map[string]int // successful steps per kind
	no    map[string]int
	why   map[string]string // last refusal per kind
	seq   int
	late  bool // documents of a closed period were changed: their months keep the old figures
}

const (
	service = 6 // product ids: 1..4 plain, 5 with batches, 6 a service
	boxes   = 6 // unit id of the second unit of product 1
)

func newWorld(t *testing.T, seed uint64, settings M) *world {
	a := coretest.New(t)
	modules.RegisterAll(a)
	w := &world{t: t, a: a, h: a.Server(http.NotFoundHandler()), r: rand.New(rand.NewPCG(seed, 7)), ok: map[string]int{}, no: map[string]int{}, why: map[string]string{}}
	coretest.Must(t, a, func(c *core.Ctx) error {
		for k, v := range settings {
			if err := c.SetSetting(k, v.(string)); err != nil {
				return err
			}
		}
		for i, p := range []struct{ buy, sell int64 }{{123_457, 199_990}, {1_000_000, 1_450_000}, {77, 133}, {9_999_990, 12_345_670}, {345_670, 500_000}, {0, 250_000}} {
			x := M{}
			if i+1 == 5 {
				x["track_expiry"] = 1
			}
			if i+1 == service {
				x["is_service"] = 1
			}
			if _, err := c.AddProduct(fmt.Sprint(i+1), fmt.Sprintf("کالای %d", i+1), p.buy, p.sell, x); err != nil {
				return err
			}
		}
		if _, err := c.Tx.Exec("INSERT OR IGNORE INTO units(id,name) VALUES(?, 'کارتن آزمون')", boxes); err != nil {
			return err
		}
		if _, err := c.Tx.Insert("product_units", M{"product_id": 1, "unit_id": boxes, "factor": 12_000}); err != nil {
			return err
		}
		for i := range 3 {
			for _, k := range []string{"customer", "supplier"} {
				if _, err := c.AddParty(k, fmt.Sprintf("%s %d", k, i+1)); err != nil {
					return err
				}
			}
		}
		for _, p := range [][2]string{{"2026-03-21", "2026-09-22"}, {"2026-09-23", "2027-03-20"}} { // the first half year can be closed
			if _, err := c.Tx.Insert("fiscal_periods", M{"name": p[0], "start_date": p[0], "end_date": p[1]}); err != nil {
				return err
			}
		}
		b, err := c.Tx.Insert("branches", M{"name": "شعبهٔ دو"})
		if err != nil {
			return err
		}
		if _, err := c.Tx.Insert("warehouses", M{"name": "انبار دو", "branch_id": 1}); err != nil {
			return err
		}
		_, err = c.Tx.Insert("warehouses", M{"name": "انبار شعبه", "branch_id": b})
		return err
	})
	var out struct{ Token string }
	if code, body := w.call("POST", "/api/login", M{"username": "admin", "password": "secret1"}); code != 200 {
		t.Fatal(body)
	} else if json.Unmarshal([]byte(body), &out); out.Token == "" {
		t.Fatal(body)
	}
	w.token = out.Token
	w.must("POST", "/api/funds", M{"fund_type": "bank", "name": "بانک یک", "has_pos": true, "opening_amount": 50_000_000_000, "opening_date": day(-270)})
	w.must("POST", "/api/funds", M{"fund_type": "bank", "name": "بانک دو", "opening_amount": 0})
	w.must("POST", "/api/funds", M{"fund_type": "cashbox", "name": "صندوق دو", "opening_amount": 20_000_000_000, "opening_date": day(-270), "opening_account": "capital"})
	w.must("PUT", "/api/funds/cashbox/1", M{"name": "صندوق یک", "opening_amount": 30_000_000_000, "opening_date": day(-270)})
	return w
}

var today = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

func day(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }

// call sends one request. The program itself may never fail, whatever is asked.
func (w *world) call(method, path string, body any) (int, string) {
	w.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(b))
	r.Header.Set("X-Token", w.token)
	rec := httptest.NewRecorder()
	w.h.ServeHTTP(rec, r)
	if rec.Code >= 500 {
		w.fail("%s %s %s: %d %s", method, path, b, rec.Code, rec.Body.String())
	}
	if method != "GET" {
		w.log = append(w.log, fmt.Sprintf("%s %s %s -> %d %s", method, path, b, rec.Code, rec.Body.String()))
	}
	return rec.Code, rec.Body.String()
}

func (w *world) fail(format string, args ...any) {
	w.t.Helper()
	for _, l := range w.log[max(0, len(w.log)-6):] {
		w.t.Log(l)
	}
	w.t.Fatalf(format, args...)
}

func (w *world) must(method, path string, body any) M {
	w.t.Helper()
	code, text := w.call(method, path, body)
	if code != 200 {
		w.fail("%s %s: %d %s", method, path, code, text)
	}
	return parse(text)
}

func (w *world) get(path string) M { w.t.Helper(); return w.must("GET", path, nil) }

// refused makes sure a request is turned down and changes nothing.
func (w *world) refused(method, path string, body any) string {
	w.t.Helper()
	code, text := w.call(method, path, body)
	if code < 400 {
		w.fail("%s %s was accepted: %s", method, path, text)
	}
	return text
}

// parse decodes an answer with every whole number as int64, as core.I expects.
func parse(text string) M {
	d := json.NewDecoder(bytes.NewReader([]byte(text)))
	d.UseNumber()
	var v any
	d.Decode(&v)
	m, ok := fix(v).(M)
	if !ok {
		m = M{"rows": fix(v)}
	}
	return m
}

func fix(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := M{}
		for k, y := range x {
			m[k] = fix(y)
		}
		return m
	case []any:
		for i := range x {
			x[i] = fix(x[i])
		}
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return n
		}
		f, _ := x.Float64()
		return f
	}
	return v
}

func rows(m M, key string) []M {
	list, _ := m[key].([]any)
	out := make([]M, len(list))
	for i, x := range list {
		out[i] = x.(M)
	}
	return out
}

func add(rs []M, key string) (n int64) {
	for _, r := range rs {
		n += core.I(r, key)
	}
	return
}

// sql reads the bare tables.
func (w *world) sql(q string, args ...any) (out []M) {
	w.t.Helper()
	if err := w.a.Do(1, func(c *core.Ctx) (err error) { out, err = c.Tx.Rows(q, args...); return }); err != nil {
		w.t.Fatal(q, err)
	}
	return
}

func (w *world) one(q string, args ...any) int64 {
	w.t.Helper()
	for _, r := range w.sql(q, args...) {
		for k := range r {
			return core.I(r, k)
		}
	}
	return 0
}

// books runs the program's own check after a step.
func (w *world) books() {
	w.t.Helper()
	if err := w.a.Do(1, func(c *core.Ctx) error { return c.CheckBooks() }); err != nil {
		w.fail("%v", err)
	}
}

func (w *world) same(what string, got, want int64) {
	w.t.Helper()
	if got != want {
		w.fail("%s: %d, worked out from the documents %d (difference %d)", what, got, want, got-want)
	}
}
