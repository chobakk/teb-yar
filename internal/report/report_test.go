package report

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/core/coretest"
)

// developer is a stand-in for the manager's database.
type developer struct {
	got   []map[string]any
	reply string
}

func setup(t *testing.T, reply string) (*developer, *service, *coretest.Client) {
	t.Helper()
	d := &developer{reply: reply}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if r.Method != "POST" || r.Header.Get("apikey") != "k" || r.Header.Get("Authorization") != "" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Errorf("bad request %s %v", r.Method, r.Header)
		}
		if d.reply == "" {
			w.WriteHeader(500)
			return
		}
		if d.reply == "400" {
			w.WriteHeader(400)
			return
		}
		d.got = append(d.got, body)
		w.Write([]byte(d.reply))
	}))
	wasAddress, wasKey := address, apiKey
	address, apiKey = srv.URL, "k"
	a := coretest.New(t)
	a.Version = "1.3.0"
	Register(a)
	t.Cleanup(func() { srv.Close(); address, apiKey = wasAddress, wasKey })
	return d, current, coretest.Login(t, a, "admin", "secret1")
}

func TestDeviceID(t *testing.T) { // the examples of the contract
	if id := deviceID("windows", "4c4c4544-0042-3510-8056-b4c04f4d3132"); id != "51b9b45bad1766ecfda704a6d084377a580f02fc1daf128109fff6f26271592c" {
		t.Error(id)
	}
	if id := deviceID("android", "9774d56d682e549c"); id != "ab3bab36fedf3e99585057a189e0421cc0725530d45b9f6a5128e2764453f1e5" {
		t.Error(id)
	}
}

func TestSilentWithoutAddress(t *testing.T) {
	was := address
	address = ""
	t.Cleanup(func() { address = was })
	a := coretest.New(t)
	a.Version = "1.3.0"
	Register(a)
	dir := t.TempDir()
	Start(dir)
	var st struct{ Enabled bool }
	coretest.Login(t, a, "admin", "secret1").Do("GET", "/api/developer", nil, 200, &st)
	if e, _ := os.ReadDir(dir); st.Enabled || a.OnPanic != nil || len(e) != 0 {
		t.Error("active without an address")
	}
}

type view struct {
	Enabled, Blocked bool
	Code             string
	Update           *newer
	Announcements    []announcement
}

func TestReports(t *testing.T) {
	d, s, web := setup(t, `{"ok":true,"blocked":true,"update":{"latest":null,"required":true,"message":{"fa":"سلام"}},"announcements":[{"id":7,"title":{"fa":"جمعه تعطیل"},"body":{"en":"x"}}],"new":1}`)
	dir := t.TempDir()
	s.open(dir)
	look := func() (v view) { web.Do("GET", "/api/developer", nil, 200, &v); return v }

	if !s.send("open", nil) {
		t.Fatal("not sent")
	}
	m := d.got[0]
	if m["v"] != 1.0 || m["app"] != "tebyar" || m["type"] != "open" || m["version"] != "1.3.0" || len(m["device"].(string)) != 64 || m["name"] == "" || m["lang"] != "fa" {
		t.Errorf("%v", m)
	}
	if v := look(); !v.Enabled || !v.Blocked || v.Code != s.device[:8] || !v.Update.Required || v.Update.Message.Fa != "سلام" || len(v.Announcements) != 1 {
		t.Errorf("%+v", v)
	}
	web.Do("POST", "/api/developer/seen", core.M{"id": 7}, 200, nil)
	if v := look(); len(v.Announcements) != 0 {
		t.Error("shown twice")
	}

	// A refusal, an error and silence change nothing; a block survives a restart and ends only with a good answer.
	device := s.device
	for _, r := range []string{`{"ok":false,"error":"busy","blocked":false}`, "", "no json", `{"ok":true}`} {
		d.reply = r
		s.send("beat", nil)
		if !look().Blocked {
			t.Errorf("%q lifted the block", r)
		}
	}
	Register(s.app2(t))
	s = current
	s.open(dir)
	if !s.kept.Blocked || s.device != device {
		t.Error("the restart forgot the block or the device")
	}
	d.reply = `{"ok":true,"blocked":false,"update":null,"announcements":[]}`
	s.send("open", nil)
	if s.kept.Blocked {
		t.Error("still blocked")
	}
}

// app2 is the same computer after a restart.
func (s *service) app2(t *testing.T) *core.App {
	a := coretest.New(t)
	a.Version = "1.3.0"
	return a
}

