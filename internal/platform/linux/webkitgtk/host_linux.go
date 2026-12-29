// Package webkitgtk implements the Linux browser host used by Wassap Desktop.
//
// It is the counterpart of internal/platform/windows/webview2. Every session is
// a WebKitWebView with its own WebKitWebContext, whose cookies, storage and
// cache live in the profile's directory, so accounts share nothing.
//
// Unlike WebView2, all GTK and WebKit calls must run on the one GTK main
// thread, which Wails owns. Host marshals every call there.
package webkitgtk

/*
#cgo linux,webkit2_41 pkg-config: gtk+-3.0 webkit2gtk-4.1
#cgo linux,!webkit2_41 pkg-config: gtk+-3.0 webkit2gtk-4.0
#include <stdlib.h>
#include "view.h"
*/
import "C"

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"runtime/cgo"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"wassap-desktop/internal/avatar"
	"wassap-desktop/internal/browser"
)

const (
	// callTimeout bounds how long a caller waits for the GTK main loop.
	callTimeout = 10 * time.Second
	// retryDelay is the wait before a page that failed to load is requested
	// again, so sessions opened offline come up once the network returns.
	retryDelay = 15 * time.Second
	// maxRecoverAttempts caps consecutive reloads of a blank or crashed page.
	maxRecoverAttempts = 3
)

// Host starts browser sessions inside the Wails window.
type Host struct {
	title    string
	startURL string
	origin   string

	// OnNotificationClick runs on its own goroutine when the user clicks a
	// notification created by a session. Set it before any session opens.
	OnNotificationClick func(browser.ProfileID)
	// Label returns the account name shown in notifications. Optional.
	Label func(browser.ProfileID) string
	// OnWindowChange receives the size of the Wails window on its own
	// goroutine whenever it may have changed. Set it before Attach.
	OnWindowChange func(width, height int, maximised bool)

	deliver        sync.Once
	mu             sync.Mutex
	sessions       map[browser.ProfileID]*Session
	activeID       browser.ProfileID
	visible        bool
	prelude        func() string
	onPrivacyWrite func(map[string]any)
	onAvatarUpdate func(browser.ProfileID, string)
	onSendResult   func(browser.ProfileID, string, bool, string, string)
}

// NewHost returns a Host whose sessions load startURL.
func NewHost(title, startURL string) *Host {
	origin := startURL
	if u, err := url.Parse(startURL); err == nil && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	return &Host{
		title:    title,
		startURL: startURL,
		origin:   origin,
		visible:  true,
		sessions: make(map[browser.ProfileID]*Session),
	}
}

// Attach prepares the Wails window to hold sessions right of left. It fails while that window is not on screen yet and may be repeated.
func (h *Host) Attach(left int) error {
	h.deliver.Do(func() { go h.deliverWindowChanges() })
	return onMain(func() error {
		if C.wd_attach(C.int(left)) == 0 {
			return errors.New("webkitgtk: the main window is not ready")
		}
		return nil
	})
}

type windowSize struct {
	width, height int
	maximised     bool
}

// windowChanges holds only the newest size not yet delivered, so the GTK main
// thread never waits for the receiver.
var windowChanges = make(chan windowSize, 1)

//export goWdWindowChanged
func goWdWindowChanged(width, height, maximised C.int) {
	select {
	case <-windowChanges:
	default:
	}
	// The GTK main thread is the only sender, so there is room now.
	windowChanges <- windowSize{int(width), int(height), maximised != 0}
}

func (h *Host) deliverWindowChanges() {
	for s := range windowChanges {
		if h.OnWindowChange != nil {
			h.OnWindowChange(s.width, s.height, s.maximised)
		}
	}
}

// Present raises the main window. Wayland only allows that with the XDG
// activation token of a user action; pass "" when there is none.
func (h *Host) Present(token string) {
	_ = onMain(func() error {
		c := C.CString(token)
		defer C.free(unsafe.Pointer(c))
		C.wd_present(c)
		return nil
	})
}

// OpenProfile implements browser.Opener.
func (h *Host) OpenProfile(id browser.ProfileID, probe browser.Probe) (browser.Session, error) {
	if probe.Path == "" {
		return nil, errors.New("webkitgtk: profile has no user data folder")
	}
	s := &Session{host: h, profile: id, path: probe.Path, outcome: browser.OpenedClean}
	if _, err := os.Stat(s.dataDir()); err == nil {
		s.outcome = browser.OpenedMemory
	}
	for _, dir := range []string{s.dataDir(), s.cacheDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("webkitgtk: cannot create %s: %w", dir, err)
		}
	}

	h.mu.Lock()
	if h.sessions[id] != nil {
		h.mu.Unlock()
		return nil, fmt.Errorf("webkitgtk: %w: %s", browser.ErrProfileOpen, id)
	}
	h.sessions[id] = s
	// Like on Windows, a session opened behind another one starts hidden.
	show := h.visible && (h.activeID == "" || h.activeID == id)
	h.mu.Unlock()

	if err := onMain(func() error { return s.create(show) }); err != nil {
		h.forget(s)
		return nil, err
	}
	return s, nil
}

