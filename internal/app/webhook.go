package app

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"wassap-desktop/internal/browser"
	"wassap-desktop/internal/config"
	"wassap-desktop/internal/webhook"
)

// sendOutcome is the page's reply for one in-flight webhook send.
type sendOutcome struct {
	ok     bool
	errMsg string
}

// sendWaitTimeout bounds how long sendViaSession waits for the page to report
// back. It is a var so tests can shorten it.
var sendWaitTimeout = 10 * time.Second

// startWebhook runs the localhost /send-message server only when the REST API
// switch is on in config.json. Failures are logged: the desktop app must keep
// running even if the port is busy.
func (a *App) startWebhook() {
	if a.configStore == nil {
		return
	}
	enabled, err := a.configStore.GetRESTAPIEnabled()
	if err != nil {
		log.Printf("webhook: cannot read restApiEnabled, not starting: %v", err)
		return
	}
	if !enabled {
		return
	}
	if err := a.runWebhook(); err != nil {
		log.Printf("webhook: %v", err)
	}
}

// runWebhook binds and serves the webhook regardless of the stored switch. The
// caller decides whether it should run.
func (a *App) runWebhook() error {
	if a.configStore == nil {
		return nil
	}
	port, err := a.configStore.GetHTTPPort()
	if err != nil {
		log.Printf("webhook: cannot read httpPort, using default: %v", err)
		port = config.DefaultHTTPPort
	}
	srv := webhook.NewServer(webhookSender{a: a}, a.build.Version)
	if err := srv.Start(port); err != nil {
		return fmt.Errorf("cannot start on port %d: %w", port, err)
	}
	a.mu.Lock()
	a.webhookServer = srv
	a.mu.Unlock()
	return nil
}

// GetRESTAPIEnabled reports the persisted REST API switch.
func (a *App) GetRESTAPIEnabled() bool {
	if a.configStore == nil {
		return false
	}
	enabled, err := a.configStore.GetRESTAPIEnabled()
	if err != nil {
		log.Printf("webhook: cannot read restApiEnabled: %v", err)
		return false
	}
	return enabled
}

// restAPISwitchMu serializes REST API toggles: the checkbox stays enabled while
// the call is in flight, so a rapid double-toggle could otherwise interleave
// stop/start/persist.
var restAPISwitchMu sync.Mutex

// SetRESTAPIEnabled persists the switch and starts or stops the server now.
// A running server is never stopped to make room for a start that could fail:
// on a failed start the previous state stays intact (the UI reverts its toggle).
func (a *App) SetRESTAPIEnabled(enabled bool) error {
	if a.configStore == nil {
		return fmt.Errorf("config store not initialized")
	}
	restAPISwitchMu.Lock()
	defer restAPISwitchMu.Unlock()

	if enabled {
		a.mu.Lock()
		running := a.webhookServer != nil
		a.mu.Unlock()
		if !running {
			if err := a.runWebhook(); err != nil {
				return err
			}
		}
	} else {
		a.stopWebhook()
	}
	if err := a.configStore.SetRESTAPIEnabled(enabled); err != nil {
		if enabled {
			a.stopWebhook()
		}
		return err
	}
	return nil
}

// GetRESTAPIURL returns the console address while the server runs, else "".
func (a *App) GetRESTAPIURL() string {
	a.mu.Lock()
	srv := a.webhookServer
	a.mu.Unlock()
	if srv == nil {
		return ""
	}
	addr := srv.Addr()
	if addr == "" {
		return ""
	}
	return "http://" + addr + "/"
}

// stopWebhook gracefully stops the localhost /send-message server, if running.
func (a *App) stopWebhook() {
	a.mu.Lock()
	srv := a.webhookServer
	a.webhookServer = nil
	a.mu.Unlock()
	if srv == nil {
		return
	}
	if err := srv.Close(); err != nil {
		log.Printf("webhook: shutdown: %v", err)
	}
}

// webhookSender adapts *App to webhook.Sender. The send entry points stay
// unexported on App so Wails does not also expose them as frontend bindings.
type webhookSender struct{ a *App }

func (s webhookSender) SendMessage(accountID, to, text string) (webhook.Result, error) {
	return s.a.sendViaSession(accountID, to, text)
}

// Accounts lists the configured accounts for the docs dropdown (GET /accounts).
func (s webhookSender) Accounts() []webhook.AccountOption {
	if s.a.accountSvc == nil {
		return nil
	}
	accounts, err := s.a.accountSvc.List()
	if err != nil {
		log.Printf("webhook: cannot list accounts: %v", err)
		return nil
	}
	out := make([]webhook.AccountOption, 0, len(accounts))
	for _, a := range accounts {
		out = append(out, webhook.AccountOption{ID: a.ID, Name: a.Name})
	}
	return out
}

