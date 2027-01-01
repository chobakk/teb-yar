// Package report tells the developer which computers use the program, and brings back what the developer has to
// say: a message, a required update, a block. Without internet or an answer the program works as always.
package report

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"tebyar/internal/core"
	"tebyar/internal/desktop"
)

const (
	beat        = 2 * time.Minute
	keepFeed    = 20
	keepCrashes = 5
)

type texts struct {
	Fa string `json:"fa"`
	En string `json:"en"`
}

type announcement struct {
	ID    int64 `json:"id"`
	Title texts `json:"title"`
	Body  texts `json:"body"`
}

type newer struct {
	Latest   string `json:"latest"`
	Required bool   `json:"required"`
	Message  texts  `json:"message"`
}

type answer struct {
	OK            bool           `json:"ok"`
	Error         string         `json:"error"`
	Blocked       *bool          `json:"blocked"`
	Update        *newer         `json:"update"`
	Announcements []announcement `json:"announcements"`
}

// item is a crash or a message of the user that has not reached the developer yet.
type item struct {
	Type string            `json:"type"`
	ID   string            `json:"id"`
	Data map[string]string `json:"data"`
}

type service struct {
	app    *core.App
	file   string // belongs to this computer, so it is not in the database: that one moves to other computers
	device string

	mu      sync.Mutex
	started bool
	refused []string // items the developer will never have
	last    answer   // the latest good answer
	kept    struct {
		Random  string  `json:"random,omitempty"`  // for a computer that does not tell its own id
		Version string  `json:"version,omitempty"` // of the run before this one; that is the one crash.txt is about
		Blocked bool    `json:"blocked,omitempty"`
		Seen    []int64 `json:"seen,omitempty"`
		Waiting []item  `json:"waiting,omitempty"`
	}

	flushing sync.Mutex
}

var current *service

func Register(a *core.App) {
	s := &service{app: a}
	current = s
	a.HandleRaw("GET /api/developer", "-", s.state)
	a.HandleRaw("POST /api/developer/seen", "", s.seen)
	a.HandleRaw("POST /api/developer/feedback", "", s.feedback)
}

// Start reports that the program was opened and keeps reporting while it runs. dir holds what this computer remembers.
func Start(dir string) {
	s := current
	if address == "" || strings.HasPrefix(s.app.Version, "0.0.0") { // not set up yet, or a development build
		return
	}
	s.open(dir)
	go func() {
		for kind := "open"; ; kind = "beat" {
			if s.send(kind, nil) {
				s.flush()
			}
			time.Sleep(beat)
		}
	}()
}

func (s *service) open(dir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.file = filepath.Join(dir, "report.json")
	if b, err := os.ReadFile(s.file); err == nil {
		_ = json.Unmarshal(b, &s.kept) // a damaged file counts as empty
	}
	kind, raw := desktop.MachineID()
	if raw == "" {
		if s.kept.Random == "" {
			s.kept.Random = uuid()
			s.save()
		}
		kind, raw = "random", s.kept.Random
	}
	s.device = deviceID(kind, raw)
	s.started = true
	s.app.OnPanic = func(where string, p any, stack []byte) { go s.crash(panicText(p), string(stack), where) }
	s.lastCrash(filepath.Join(dir, "crash.txt"))
	if v := s.version(); s.kept.Version != v {
		s.kept.Version = v
		s.save()
	}
}

func (s *service) version() string { return cut(strings.TrimPrefix(s.app.Version, "v"), 40) }

func deviceID(kind, raw string) string {
	sum := sha256.Sum256([]byte("chobakk-manager:" + kind + ":" + raw))
	return hex.EncodeToString(sum[:])
}

func uuid() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// save is called with mu held. When it fails, the same is tried again with the next change.
func (s *service) save() {
	b, err := json.Marshal(s.kept)
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.file), 0o755)
	}
	if err == nil {
		err = os.WriteFile(s.file+".tmp", b, 0o600)
	}
	if err == nil {
		err = os.Rename(s.file+".tmp", s.file)
	}
	if err != nil {
		s.app.Log("warn", "report", err.Error())
	}
}

// ---- sending ----

var client = http.Client{Timeout: 10 * time.Second}