func (h *Host) forget(s *Session) {
	h.mu.Lock()
	if h.sessions[s.profile] == s {
		delete(h.sessions, s.profile)
	}
	h.mu.Unlock()
}

func (h *Host) snapshot() []*Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*Session, 0, len(h.sessions))
	for _, s := range h.sessions {
		out = append(out, s)
	}
	return out
}

// CloseAll closes every session.
func (h *Host) CloseAll() error {
	var errs []error
	for _, s := range h.snapshot() {
		errs = append(errs, s.Close())
	}
	return errors.Join(errs...)
}

// UpdateBounds does nothing: GTK lays the sessions out with the window.
func (h *Host) UpdateBounds(width, height int) error { return nil }

// SetVisible hides every session while the frontend owns the content area, and
// restores only the active one afterwards.
func (h *Host) SetVisible(visible bool) error {
	h.mu.Lock()
	h.visible = visible
	h.mu.Unlock()
	return h.applyVisibility()
}

// SetActiveSession makes id the only session shown.
func (h *Host) SetActiveSession(id browser.ProfileID) {
	h.mu.Lock()
	h.activeID = id
	h.mu.Unlock()
	if err := h.applyVisibility(); err != nil {
		log.Printf("webkitgtk: cannot show %s: %v", id, err)
	}
}

func (h *Host) applyVisibility() error {
	return onMain(func() error {
		// Read on the main thread, so concurrent callers settle on the latest state.
		h.mu.Lock()
		visible, active := h.visible, h.activeID
		h.mu.Unlock()
		var shown *Session
		for _, s := range h.snapshot() {
			switch {
			case s.view == nil:
			case visible && s.profile == active:
				shown = s
			default:
				C.wd_view_hide(s.view)
			}
		}
		if shown != nil {
			C.wd_view_show(shown.view)
		}
		return nil
	})
}

// EvalAll runs script in every open session, fire-and-forget.
func (h *Host) EvalAll(script string) {
	for _, s := range h.snapshot() {
		_ = s.eval(script)
	}
}

// EvalOne runs script in the session for id and fails when none is open.
func (h *Host) EvalOne(id browser.ProfileID, script string) error {
	h.mu.Lock()
	s := h.sessions[id]
	h.mu.Unlock()
	if s == nil {
		return fmt.Errorf("webkitgtk: no open session for %s", id)
	}
	return s.eval(script)
}

// ProbeHealth asks every open page whether it still renders content.
func (h *Host) ProbeHealth() { h.EvalAll(healthProbeScript) }

// SetPrivacyDelegate installs the privacy-blur hooks.
func (h *Host) SetPrivacyDelegate(prelude func() string, onWrite func(map[string]any)) {
	h.mu.Lock()
	h.prelude, h.onPrivacyWrite = prelude, onWrite
	h.mu.Unlock()
}

// SetAvatarDelegate installs the profile-photo hook; an empty URI clears it.
func (h *Host) SetAvatarDelegate(onUpdate func(browser.ProfileID, string)) {
	h.mu.Lock()
	h.onAvatarUpdate = onUpdate
	h.mu.Unlock()
}

// SetSendResultDelegate installs the webhook send-result hook.
func (h *Host) SetSendResultDelegate(fn func(browser.ProfileID, string, bool, string, string)) {
	h.mu.Lock()
	h.onSendResult = fn
	h.mu.Unlock()
}

// SetSmartRAMSaver does nothing: the preference selects Chromium flags that
// WebKit has no counterpart for.
func (h *Host) SetSmartRAMSaver(enabled bool) {}

// Session is one account's web view.
type Session struct {
	host    *Host
	profile browser.ProfileID
	path    string
	outcome browser.Outcome

	alive atomic.Bool

	// The fields below are only touched on the GTK main thread.
	view       *C.wd_view
	handle     cgo.Handle
	loadFailed bool
	recoveries int
	// messages carries page messages to one goroutine, so hooks never block
	// GTK and still see messages in the order the page sent them.
	messages chan string
}