// sendViaSession sends text to to through the account's live WhatsApp Web
// session by injecting the send script and waiting for the page to report back.
func (a *App) sendViaSession(accountID, to, text string) (webhook.Result, error) {
	accountID = strings.TrimSpace(accountID)
	to = strings.TrimSpace(to)
	if accountID == "" {
		accountID = a.GetActiveAccountID()
	}
	if accountID == "" {
		return webhook.Result{To: to, Error: "no active account"}, fmt.Errorf("%w: no active account", webhook.ErrAccountNotFound)
	}
	if a.accountSvc != nil {
		if _, err := a.accountSvc.Get(accountID); err != nil {
			return webhook.Result{Account: accountID, To: to, Error: fmt.Sprintf("account %s not found", accountID)},
				fmt.Errorf("%w: %s", webhook.ErrAccountNotFound, accountID)
		}
	}
	if a.host == nil {
		return webhook.Result{Account: accountID, To: to, Error: "no session host"}, webhook.ErrSessionNotOpen
	}
	if a.manager != nil && !a.manager.IsOpen(accountID) {
		return webhook.Result{Account: accountID, To: to, Error: "session not open"},
			fmt.Errorf("%w: %s", webhook.ErrSessionNotOpen, accountID)
	}

	unlock := a.lockSend(accountID)
	defer unlock()

	reqID, err := newSendRequestID()
	if err != nil {
		return webhook.Result{Account: accountID, To: to, Error: err.Error()}, err
	}
	ch := make(chan sendOutcome, 1)
	a.registerPending(reqID, ch)
	defer a.unregisterPending(reqID)

	script := webhook.SendMessageScript(reqID, accountID, to, text)
	if err := a.host.EvalOne(browser.ProfileID(accountID), script); err != nil {
		log.Printf("webhook: eval for account %s failed: %v", accountID, err)
		return webhook.Result{Account: accountID, To: to, Error: "session not open"},
			fmt.Errorf("%w: %v", webhook.ErrSessionNotOpen, err)
	}

	select {
	case out := <-ch:
		if !out.ok {
			if out.errMsg == "" {
				out.errMsg = webhook.ErrSendFailed.Error()
			}
			return webhook.Result{Account: accountID, To: to, Error: out.errMsg}, nil
		}
		return webhook.Result{
			OK:      true,
			Account: accountID,
			To:      to,
			SentAt:  time.Now().UTC().Format(time.RFC3339),
		}, nil
	case <-time.After(sendWaitTimeout):
		return webhook.Result{Account: accountID, To: to, Error: "send timed out"}, webhook.ErrSendTimeout
	}
}

// handleSendResult is the page delegate for "send-result" messages. It
// completes the pending HTTP request with the same id.
func (a *App) handleSendResult(profile browser.ProfileID, reqID string, ok bool, errMsg string, chat string) {
	log.Printf("webhook: send result account=%s id=%s ok=%v chat=%q err=%q", profile, reqID, ok, chat, errMsg)
	a.completeSend(reqID, ok, errMsg)
}

func (a *App) registerPending(reqID string, ch chan sendOutcome) {
	a.pendingSendsMu.Lock()
	defer a.pendingSendsMu.Unlock()
	if a.pendingSends == nil {
		a.pendingSends = make(map[string]chan sendOutcome)
	}
	a.pendingSends[reqID] = ch
}

func (a *App) unregisterPending(reqID string) {
	a.pendingSendsMu.Lock()
	defer a.pendingSendsMu.Unlock()
	delete(a.pendingSends, reqID)
}

func (a *App) completeSend(reqID string, ok bool, errMsg string) {
	a.pendingSendsMu.Lock()
	ch := a.pendingSends[reqID]
	delete(a.pendingSends, reqID)
	a.pendingSendsMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- sendOutcome{ok: ok, errMsg: errMsg}:
	default:
	}
}

// lockSend serializes sends for one account: the page automation types into a
// single visible chat, so two concurrent sends to the same session would race.
func (a *App) lockSend(accountID string) func() {
	a.sendLocksMu.Lock()
	if a.sendLocks == nil {
		a.sendLocks = make(map[string]*sync.Mutex)
	}
	mu, ok := a.sendLocks[accountID]
	if !ok {
		mu = &sync.Mutex{}
		a.sendLocks[accountID] = mu
	}
	a.sendLocksMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func newSendRequestID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("webhook: request id: %w", err)
	}
	return "send-" + hex.EncodeToString(b[:]), nil
}
