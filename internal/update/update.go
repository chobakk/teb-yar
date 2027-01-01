// Package update replaces the running TebYar.exe with a newer one, from GitHub
// Releases or from a file the user picked.
package update

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const (
	assetName = "TebYar.exe"
	// afterUpdateFlag makes desktop.SingleInstance wait for the old process.
	afterUpdateFlag = "--after-update"
	nextSuffix      = ".next"
)

// The path is read once at start because it may name the .old file after Apply.
var exe, exeErr = os.Executable()

// userError shows only the Persian message; the technical cause is for errors.Is and logs.
type userError struct {
	msg   string
	cause error
}

func (e *userError) Error() string { return e.msg }
func (e *userError) Unwrap() error { return e.cause }

// Client looks for releases of Repo ("owner/name"). Token is only needed for a
// private repository, Current is the running version and BaseURL is empty for GitHub.
type Client struct{ Repo, Token, Current, BaseURL string }

// Release is a version newer than the running one.
type Release struct {
	Version     string    `json:"version"`
	Notes       string    `json:"notes"`
	PublishedAt time.Time `json:"published_at"`
	Size        int64     `json:"size"`
	assetURL    string
	sha256      string
}

func (c *Client) base() string {
	if c.BaseURL == "" {
		return "https://api.github.com"
	}
	return strings.TrimRight(c.BaseURL, "/")
}

func (c *Client) get(ctx context.Context, address, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, &userError{"آدرس به‌روزرسانی درست نیست", err}
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "TebYar")
	if api, err := url.Parse(c.base()); err == nil && c.Token != "" && sameOrigin(req.URL, api) {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	client := http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		// net/http compares host names only, so it would keep the token for another port or for plain http.
		if !sameOrigin(req.URL, via[0].URL) {
			req.Header.Del("Authorization")
		}
		return nil
	}}
	res, err := client.Do(req)
	if err != nil {
		return nil, &userError{"ارتباط با سرور به‌روزرسانی برقرار نشد؛ اینترنت را بررسی کنید", err}
	}
	if res.StatusCode == http.StatusOK {
		return res, nil
	}
	res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return nil, errors.New("توکن به‌روزرسانی نامعتبر یا منقضی است")
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, errors.New("سرور به‌روزرسانی اجازه دسترسی نداد؛ توکن را بررسی کنید یا کمی بعد دوباره امتحان کنید")
	case http.StatusNotFound:
		return nil, errors.New("نسخه‌ای پیدا نشد؛ هنوز نسخه‌ای منتشر نشده یا مخزن خصوصی است و توکن لازم دارد")
	}
	return nil, fmt.Errorf("سرور به‌روزرسانی خطا داد (کد %d)", res.StatusCode)
}

func sameOrigin(a, b *url.URL) bool { return a.Scheme == b.Scheme && a.Host == b.Host }

// Check returns the latest release, or nil when the running version is up to date.
func (c *Client) Check(ctx context.Context) (*Release, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := c.get(ctx, c.base()+"/repos/"+c.Repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var latest struct {
		TagName     string    `json:"tag_name"`
		Body        string    `json:"body"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name   string `json:"name"`
			URL    string `json:"url"`
			Size   int64  `json:"size"`
			Digest string `json:"digest"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 10<<20)).Decode(&latest); err != nil {
		return nil, &userError{"پاسخ سرور به‌روزرسانی خوانده نشد", err}
	}
	version := strings.TrimPrefix(latest.TagName, "v")
	if !semver.IsValid("v" + version) {
		return nil, fmt.Errorf("شماره نسخه منتشرشده درست نیست: %q", latest.TagName)
	}
	if semver.Compare("v"+version, "v"+strings.TrimPrefix(c.Current, "v")) <= 0 {
		return nil, nil
	}
	for _, a := range latest.Assets {
		if a.Name != assetName {
			continue
		}
		sum, ok := strings.CutPrefix(a.Digest, "sha256:")
		if !ok || len(sum) != sha256.Size*2 {
			return nil, errors.New("نسخه جدید کد صحت sha256 ندارد و برای امنیت نصب نمی‌شود")
		}
		return &Release{Version: version, Notes: latest.Body, PublishedAt: latest.PublishedAt,
			Size: a.Size, assetURL: a.URL, sha256: strings.ToLower(sum)}, nil
	}
	return nil, fmt.Errorf("نسخه %s منتشر شده ولی فایل %s ندارد", version, assetName)
}