func (s *Session) dataDir() string  { return filepath.Join(s.path, "WebKit") }
func (s *Session) cacheDir() string { return filepath.Join(s.path, "Cache") }

// Profile implements browser.Session.
func (s *Session) Profile() browser.ProfileID { return s.profile }

// Path implements browser.Session.
func (s *Session) Path() string { return s.path }

// Outcome implements browser.Session.
func (s *Session) Outcome() browser.Outcome { return s.outcome }

// Alive implements browser.Session.
func (s *Session) Alive() bool { return s.alive.Load() }

// create builds the web view and requests the start page. GTK main thread.
func (s *Session) create(show bool) error {
	label := string(s.profile)
	if s.host.Label != nil {
		if name := s.host.Label(s.profile); name != "" {
			label = name
		}
	}
	s.handle = cgo.NewHandle(s)
	s.messages = make(chan string, 64)
	go s.dispatchMessages(s.messages)

	args := make([]*C.char, 0, 5)
	for _, a := range []string{s.dataDir(), s.cacheDir(), filepath.Join(s.dataDir(), "cookies.sqlite"), s.host.origin, s.host.title + " - " + label} {
		c := C.CString(a)
		defer C.free(unsafe.Pointer(c))
		args = append(args, c)
	}
	s.view = C.wd_view_new(C.uintptr_t(s.handle), args[0], args[1], args[2], args[3], args[4])
	for _, script := range []string{bridgeScript, notificationScript(s.profile, label), avatar.DocumentScript(string(s.profile))} {
		c := C.CString(script)
		C.wd_view_add_script(s.view, c)
		C.free(unsafe.Pointer(c))
	}
	s.alive.Store(true)
	s.load()
	if show {
		C.wd_view_show(s.view)
	}
	log.Printf("webkitgtk: opened %s (%s)", s.profile, s.outcome)
	return nil
}

// load requests the start page. GTK main thread.
func (s *Session) load() {
	c := C.CString(s.host.startURL)
	defer C.free(unsafe.Pointer(c))
	C.wd_view_load(s.view, c)
}

// evalNow runs script in the page. GTK main thread.
func (s *Session) evalNow(script string) {
	c := C.CString(script)
	defer C.free(unsafe.Pointer(c))
	C.wd_view_eval(s.view, c)
}

// withView runs f on the GTK main thread while the session is open.
func (s *Session) withView(f func()) error {
	if !s.Alive() {
		return browser.ErrSessionEnded
	}
	return onMain(func() error {
		if s.view == nil {
			return browser.ErrSessionEnded
		}
		f()
		return nil
	})
}

func (s *Session) eval(script string) error { return s.withView(func() { s.evalNow(script) }) }

// Show implements browser.Session. Nothing is shown while the frontend owns
// the content area; SetVisible brings the active session back.
func (s *Session) Show() error {
	return s.withView(func() {
		s.host.mu.Lock()
		visible := s.host.visible
		s.host.mu.Unlock()
		if visible {
			C.wd_view_show(s.view)
		}
	})
}

// Hide implements browser.Session: the page keeps running in the background.
func (s *Session) Hide() error { return s.withView(func() { C.wd_view_hide(s.view) }) }

// Focus implements browser.Session.
func (s *Session) Focus() error { return s.withView(func() { C.wd_view_focus(s.view) }) }

// Close implements browser.Session. Closing twice is harmless.
func (s *Session) Close() error {
	err := onMain(func() error {
		if s.view == nil {
			return nil
		}
		s.alive.Store(false)
		C.wd_view_destroy(s.view)
		s.view = nil
		s.handle.Delete()
		close(s.messages)
		log.Printf("webkitgtk: closed %s", s.profile)
		return nil
	})
	if err != nil {
		return fmt.Errorf("webkitgtk: cannot close %s: %w", s.profile, err)
	}
	s.host.forget(s)
	return nil
}

// recoverPage reloads a blank or crashed page a bounded number of times; a healthy
// page resets the count. GTK main thread.
func (s *Session) recoverPage(reason string) {
	if s.recoveries >= maxRecoverAttempts {
		log.Printf("webkitgtk: not reloading %s (%s): %d attempts used", s.profile, reason, s.recoveries)
		return
	}
	s.recoveries++
	log.Printf("webkitgtk: reloading %s (%s): attempt %d/%d", s.profile, reason, s.recoveries, maxRecoverAttempts)
	s.load()
}

type pageMessage struct {
	Kind   string         `json:"kind"`
	Values map[string]any `json:"values"`
}