func TestFeedback(t *testing.T) {
	d, s, web := setup(t, "")
	s.open(t.TempDir())
	var out struct{ Sent bool }
	web.Do("POST", "/api/developer/feedback", core.M{"text": " "}, 400, nil)
	web.Do("POST", "/api/developer/feedback", core.M{"text": "چاپ کند است", "contact": ""}, 200, &out)
	if out.Sent || len(s.kept.Waiting) != 1 {
		t.Fatal("offline", out, s.kept.Waiting)
	}
	d.reply = `{"ok":true}`
	web.Do("POST", "/api/developer/feedback", core.M{"text": "دومی", "contact": "0912"}, 200, &out)
	if !out.Sent || len(s.kept.Waiting) != 0 || len(d.got) != 2 {
		t.Fatal(out, s.kept.Waiting, d.got)
	}
	if data := d.got[0]["data"].(map[string]any); data["text"] != "چاپ کند است" || data["contact"] != nil || d.got[0]["id"] == d.got[1]["id"] {
		t.Error(d.got)
	}
	d.reply = `{"ok":false,"error":"busy"}`
	for range keepFeed + 3 {
		s.keep(item{"feedback", uuid(), nil}, keepFeed)
	}
	s.flush()
	if len(s.kept.Waiting) != keepFeed {
		t.Error(len(s.kept.Waiting))
	}
	d.reply = `{"ok":false,"error":"bad_request"}` // it would be refused for ever
	s.flush()
	if len(s.kept.Waiting) != 0 {
		t.Error("kept what the developer never takes")
	}
	web.Do("POST", "/api/developer/feedback", core.M{"text": "سومی"}, 400, nil) // not "sent"
	d.reply = "400"                                                             // the same, from the server in front of the database
	s.keep(item{"feedback", uuid(), nil}, keepFeed)
	s.flush()
	if len(s.kept.Waiting) != 0 || cut("a\x00bc", 2) != "ab" {
		t.Error("kept what the server never takes")
	}
}

func TestCrash(t *testing.T) {
	_, s, web := setup(t, "")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "report.json"), []byte(`{"version":"1.2.0"}`), 0o600) // crashed, then updated
	os.WriteFile(filepath.Join(dir, "crash.txt"), []byte("panic: فاکتور علی رضایی\n\ngoroutine 1 [running]:\nmain.main()\n\tC:/Users/Ali Reza/x.go:12 +0x1d\n"), 0o600)
	s.open(dir)
	if w := s.kept.Waiting; len(w) != 1 || w[0].Data["error"] != "panic" || w[0].Data["version"] != "1.2.0" || s.kept.Version != "1.3.0" || strings.Contains(w[0].Data["stack"], "Ali") || !strings.Contains(w[0].Data["stack"], "main.main()") {
		t.Fatalf("%+v", w)
	}
	s.app.Handle("GET /api/broken/{id}", "", func(c *core.Ctx) (any, error) {
		if c.R.PathValue("id") == "1" {
			panic("مشتری علی رضایی")
		}
		var none []int
		return none[3], nil
	})
	web.Do("GET", "/api/broken/1", nil, 500, nil)
	web.Do("GET", "/api/broken/2", nil, 500, nil)
	texts := ""
	for range 100 {
		s.mu.Lock()
		n := len(s.kept.Waiting)
		s.mu.Unlock()
		if n == 3 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.kept.Waiting[1:] {
		texts += w.Data["error"] + "|" + w.Data["where"] + "|"
		if !strings.Contains(w.Data["stack"], "TestCrash.func1") || strings.Contains(w.Data["stack"], "رضایی") {
			t.Error(w.Data["stack"])
		}
	}
	if !strings.Contains(texts, "panic: string|GET /api/broken/{id}|") || !strings.Contains(texts, "index out of range [3] with length 0|") {
		t.Error(texts)
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		`open C:\Users\Ali Reza\TebYar.db: access denied`:     `open *: access denied`,
		`/home/ali/x.go:12 +0x1d`:                             `*:12 +0x1d`,
		"tebyar/internal/core.(*App).serve(...)":              "tebyar/internal/core.(*App).serve(...)",
		"\ttebyar/internal/core/http.go:120 +0x1d":            "\ttebyar/internal/core/http.go:120 +0x1d",
		`no customer "Ali" with ali@example.com, 09121234567`: `no customer * with * *`,
		`کالای «سرنگ» با کد ۱۲۳۴۵۶ و مبلغ 1234`:               `کالای * با کد * و مبلغ 1234`,
	} {
		if got := clean(in); got != want {
			t.Errorf("%q gives %q, want %q", in, got, want)
		}
	}
}