// send hands in one report and takes over the answer. It reports whether the developer has it, or never will.
func (s *service) send(kind string, it *item) (done bool) {
	body := map[string]any{"v": 1, "app": app, "key": appKey, "type": kind, "device": s.device, "name": cut(hostname, 80),
		"platform": runtime.GOOS, "os": cut(desktop.OSName(), 60), "version": s.version(), "lang": "fa"}
	if it != nil {
		body["id"], body["data"] = it.ID, it.Data
	}
	a, err := post(body)
	if err != nil {
		return false // no internet is not worth a line in the log every two minutes
	}
	if !a.OK {
		s.app.Log("warn", "report", "refused: "+cut(a.Error, 100))
		if a.Error != "bad_request" || it == nil {
			return false
		}
		s.mu.Lock()
		s.refused = append(s.refused, it.ID)
		s.mu.Unlock()
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.last = a
	if a.Blocked != nil && *a.Blocked != s.kept.Blocked {
		s.kept.Blocked = *a.Blocked
		s.save()
	}
	return true
}

func post(body any) (a answer, err error) {
	b, err := json.Marshal(body)
	if err != nil {
		return a, err
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, address, bytes.NewReader(b))
	if err != nil {
		return a, err
	}
	req.Header.Set("apikey", apiKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return a, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusBadRequest {
		return answer{Error: "bad_request"}, nil // the same again would be refused again
	}
	if res.StatusCode != http.StatusOK {
		return a, errors.New(res.Status)
	}
	return a, json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&a)
}

// flush sends what is waiting, oldest first, until one does not get through.
func (s *service) flush() {
	s.flushing.Lock()
	defer s.flushing.Unlock()
	s.mu.Lock()
	waiting := slices.Clone(s.kept.Waiting)
	s.mu.Unlock()
	for _, it := range waiting {
		if !s.send(it.Type, &it) {
			return
		}
		s.mu.Lock()
		s.kept.Waiting = slices.DeleteFunc(s.kept.Waiting, func(w item) bool { return w.ID == it.ID })
		s.save()
		s.mu.Unlock()
	}
}

func (s *service) keep(it item, most int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keepLocked(it, most)
}

// keepLocked drops the oldest of the same kind when there are more than most.
func (s *service) keepLocked(it item, most int) {
	s.kept.Waiting = append(s.kept.Waiting, it)
	n := 0
	for _, w := range s.kept.Waiting {
		if w.Type == it.Type {
			n++
		}
	}
	if n > most {
		i := slices.IndexFunc(s.kept.Waiting, func(w item) bool { return w.Type == it.Type })
		s.kept.Waiting = slices.Delete(s.kept.Waiting, i, i+1)
	}
	s.save()
}

var hostname, _ = os.Hostname()

// cut also takes out the zero character, which the database refuses.
func cut(s string, n int) string {
	s = strings.ReplaceAll(s, "\x00", "")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// ---- crashes ----

// private finds what a technical text may hold of the user's own: quoted text, e-mail addresses, file paths, long numbers.
var private = regexp.MustCompile("\"[^\"\n]*\"|'[^'\n]*'|`[^`\n]*`|«[^»\n]*»" + `|[^\s@]+@[^\s@]+` + `|(?:\b[A-Za-z]:|\B)[\\/][^\r\n:]*` + `|\p{Nd}{5,}`)

func clean(s string) string { return private.ReplaceAllString(s, "*") }

// panicText keeps the message only when Go wrote it: any other may hold a name or a number from a document.
func panicText(p any) string {
	if e, ok := p.(runtime.Error); ok {
		return e.Error()
	}
	return fmt.Sprintf("panic: %T", p)
}

func newCrash(version, text, stack, where string) item {
	return item{"crash", uuid(), map[string]string{"error": cut(clean(text), 300), "stack": cut(clean(stack), 8000), "where": cut(where, 100), "version": version}}
}

func (s *service) crash(text, stack, where string) {
	s.keep(newCrash(s.version(), text, stack, where), keepCrashes)
}

// lastCrash takes what Go wrote when the previous run ended by a fault, and has it written there again. Called with mu held.
func (s *service) lastCrash(path string) {
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		first, stack, _ := strings.Cut(string(b), "\n\n") // the message ends where the goroutines begin
		text := "panic"
		if line, _, _ := strings.Cut(first, "\n"); strings.HasPrefix(line, "panic: runtime error:") || strings.HasPrefix(line, "fatal error:") {
			text = line
		}
		s.keepLocked(newCrash(s.kept.Version, text, stack, "program"), keepCrashes)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.Create(path)
	if err != nil {
		return
	}
	defer f.Close() // SetCrashOutput has its own handle
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		s.app.Log("warn", "report", err.Error())
	}
}

// ---- the page ----

func (s *service) state(c *core.Ctx) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.started {
		return core.M{"enabled": false}, nil
	}
	fresh := []announcement{}
	for _, a := range s.last.Announcements {
		if !slices.Contains(s.kept.Seen, a.ID) {
			fresh = append(fresh, a)
		}
	}
	return core.M{"enabled": true, "blocked": s.kept.Blocked, "code": s.device[:8], "update": s.last.Update, "announcements": fresh}, nil
}

func (s *service) seen(c *core.Ctx) (any, error) {
	var in struct{ ID int64 }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	shown := slices.ContainsFunc(s.last.Announcements, func(a announcement) bool { return a.ID == in.ID })
	if shown && !slices.Contains(s.kept.Seen, in.ID) {
		s.kept.Seen = append(s.kept.Seen, in.ID)
		s.save()
	}
	return nil, nil
}

func (s *service) feedback(c *core.Ctx) (any, error) {
	var in struct{ Text, Contact string }
	if err := c.Bind(&in); err != nil {
		return nil, err
	}
	in.Text, in.Contact = strings.TrimSpace(in.Text), strings.TrimSpace(in.Contact)
	switch {
	case in.Text == "":
		return nil, core.Errf("متن بازخورد را بنویسید.")
	case len([]rune(in.Text)) > 4000 || len([]rune(in.Contact)) > 200:
		return nil, core.Errf("متن بازخورد بیش از اندازه بلند است.")
	}
	s.mu.Lock()
	on := s.started
	s.mu.Unlock()
	if !on {
		return nil, core.Errf("ارسال بازخورد در این نسخه روشن نیست.")
	}
	it := item{"feedback", uuid(), map[string]string{"text": cut(in.Text, 4000)}}
	if in.Contact != "" {
		it.Data["contact"] = cut(in.Contact, 200)
	}
	s.keep(it, keepFeed)
	s.flush()
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Contains(s.refused, it.ID) {
		return nil, core.Errf("بازخورد پذیرفته نشد.")
	}
	return core.M{"sent": !slices.ContainsFunc(s.kept.Waiting, func(w item) bool { return w.ID == it.ID })}, nil
}
