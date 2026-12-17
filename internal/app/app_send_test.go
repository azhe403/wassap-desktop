package app

import (
	"errors"
	"regexp"
	"sync"
	"testing"
	"time"

	"wassap-desktop/internal/browser"
	"wassap-desktop/internal/webhook"
)

type fakeSendHost struct {
	delegate  func(browser.ProfileID, string, bool, string, string)
	evalErr   error
	respond   bool
	resultOK  bool
	resultErr string
	gotScript string
}

var sendIDRe = regexp.MustCompile(`"id"\s*:\s*"([^"]+)"`)

func (f *fakeSendHost) OpenProfile(browser.ProfileID, browser.Probe) (browser.Session, error) {
	return nil, nil
}
func (f *fakeSendHost) CloseAll() error                                        { return nil }
func (f *fakeSendHost) UpdateBounds(int, int) error                            { return nil }
func (f *fakeSendHost) SetVisible(bool) error                                  { return nil }
func (f *fakeSendHost) SetActiveSession(browser.ProfileID)                     {}
func (f *fakeSendHost) EvalAll(string)                                         {}
func (f *fakeSendHost) SetPrivacyDelegate(func() string, func(map[string]any)) {}
func (f *fakeSendHost) SetAvatarDelegate(func(browser.ProfileID, string))      {}
func (f *fakeSendHost) SetSmartRAMSaver(bool)                                  {}
func (f *fakeSendHost) ProbeHealth()                                           {}

func (f *fakeSendHost) SetSendResultDelegate(fn func(browser.ProfileID, string, bool, string, string)) {
	f.delegate = fn
}
func (f *fakeSendHost) EvalOne(id browser.ProfileID, script string) error {
	f.gotScript = script
	if f.evalErr != nil {
		return f.evalErr
	}
	if f.respond && f.delegate != nil {
		m := sendIDRe.FindStringSubmatch(script)
		reqID := ""
		if len(m) == 2 {
			reqID = m[1]
		}
		f.delegate(id, reqID, f.resultOK, f.resultErr, "Test Chat")
	}
	return nil
}

func newSendTestApp(host *fakeSendHost) *App {
	a := &App{
		host:          host,
		activeAccount: "acc1",
		pendingSends:  make(map[string]chan sendOutcome),
		sendLocks:     make(map[string]*sync.Mutex),
	}
	host.SetSendResultDelegate(a.handleSendResult)
	return a
}

func TestSendViaSessionHappyPathUsesActiveAccount(t *testing.T) {
	f := &fakeSendHost{respond: true, resultOK: true}
	a := newSendTestApp(f)
	res, err := a.sendViaSession("", "+62812", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Account != "acc1" || res.To != "+62812" {
		t.Fatalf("unexpected result %+v", res)
	}
	if f.gotScript == "" {
		t.Fatal("host did not receive a script")
	}
}

func TestSendViaSessionPageFailure(t *testing.T) {
	f := &fakeSendHost{respond: true, resultOK: false, resultErr: "chat result not found"}
	a := newSendTestApp(f)
	res, err := a.sendViaSession("acc1", "+62812", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || res.Error != "chat result not found" {
		t.Fatalf("unexpected result %+v", res)
	}
}

func TestSendViaSessionSessionNotOpen(t *testing.T) {
	f := &fakeSendHost{evalErr: errors.New("no open session")}
	a := newSendTestApp(f)
	_, err := a.sendViaSession("acc1", "+62812", "hello")
	if !errors.Is(err, webhook.ErrSessionNotOpen) {
		t.Fatalf("want ErrSessionNotOpen, got %v", err)
	}
}

func TestSendViaSessionTimeout(t *testing.T) {
	old := sendWaitTimeout
	sendWaitTimeout = 20 * time.Millisecond
	defer func() { sendWaitTimeout = old }()

	f := &fakeSendHost{respond: false}
	a := newSendTestApp(f)
	_, err := a.sendViaSession("acc1", "+62812", "hello")
	if !errors.Is(err, webhook.ErrSendTimeout) {
		t.Fatalf("want ErrSendTimeout, got %v", err)
	}
}