func (s *Session) dispatchMessages(messages <-chan string) {
	for text := range messages {
		var msg pageMessage
		if err := json.Unmarshal([]byte(text), &msg); err != nil {
			continue
		}
		s.handleMessage(msg)
	}
}

// handleMessage routes one page message, with the same kinds the WebView2 host
// understands. The profile comes from the session, never from the page.
func (s *Session) handleMessage(msg pageMessage) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("webkitgtk: %s hook panicked: %v", msg.Kind, r)
		}
	}()
	str := func(key string) string { v, _ := msg.Values[key].(string); return v }
	ok, _ := msg.Values["ok"].(bool)

	h := s.host
	h.mu.Lock()
	onPrivacyWrite, onAvatarUpdate, onSendResult := h.onPrivacyWrite, h.onAvatarUpdate, h.onSendResult
	h.mu.Unlock()

	switch msg.Kind {
	case "notification-click":
		if h.OnNotificationClick != nil {
			h.OnNotificationClick(s.profile)
		}
	case "privacy-blur-set":
		if onPrivacyWrite != nil && msg.Values != nil {
			onPrivacyWrite(msg.Values)
		}
	case "send-result":
		if onSendResult != nil && str("id") != "" {
			onSendResult(s.profile, str("id"), ok, str("error"), str("chat"))
		}
	case "avatar-update":
		if onAvatarUpdate != nil && str("dataUrl") != "" {
			onAvatarUpdate(s.profile, str("dataUrl"))
		}
	case "avatar-clear":
		if onAvatarUpdate != nil {
			onAvatarUpdate(s.profile, "")
		}
	case "health":
		_ = s.withView(func() {
			if ok {
				s.recoveries = 0
			} else {
				s.recoverPage("blank page")
			}
		})
	}
}

// task is a function queued for the GTK main thread. claimed decides between
// running it and giving up on it, so a timed-out call can never run late.
type task struct {
	fn      func() error
	claimed atomic.Bool
	result  chan error
}

// onMain runs f on the GTK main thread and returns its error.
func onMain(f func() error) error {
	if C.wd_on_main_thread() != 0 {
		return f()
	}
	t := &task{fn: f, result: make(chan error, 1)}
	C.wd_post(C.uintptr_t(cgo.NewHandle(t)))
	select {
	case err := <-t.result:
		return err
	case <-time.After(callTimeout):
		if t.claimed.CompareAndSwap(false, true) {
			return errors.New("webkitgtk: the GTK main loop is not responding")
		}
		return <-t.result
	}
}

//export goWdRun
func goWdRun(handle C.uintptr_t) {
	h := cgo.Handle(handle)
	t := h.Value().(*task)
	h.Delete()
	if t.claimed.CompareAndSwap(false, true) {
		t.result <- t.fn()
	}
}

func sessionOf(id C.uintptr_t) *Session { return cgo.Handle(id).Value().(*Session) }

//export goWdMessage
func goWdMessage(id C.uintptr_t, text *C.char) {
	s := sessionOf(id)
	select {
	case s.messages <- C.GoString(text):
	default:
		log.Printf("webkitgtk: dropping a message from %s: too many pending", s.profile)
	}
}

//export goWdLoadStarted
func goWdLoadStarted(id C.uintptr_t) { sessionOf(id).loadFailed = false }

//export goWdLoadFinished
func goWdLoadFinished(id C.uintptr_t) {
	s := sessionOf(id)
	if s.loadFailed {
		return
	}
	s.host.mu.Lock()
	prelude := s.host.prelude
	s.host.mu.Unlock()
	if prelude == nil {
		return
	}
	if script := prelude(); script != "" {
		s.evalNow(script)
	}
}

//export goWdLoadFailed
func goWdLoadFailed(id C.uintptr_t, message *C.char) {
	s := sessionOf(id)
	s.loadFailed = true
	log.Printf("webkitgtk: %s did not load: %s; retrying in %s", s.profile, C.GoString(message), retryDelay)
	time.AfterFunc(retryDelay, func() {
		_ = s.withView(func() {
			if s.loadFailed {
				s.load()
			}
		})
	})
}

//export goWdCrashed
func goWdCrashed(id C.uintptr_t) { sessionOf(id).recoverPage("web process ended") }

// StartTestLoop runs a GTK main loop for tests, which have no Wails window.
// Sessions then open in windows of their own. It reports false when no display
// is available.
func StartTestLoop() bool {
	ready := make(chan bool)
	go func() {
		runtime.LockOSThread()
		if C.wd_test_init() == 0 {
			ready <- false
			return
		}
		ready <- true
		C.wd_test_main()
	}()
	return <-ready
}
