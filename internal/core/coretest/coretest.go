// Package coretest holds the helpers shared by all module tests.
package coretest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"tebyar/internal/core"
)

// New opens a fresh database in a temp dir. "Now" is fixed at 2026-12-26 10:00 (5 دی 1405) and can be changed.
// The admin user (id 1, "admin"/"secret1") exists. Register your module on the result.
func New(t testing.TB) *core.App {
	t.Helper()
	core.HashIterations = 1000
	a, err := core.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	a.Now = func() time.Time { return time.Date(2026, 12, 26, 10, 0, 0, 0, time.Local) }
	t.Cleanup(func() { a.Close() })
	Must(t, a, func(c *core.Ctx) error {
		_, err := c.CreateUser("admin", "مدیر آزمون", "secret1", nil, []int64{1})
		return err
	})
	return a
}

// Must runs fn in a transaction as the admin user and fails the test on error.
func Must(t testing.TB, a *core.App, fn func(c *core.Ctx) error) {
	t.Helper()
	uid := int64(1)
	a.Do(0, func(c *core.Ctx) error { n, _ := c.Tx.Int("SELECT COUNT(*) FROM users"); uid = min(n, 1); return nil })
	if err := a.Do(uid, fn); err != nil {
		t.Fatal(err)
	}
}

// Login returns a client that calls the API over HTTP as this user.
func Login(t testing.TB, a *core.App, username, password string) *Client {
	t.Helper()
	tc := &Client{t: t, h: a.Server(http.NotFoundHandler())}
	var out struct{ Token string }
	tc.Do("POST", "/api/login", core.M{"username": username, "password": password}, 200, &out)
	tc.Token = out.Token
	return tc
}

type Client struct {
	t     testing.TB
	h     http.Handler
	Token string
	// RequestID is sent as X-Request-Id when set.
	RequestID string
}

// Do sends a request, checks the status and decodes the answer into out (may be nil). Returns the raw body.
func (tc *Client) Do(method, path string, body any, wantStatus int, out any) string {
	tc.t.Helper()
	b, _ := json.Marshal(body)
	r := httptest.NewRequest(method, "http://127.0.0.1"+path, bytes.NewReader(b))
	r.Header.Set("X-Token", tc.Token)
	if tc.RequestID != "" {
		r.Header.Set("X-Request-Id", tc.RequestID)
	}
	w := httptest.NewRecorder()
	tc.h.ServeHTTP(w, r)
	if w.Code != wantStatus {
		tc.t.Fatalf("%s %s: status %d, want %d: %s", method, path, w.Code, wantStatus, w.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			tc.t.Fatalf("%s %s: %v: %s", method, path, err, w.Body.String())
		}
	}
	return w.Body.String()
}
