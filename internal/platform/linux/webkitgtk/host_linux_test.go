package webkitgtk

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wassap-desktop/internal/browser"
)

var haveDisplay bool

// downloads replaces the user's download folder while the tests run.
var downloads string

func TestMain(m *testing.M) {
	config, err := os.MkdirTemp("", "webkitgtk-test")
	if err != nil {
		panic(err)
	}
	downloads = filepath.Join(config, "downloads")
	_ = os.Mkdir(downloads, 0o700)
	_ = os.WriteFile(filepath.Join(config, "user-dirs.dirs"), []byte(fmt.Sprintf("XDG_DOWNLOAD_DIR=%q\n", downloads)), 0o600)
	os.Setenv("XDG_CONFIG_HOME", config)

	haveDisplay = StartTestLoop()
	code := m.Run()
	_ = os.RemoveAll(config)
	os.Exit(code)
}

type result struct {
	profile browser.ProfileID
	id      string
	value   string
}

// newTestHost serves a small page and returns a host that reports "send-result"
// messages, which the tests use to read values back out of pages.
func newTestHost(t *testing.T) (*Host, chan result) {
	t.Helper()
	if !haveDisplay {
		t.Skip("no display; run under xvfb-run")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>t</title><p>hello</p>`)
	}))
	t.Cleanup(srv.Close)
	h := NewHost("Test", srv.URL)
	results := make(chan result, 64)
	h.SetSendResultDelegate(func(p browser.ProfileID, id string, _ bool, _ string, chat string) {
		results <- result{p, id, chat}
	})
	t.Cleanup(func() { _ = h.CloseAll() })
	return h, results
}

func open(t *testing.T, h *Host, id browser.ProfileID, path string) *Session {
	t.Helper()
	s, err := h.OpenProfile(id, browser.Probe{Path: path})
	if err != nil {
		t.Fatalf("OpenProfile(%s): %v", id, err)
	}
	return s.(*Session)
}

// read evaluates expr in the page until it answers, since evaluation before
// the first load reaches an empty document that has no bridge.
func read(t *testing.T, h *Host, results chan result, id browser.ProfileID, expr string) string {
	t.Helper()
	tag := fmt.Sprintf("%s-%d", id, time.Now().UnixNano())
	script := fmt.Sprintf(`if (document.readyState === 'complete' && location.protocol === 'http:') {
		window.chrome.webview.postMessage(JSON.stringify({kind: 'send-result', values: {id: %q, ok: true, chat: String(%s)}}));
	}`, tag, expr)
	deadline := time.After(20 * time.Second)
	for {
		if err := h.EvalOne(id, script); err != nil {
			t.Fatalf("EvalOne(%s): %v", id, err)
		}
		retry := time.After(200 * time.Millisecond)
	wait:
		for {
			select {
			case r := <-results:
				if r.id == tag {
					if r.profile != id {
						t.Fatalf("message from %s was attributed to %s", id, r.profile)
					}
					return r.value
				}
			case <-retry:
				break wait
			case <-deadline:
				t.Fatalf("page %s never answered %s", id, expr)
			}
		}
	}
}

func TestProfilesAreIsolatedAndPersistent(t *testing.T) {
	h, results := newTestHost(t)
	root := t.TempDir()
	pathA, pathB := filepath.Join(root, "a"), filepath.Join(root, "b")
	const state = `document.cookie + '|' + localStorage.getItem('k')`

	a := open(t, h, "a", pathA)
	open(t, h, "b", pathB)
	read(t, h, results, "a", `(document.cookie = 'who=a; max-age=9999', localStorage.setItem('k', 'a'))`)
	if got := read(t, h, results, "a", state); got != "who=a|a" {
		t.Fatalf("profile a = %q, want its own state", got)
	}
	if got := read(t, h, results, "b", state); got != "|null" {
		t.Fatalf("profile b sees %q, want nothing from a", got)
	}

	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	a = open(t, h, "a", pathA)
	if a.Outcome() != browser.OpenedMemory {
		t.Errorf("reopened outcome = %v", a.Outcome())
	}
	if got := read(t, h, results, "a", state); got != "who=a|a" {
		t.Fatalf("reopened profile a = %q, want its stored state", got)
	}
}

func TestPreludeRunsAfterLoad(t *testing.T) {
	h, results := newTestHost(t)
	h.SetPrivacyDelegate(func() string { return "window.preludeRan = document.body.textContent;" }, nil)
	open(t, h, "a", t.TempDir())
	if got := read(t, h, results, "a", "window.preludeRan"); !strings.Contains(got, "hello") {
		t.Fatalf("prelude saw %q", got)
	}
}

func TestOnlyActiveSessionIsVisible(t *testing.T) {
	h, results := newTestHost(t)
	open(t, h, "a", t.TempDir())
	h.SetActiveSession("a")
	open(t, h, "b", t.TempDir())

	expect := func(id browser.ProfileID, want string) {
		t.Helper()
		var got string
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if got = read(t, h, results, id, "document.visibilityState"); got == want {
				return
			}
		}
		t.Fatalf("%s is %s, want %s", id, got, want)
	}
	expect("a", "visible")
	expect("b", "hidden")
	h.SetActiveSession("b")
	expect("a", "hidden")
	expect("b", "visible")
	_ = h.SetVisible(false)
	expect("b", "hidden")
	_ = h.SetVisible(true)
	expect("a", "hidden")
	expect("b", "visible")
}

func TestClosedSession(t *testing.T) {
	h, _ := newTestHost(t)
	s := open(t, h, "a", t.TempDir())
	if _, err := h.OpenProfile("a", browser.Probe{Path: t.TempDir()}); !errors.Is(err, browser.ErrProfileOpen) {
		t.Errorf("second open = %v, want ErrProfileOpen", err)
	}
	for range 2 {
		if err := s.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	}
	if s.Alive() || !errors.Is(s.Show(), browser.ErrSessionEnded) || h.EvalOne("a", "1") == nil {
		t.Error("a closed session still accepts calls")
	}
}

func TestDownloadsNeverOverwrite(t *testing.T) {
	h, results := newTestHost(t)
	open(t, h, "a", t.TempDir())
	const save = `(function () {
		var a = document.createElement('a');
		a.href = URL.createObjectURL(new Blob(['data']));
		a.download = 'photo.jpg';
		document.body.appendChild(a);
		a.click();
	})()`
	for _, name := range []string{"photo.jpg", "photo (1).jpg"} {
		read(t, h, results, "a", save)
		path := filepath.Join(downloads, name)
		var got []byte
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && string(got) != "data"; time.Sleep(50 * time.Millisecond) {
			got, _ = os.ReadFile(path)
		}
		if string(got) != "data" {
			t.Fatalf("%s = %q, want the downloaded blob", path, got)
		}
	}
}