// Download fetches and verifies rel into the program's folder and returns the file for Apply or, when
// the program closes first, for InstallNext. It has no time limit of its own: cancel ctx to stop it.
func (c *Client) Download(ctx context.Context, rel *Release, progress func(done, total int64)) (path string, err error) {
	res, err := c.get(ctx, rel.assetURL, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	hash := sha256.New()
	// One byte more than expected is enough to notice a file that is too long.
	body := io.TeeReader(io.LimitReader(res.Body, rel.Size+1), io.MultiWriter(hash, &counter{total: rel.Size, report: progress}))
	path, err = store(body, func(path string, size int64) error {
		if size != rel.Size {
			return errors.New("دانلود ناقص است؛ دوباره امتحان کنید")
		}
		if hex.EncodeToString(hash.Sum(nil)) != rel.sha256 {
			return errors.New("فایل دانلودشده با نسخه اصلی یکی نیست و نصب نشد؛ دوباره امتحان کنید")
		}
		return checkPE(path)
	})
	if err != nil {
		return "", err
	}
	next := exe + "." + rel.Version + nextSuffix // only a complete and verified file gets this name
	if err := os.Rename(path, next); err != nil {
		os.Remove(path)
		return "", &userError{"نسخه جدید دریافت شد ولی در پوشه برنامه ذخیره نشد؛ آنتی‌ویروس را بررسی کنید", err}
	}
	_ = os.WriteFile(exe+".fetched", []byte(rel.Version), 0o644) // at worst the version is fetched once more
	return next, nil
}

// Fetched is the version that Download got last. The program does not fetch it by itself a second time: it was
// installed, or Windows refused it, or the user went back from it to the version before.
func Fetched() string {
	b, _ := os.ReadFile(exe + ".fetched")
	return string(b)
}

// InstallNext installs the version that Download left in an earlier run and starts it. When it reports
// true, this process must end. After an error the running version is still in place and can go on.
func InstallNext(current string) (started bool, err error) {
	if exeErr != nil {
		return false, nil
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	newest, newestVersion := "", "v"+strings.TrimPrefix(current, "v")
	for _, e := range entries {
		version, ours := strings.CutPrefix(e.Name(), filepath.Base(exe)+".")
		version, next := strings.CutSuffix(version, nextSuffix)
		if !ours || !next {
			continue
		}
		path := filepath.Join(filepath.Dir(exe), e.Name())
		if semver.Compare("v"+version, newestVersion) <= 0 {
			os.Remove(path)
			continue
		}
		if newest != "" {
			os.Remove(newest)
		}
		newest, newestVersion = path, "v"+version
	}
	if newest == "" {
		return false, nil
	}
	if err := Apply(newest); err != nil {
		return false, err
	}
	if err := Restart(); err != nil {
		return false, err
	}
	return true, nil
}

type counter struct {
	done, total int64
	report      func(done, total int64)
}

func (c *counter) Write(p []byte) (int, error) {
	c.done += int64(len(p))
	if c.report != nil {
		c.report(c.done, c.total)
	}
	return len(p), nil
}

// store writes r to a temporary file beside the exe and removes it again unless check accepts it.
func store(r io.Reader, check func(path string, size int64) error) (path string, err error) {
	if exeErr != nil {
		return "", exeErr
	}
	f, err := os.CreateTemp(filepath.Dir(exe), filepath.Base(exe)+".*.new")
	if err != nil {
		return "", &userError{"در پوشه برنامه نمی‌توان فایل نوشت؛ برنامه را به پوشه‌ای مثل Documents یا دسکتاپ ببرید", err}
	}
	defer func() {
		if err != nil {
			os.Remove(f.Name())
		}
	}()
	size, err := io.Copy(f, r)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", &userError{"دریافت فایل نیمه‌کاره ماند؛ اینترنت و فضای خالی دیسک را بررسی کنید", err}
	}
	if err := check(f.Name(), size); err != nil {
		return "", err
	}
	return f.Name(), os.Chmod(f.Name(), 0o755)
}

func checkPE(path string) error {
	head := make([]byte, 2)
	if f, err := os.Open(path); err == nil {
		io.ReadFull(f, head)
		f.Close()
	}
	f, err := pe.Open(path)
	if err != nil || string(head) != "MZ" {
		return errors.New("این فایل یک برنامه ویندوز نیست")
	}
	defer f.Close()
	const executable, dll = pe.IMAGE_FILE_EXECUTABLE_IMAGE, pe.IMAGE_FILE_DLL
	if f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 || f.Characteristics&(executable|dll) != executable {
		return errors.New("این فایل برنامه ویندوز ۶۴ بیتی نیست")
	}
	return nil
}

// Apply puts newPath in the place of the running exe, which stays as
// TebYar.exe.old until CleanupOld. On failure the running exe is put back
// and newPath is removed.
func Apply(newPath string) (err error) {
	defer func() {
		if err != nil {
			os.Remove(newPath)
		}
	}()
	if exeErr != nil {
		return exeErr
	}
	if err := checkPE(newPath); err != nil {
		return err
	}
	if err := os.Rename(exe, exe+".old"); err != nil {
		return &userError{"فایل برنامه جابه‌جا نشد؛ آنتی‌ویروس یا دسترسی پوشه را بررسی کنید", err}
	}
	return moveIn(newPath)
}

// moveIn is the second half of Apply, after the running exe became .old.
func moveIn(newPath string) error {
	if err := os.Rename(newPath, exe); err != nil {
		return rollback(&userError{"نسخه جدید نصب نشد و نسخه قبلی برگشت", err})
	}
	return nil
}

func rollback(cause error) error {
	if err := os.Rename(exe+".old", exe); err != nil {
		return &userError{fmt.Sprintf("نسخه جدید نصب نشد. نام فایل %s را دستی به %s برگردانید",
			exe+".old", filepath.Base(exe)), errors.Join(cause, err)}
	}
	return cause
}

// ApplyFromFile installs a TebYar.exe the user picked, for computers without internet.
func ApplyFromFile(path string) error {
	src, err := os.Open(path)
	if err != nil {
		return &userError{"فایل به‌روزرسانی باز نشد", err}
	}
	defer src.Close()
	newPath, err := store(src, func(path string, _ int64) error {
		if err := checkPE(path); err != nil {
			return err
		}
		// Without this check any program picked by mistake would replace ours.
		if info, err := buildinfo.ReadFile(path); err != nil || info.Main.Path != "tebyar" {
			return errors.New("این فایل برنامه طب یار نیست")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := Apply(newPath); err != nil {
		return err
	}
	// What the user picked stays, also when a newer version was waiting for the next start.
	entries, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), filepath.Base(exe)+".") && strings.HasSuffix(e.Name(), nextSuffix) {
			os.Remove(filepath.Join(filepath.Dir(exe), e.Name()))
		}
	}
	return nil
}

// CleanupOld deletes what an update left beside the exe. It retries for a few
// seconds because Windows keeps the old file locked until its process is gone.
func CleanupOld() {
	if exeErr != nil {
		return
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	for _, e := range entries {
		name, ours := strings.CutPrefix(e.Name(), filepath.Base(exe)+".")
		if !ours || (name != "old" && !strings.HasSuffix(name, ".new")) {
			continue
		}
		path := filepath.Join(filepath.Dir(exe), e.Name())
		for range 20 {
			if err := os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
				break
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
}

// Restart starts the installed exe, which waits until this process exits. If it
// cannot start, the previous version is put back.
func Restart() error {
	cmd := exec.Command(exe, afterUpdateFlag)
	if err := cmd.Start(); err != nil {
		return rollback(&userError{"نسخه جدید اجرا نشد و نسخه قبلی برگشت", err})
	}
	return cmd.Process.Release()
}
