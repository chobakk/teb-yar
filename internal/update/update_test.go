package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var newExe []byte // a real Windows program from a module called tebyar

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "")
	if err != nil {
		panic(err)
	}
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module tebyar\ngo 1.27\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", "new.exe", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(string(out))
	}
	newExe, err = os.ReadFile(filepath.Join(dir, "new.exe"))
	if err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// install puts a fake running exe in an empty folder.
func install(t *testing.T) (dir string) {
	t.Helper()
	dir = t.TempDir()
	saved := exe
	exe = filepath.Join(dir, "TebYar.exe")
	t.Cleanup(func() { exe = saved })
	if err := os.WriteFile(exe, []byte("old version"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func files(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

type fakeGitHub struct {
	tag, digest string
	size        int
	content     []byte
	token       string // required when set
	storage     *httptest.Server
	storageAuth []string // Authorization headers the other host received
	assetAccept string
}

func (g *fakeGitHub) start(t *testing.T) *Client {
	t.Helper()
	g.storage = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.storageAuth = append(g.storageAuth, r.Header.Get("Authorization"))
		w.Write(g.content)
	}))
	t.Cleanup(g.storage.Close)
	mux := http.NewServeMux()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if g.token != "" && r.Header.Get("Authorization") != "Bearer "+g.token {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(api.Close)
	mux.HandleFunc("GET /repos/o/r/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"tag_name": g.tag, "body": "notes", "assets": []map[string]any{
			{"name": "TebYar.exe.sha256", "url": api.URL + "/wrong", "size": 1},
			{"name": "TebYar.exe", "url": api.URL + "/repos/o/r/releases/assets/1", "size": g.size, "digest": g.digest},
		}})
	})
	mux.HandleFunc("GET /repos/o/r/releases/assets/1", func(w http.ResponseWriter, r *http.Request) {
		g.assetAccept = r.Header.Get("Accept")
		http.Redirect(w, r, g.storage.URL+"/blob", http.StatusFound)
	})
	return &Client{Repo: "o/r", Token: g.token, Current: "1.9.0", BaseURL: api.URL}
}

func TestCheckVersions(t *testing.T) {
	for _, c := range []struct {
		current, tag string
		newer        bool
	}{
		{"1.9.0", "v1.9.0", false},
		{"v1.9.0", "1.9.0", false},
		{"2.0.0", "v1.10.0", false},
		{"1.9.0", "v1.10.0", true},
		{"1.10.0-rc.1", "v1.10.0", true},
		{"dev", "v0.1.0", true},
	} {
		g := &fakeGitHub{tag: c.tag, digest: digest(newExe), size: len(newExe)}
		client := g.start(t)
		client.Current = c.current
		rel, err := client.Check(context.Background())
		if err != nil || (rel != nil) != c.newer {
			t.Errorf("%s -> %s: release %v, error %v", c.current, c.tag, rel, err)
		}
	}
}

func TestCheckErrors(t *testing.T) {
	for name, g := range map[string]*fakeGitHub{
		"no digest":   {tag: "v2.0.0", size: 5},
		"bad version": {tag: "latest", digest: digest(newExe)},
	} {
		if rel, err := g.start(t).Check(context.Background()); err == nil {
			t.Errorf("%s: accepted %v", name, rel)
		}
	}
	g := &fakeGitHub{tag: "v2.0.0", digest: digest(newExe), token: "secret"}
	client := g.start(t)
	client.Token = ""
	if _, err := client.Check(context.Background()); err == nil || !strings.Contains(err.Error(), "توکن") {
		t.Errorf("private repository without a token: %v", err)
	}
}

func TestPrivateDownloadAndApply(t *testing.T) {
	dir := install(t)
	g := &fakeGitHub{tag: "v2.0.0", digest: digest(newExe), size: len(newExe), content: newExe, token: "secret"}
	client := g.start(t)
	rel, err := client.Check(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var last, total int64
	path, err := client.Download(context.Background(), rel, func(d, n int64) { last, total = d, n })
	if err != nil {
		t.Fatal(err)
	}
	if len(g.storageAuth) != 1 || g.storageAuth[0] != "" {
		t.Errorf("token sent to another host: %q", g.storageAuth)
	}
	if g.assetAccept != "application/octet-stream" {
		t.Errorf("Accept = %q", g.assetAccept)
	}
	if last != int64(len(newExe)) || total != last {
		t.Errorf("progress ended at %d of %d", last, total)
	}
	if filepath.Dir(path) != dir {
		t.Errorf("downloaded to %s", path)
	}
	CleanupOld()
	if got := files(t, dir); got != "TebYar.exe TebYar.exe.2.0.0.next TebYar.exe.fetched" || Fetched() != "2.0.0" {
		t.Errorf("after Download: %s", got)
	}
	if err := Apply(path); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dir); got != "TebYar.exe TebYar.exe.fetched TebYar.exe.old" {
		t.Errorf("after Apply: %s", got)
	}
	if b, _ := os.ReadFile(exe); digest(b) != digest(newExe) {
		t.Error("the new version is not in place")
	}
	os.WriteFile(exe+".123.new", nil, 0o644)
	os.WriteFile(filepath.Join(dir, "TebYar.db"), nil, 0o644)
	CleanupOld()
	if got := files(t, dir); got != "TebYar.db TebYar.exe TebYar.exe.fetched" {
		t.Errorf("after CleanupOld: %s", got)
	}
}

func TestDownloadRejects(t *testing.T) {
	text := []byte("just some text, not a program")
	for name, g := range map[string]*fakeGitHub{
		"bad digest": {digest: digest(text), size: len(newExe), content: newExe},
		"truncated":  {digest: digest(newExe), size: len(newExe), content: newExe[:1000]},
		"too long":   {digest: digest(newExe), size: len(newExe) - 1, content: newExe},
		"not a PE":   {digest: digest(text), size: len(text), content: text},
	} {
		dir := install(t)
		g.tag = "v2.0.0"
		client := g.start(t)
		rel, err := client.Check(context.Background())
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := client.Download(context.Background(), rel, nil); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if got := files(t, dir); got != "TebYar.exe" {
			t.Errorf("%s: left behind %s", name, got)
		}
	}
}

func TestConnectionCutDuringDownload(t *testing.T) {
	dir := install(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "5000")
		w.Write(newExe[:1000])
	}))
	defer srv.Close()
	client := &Client{BaseURL: srv.URL}
	if _, err := client.Download(context.Background(), &Release{Size: 5000, assetURL: srv.URL}, nil); err == nil {
		t.Error("accepted")
	}
	if got := files(t, dir); got != "TebYar.exe" {
		t.Errorf("left behind %s", got)
	}
}

func TestApplyRollsBack(t *testing.T) {
	dir := install(t)
	newPath := filepath.Join(dir, "x.new")
	os.WriteFile(newPath, newExe, 0o755)
	// A folder that is not empty in the place of the .old file makes the first rename fail.
	os.MkdirAll(filepath.Join(exe+".old", "x"), 0o755)
	if err := Apply(newPath); err == nil {
		t.Error("Apply succeeded with a blocked .old name")
	}
	os.RemoveAll(exe + ".old")

	// The new file disappears between the check and the rename (as an antivirus does).
	if err := os.Rename(exe, exe+".old"); err != nil {
		t.Fatal(err)
	}
	if err := moveIn(filepath.Join(dir, "missing.new")); err == nil {
		t.Error("installing a missing file succeeded")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old version" {
		t.Errorf("running exe is now %q", b)
	}
	if got := files(t, dir); got != "TebYar.exe" {
		t.Errorf("left behind %s", got)
	}
}

func TestRestartRollsBack(t *testing.T) {
	install(t)
	os.Rename(exe, exe+".old")
	os.WriteFile(exe, []byte("cannot run"), 0o644)
	if err := Restart(); err == nil {
		t.Fatal("started a broken program")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old version" {
		t.Errorf("exe is now %q", b)
	}
}

func TestInstallNext(t *testing.T) {
	dir := install(t)
	if started, err := InstallNext("1.0.0"); started || err != nil {
		t.Fatal("nothing was downloaded", started, err)
	}
	// Not newer than the running version, or half written: never installed.
	os.WriteFile(exe+".1.0.0.next", newExe, 0o755)
	os.WriteFile(exe+".123.new", newExe[:1000], 0o755)
	if started, err := InstallNext("1.0.0"); started || err != nil {
		t.Fatal(started, err)
	}
	CleanupOld()
	if got := files(t, dir); got != "TebYar.exe" {
		t.Errorf("left behind %s", got)
	}
	// Damaged on the disk: refused, and the old version goes on.
	os.WriteFile(exe+".1.1.0.next", []byte("damaged"), 0o755)
	if started, err := InstallNext("1.0.0"); started || err == nil {
		t.Fatal(started, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "old version" || files(t, dir) != "TebYar.exe" {
		t.Errorf("exe is now %q, files %s", b, files(t, dir))
	}
	// The newest of several wins. A Windows program does not start on other systems, so there the old one comes back.
	os.WriteFile(exe+".1.9.0.next", []byte("damaged"), 0o755)
	os.WriteFile(exe+".1.10.0.next", newExe, 0o755)
	started, err := InstallNext("1.0.0")
	if runtime.GOOS == "windows" {
		if b, _ := os.ReadFile(exe); !started || err != nil || digest(b) != digest(newExe) {
			t.Error("not installed", started, err)
		}
		CleanupOld()
	} else if b, _ := os.ReadFile(exe); started || err == nil || string(b) != "old version" {
		t.Errorf("started %v, error %v, exe is now %q", started, err, b)
	}
	if got := files(t, dir); got != "TebYar.exe" {
		t.Errorf("left behind %s", got)
	}
}

func TestApplyFromFile(t *testing.T) {
	dir := install(t)
	usb := t.TempDir()
	good := filepath.Join(usb, "TebYar.exe")
	os.WriteFile(good, newExe, 0o644)
	other := filepath.Join(usb, "other.exe")
	os.WriteFile(other, []byte(strings.ReplaceAll(string(newExe), "tebyar", "foobar")), 0o644)
	if err := ApplyFromFile(other); err == nil || files(t, dir) != "TebYar.exe" {
		t.Errorf("another program: error %v, files %s", err, files(t, dir))
	}
	os.WriteFile(exe+".9.0.0.next", newExe, 0o755)
	if err := ApplyFromFile(good); err != nil {
		t.Fatal(err)
	}
	if got := files(t, dir); got != "TebYar.exe TebYar.exe.old" {
		t.Errorf("a waiting version would replace the picked one: %s", got)
	}
	if b, _ := os.ReadFile(exe); digest(b) != digest(newExe) {
		t.Error("the new version is not in place")
	}
	if files(t, usb) != "TebYar.exe other.exe" {
		t.Error("the user's file was moved")
	}
}
