# Webhook /send-message — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Let local automation send a WhatsApp message through an already-open account session via a localhost `POST /send-message`.

**Architecture:** `internal/webhook` owns the HTTP server, the exported `SendResult`, sentinel errors, and the injection script. `internal/app` implements `webhook.Sender` (`SendViaSession` plus the existing `GetActiveAccountID`) and holds `*webhook.Server`. The WebView2 host gains `EvalOne` for targeted evaluation and a `send-result` message hook. No `internal/webhook → internal/app` import edge exists.

**Tech Stack:** Go stdlib `net/http`, `net`, `strconv`, `encoding/json`, `errors`, `sync`, `time`; Wails v2 bindings; WebView2 `MessageCallback` + `chrome.webview.postMessage`.

**Spec:** `docs/superpowers/specs/2026-11-30-webhook-send-message-design.md`

> **2026-12-07 sync note:** the shipped API differs from some step snippets below. The spec is authoritative. Actual names: `webhook.Result` (not `SendResult`), `Sender.SendMessage` (not `SendViaSession`), `webhook.NewServer` / `(*Server).Start` (not `New` / `Listen`), sentinels `ErrAccountNotFound`, `ErrSessionNotOpen`, `ErrSendTimeout`, `ErrSendFailed`, a 5-argument send-result hook with `chat`, and extra `GET /openapi.json`, `/openapi.yaml` routes backed by `openapi.go` (the console try-it page lives at `/` and is not in the OpenAPI document).

## Global Constraints

- `internal/webhook` must not import `internal/app`. It may import `internal/browser` for `browser.ProfileID`.
- `SendResult` and `SendMessageScript` have exactly one signature each, shared by spec and plan.
- Selectors for send automation live only in `internal/webhook/script.go`. Never touch `internal/privacyblur/assets/upstream/`; those files stay byte-identical.
- Listener binds to `127.0.0.1` only. No auth token, no CORS, no HTTPS in v1.
- Every commit: run `git status --short`, stage only files named in that task, keep hooks enabled, never `--no-verify`. One logical change per commit; no artificial delays.
- Task order is mandatory: the webhook package (Task 3) must exist before the app wiring (Task 4) can compile.

## Review Focus

- Import cycle would break `go build ./...` — pinned by the `Sender` interface in Task 3.
- All-string argument shuffling in `SendMessageScript` would silently misroute — pinned by one signature and a test in Task 3.
- Unexported result fields marshal to `{}` and fail Wails binding — pinned by exported `SendResult` in Task 3.
- Error-to-status mapping must distinguish 400/404/503/504 — pinned by sentinels in Task 3 and mapping in Task 5.
- Closing a result channel without sending yields a zero `SendResult` — pinned by the buffered send in Task 4.
- `config.Store` is an interface returned by `NewStore`; adding methods only to `JSONStore` would not compile — pinned in Task 1.

---

### Task 1: Config `httpPort`

**Files:** `internal/config/config.go`, `internal/config/config_test.go`

**Interfaces:**
- Produces: `config.Store.GetHTTPPort() (int, error)`, `config.Store.SetHTTPPort(int) error`.

- [ ] **Step 1:** Add `HTTPPort *int` with `json:"httpPort,omitempty"` to `AppConfig`. Add both methods to the **`Store` interface** (`internal/config/config.go:124`) and implement them on `JSONStore`, defaulting to `17890` when unset (follow `GetSmartRAMSaver`).

- [ ] **Step 2:** Add to `config_test.go`:

```go
func TestGetHTTPPort_Default(t *testing.T) {
    s := NewStore(t.TempDir() + "/config.json")
    p, err := s.GetHTTPPort()
    if err != nil { t.Fatal(err) }
    if p != 17890 { t.Fatalf("want 17890, got %d", p) }
}

func TestSetHTTPPort_Roundtrip(t *testing.T) {
    s := NewStore(t.TempDir() + "/config.json")
    if err := s.SetHTTPPort(4321); err != nil { t.Fatal(err) }
    p, _ := s.GetHTTPPort()
    if p != 4321 { t.Fatalf("want 4321, got %d", p) }
}
```

- [ ] **Step 3:** `go test ./internal/config/...` → PASS.

- [ ] **Step 4:** Commit: `feat(config): add httpPort to config store`.

---

### Task 2: Host `EvalOne` + `onSendResult`

**Files:** `internal/app/app.go`, `internal/app/app_other.go`, `internal/platform/windows/webview2/host.go`, `internal/platform/windows/webview2/permissions_windows.go`

**Interfaces:**
- Produces: `HostController.EvalOne(id browser.ProfileID, script string) error`; `HostController.SetSendResultDelegate(func(browser.ProfileID, string, bool, string))`.

- [ ] **Step 1:** Add both methods to `HostController` in `internal/app/app.go:32`. In `app_other.go`, stub `EvalOne` with `errors.New("platform not supported")`, and a no-op `SetSendResultDelegate`.

- [ ] **Step 2:** In `host.go`, add field `onSendResult func(browser.ProfileID, string, bool, string)` guarded by `h.mu`, plus `SetSendResultDelegate(...)` and accessor `sendResultHook()`. Implement:

```go
func (h *Host) EvalOne(id browser.ProfileID, script string) error {
    h.mu.Lock()
    var target *Session
    for _, s := range h.sessions { if s.profile == id { target = s } }
    h.mu.Unlock()
    if target == nil { return fmt.Errorf("no open session for %s", id) }
    target.evalScript(script)
    return nil
}
```

- [ ] **Step 3:** In `permissions_windows.go`'s `MessageCallback`, add a `case "send-result"` using the **session receiver** `s` (as `avatarOnUpdate` does):

```go
case "send-result":
    reqID, _ := values["id"].(string)
    ok, _ := values["ok"].(bool)
    errMsg, _ := values["error"].(string)
    hook := s.host.sendResultHook()
    if hook != nil && reqID != "" {
        go func() {
            defer func(){ if r := recover(); r != nil { log.Printf("webview2: send-result hook panicked: %v", r) } }()
            hook(s.profile, reqID, ok, errMsg)
        }()
    }
```

- [ ] **Step 4:** `go build ./...` → PASS.

- [ ] **Step 5:** Commit: `feat(webview2): add targeted EvalOne and send-result hook`.

---

### Task 3: Webhook HTTP layer

**Files:** `internal/webhook/webhook.go`, `script.go`, `webhook_test.go` (new)

**Interfaces:**
- Produces: exported `webhook.SendResult`, `webhook.Sender`, sentinel errors, `webhook.New`, `(*Server).Listen(port int)`, `(*Server).Close()`, `webhook.SendMessageScript(requestID, accountID, to, text string) string`.

- [ ] **Step 1:** Define in `webhook.go`:

```go
type SendResult struct {
    OK      bool      `json:"ok"`
    Account string    `json:"account"`
    To      string    `json:"to"`
    SentAt  time.Time `json:"sent_at"`
    ErrMsg  string    `json:"error,omitempty"`
}

type Sender interface {
    SendViaSession(accountID, to, text string) (SendResult, error)
    GetActiveAccountID() string
}

func New(sender Sender, version string) (*Server, error)
func (s *Server) Listen(port int) error
func (s *Server) Close() error
```

`Server` stores `sender`, `version`, `*http.ServeMux`, `*http.Server` — **no `*app.App` field**. `Listen` uses `net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))`.

Define sentinels `ErrBadRequest`, `ErrAccountNotFound`, `ErrSessionClosed`, `ErrTimeout` in this package.

- [ ] **Step 2:** In `script.go`, define exactly `func SendMessageScript(requestID, accountID, to, text string) string`. Embed all four as JSON, open chat via search box, fill `contenteditable[data-testid="chat-footer-compose-input"]`, click `[data-testid="icon-btn-send-msg"]`, poll ~500 ms up to ~8 s for the sent checkmark, then post `{kind:'send-result', account, values:{id, ok, error}}` through `chrome.webview.postMessage`. All send-automation selectors live here; upstream privacy-blur files remain untouched.

- [ ] **Step 3:** In `webhook_test.go`, define a fake `Sender` implementing the interface. Cover: happy path, missing `to`, unknown account, closed session, timeout, and `GET /` body/version. Assert JSON has `ok`, `account`, `to`, `sent_at` — never `{}`.

- [ ] **Step 4:** `go test ./internal/webhook/...` → PASS. Commit: `feat(webhook): add localhost send server and script`.

---

### Task 4: App `pendingSends` + `SendViaSession`

**Files:** `internal/app/app.go`, `internal/app/app_send_test.go` (new)

**Interfaces:**
- Consumes: `webhook.SendResult`, `webhook.ErrAccountNotFound`, `webhook.ErrSessionClosed`, `webhook.ErrTimeout`, `HostController.EvalOne` (Task 2).
- Produces: `App.SendViaSession(accountID, to, text string) (webhook.SendResult, error)`; `App.completeSend(reqID string, success bool, errMsg string)`. `App.GetActiveAccountID() string` already exists at `app.go:404` and satisfies `webhook.Sender`; no new method is needed.

- [ ] **Step 1:** Add to `App`: `pendingSendsMu sync.Mutex` and `pendingSends map[string]chan webhook.SendResult`. Initialize the map in `New` and register the host delegate once:

```go
a.host.SetSendResultDelegate(func(_ browser.ProfileID, reqID string, success bool, errMsg string) {
    a.completeSend(reqID, success, errMsg)
})
```

- [ ] **Step 2:** Implement `SendViaSession`: validate the account (`ErrAccountNotFound`) and open session (`ErrSessionClosed`), create `reqID`, register `make(chan webhook.SendResult, 1)`, call `a.host.EvalOne(id, webhook.SendMessageScript(reqID, string(id), to, text))`, then `select` on the channel or `time.After(10*time.Second)` returning `webhook.ErrTimeout`. `completeSend` must **send a value before closing** under the mutex:

```go
ch, found := a.pendingSends[reqID]
if !found { return }
ch <- webhook.SendResult{OK: success, ErrMsg: errMsg, SentAt: time.Now()}
close(ch)
delete(a.pendingSends, reqID)
```

`SendViaSession` then fills `Account` and `To` on the received result before returning.

- [ ] **Step 3:** Test `internal/app/app_send_test.go` — construct `App` with an initialized `pendingSends` map, register a buffered channel manually, call `completeSend`, then assert `OK`, `ErrMsg`, and non-zero `SentAt` from the received value. No host or `stubHost` needed; this exercises the seam directly and is cross-platform.

- [ ] **Step 4:** `go test ./internal/app/...` → PASS. Commit: `feat(app): add SendViaSession and send-result completion`.

---

### Task 5: Mapping, wiring, docs

**Files:** `internal/app/app.go`, `internal/webhook/webhook.go`, `docs/architecture.md`, `README.md`, `CHANGELOG.md`

- [ ] **Step 1:** In `handleSendMessage`, map with `errors.Is`: `ErrAccountNotFound`→404, `ErrSessionNotOpen`→503, `ErrSendTimeout`→504; page-reported `ok:false` → 502. Write `Result` as JSON on success. `GET /` returns `{"ok":true,"service":"wassap-desktop-webhook","version":"<injected>"}`.

- [ ] **Step 2:** In `App.startup(ctx)` after the Wails context is set:

```go
port, err := a.configStore.GetHTTPPort()
if err != nil { log.Printf("webhook: cannot read httpPort: %v", err) } else {
    srv, err := webhook.New(a, a.build.Version)
    if err != nil { log.Printf("webhook: init failed: %v", err) } else { a.webhook = srv; go srv.Listen(port) }
}
```

`a.build` is the existing `VersionInfo` field on `App` (`app.go:49`); `a.build.Version` is the string — there is no `buildVersion` identifier. In `shutdown(ctx)`, call `srv.Close()` before sessions close.

- [ ] **Step 3:** Add `internal/webhook` to the Package Map in `docs/architecture.md` (Package Map enumerates every internal package). Add a README "Local Webhook" section with curl example and caveats, plus one CHANGELOG line.

- [ ] **Step 4:** `go build ./... && go test ./...` → PASS. Commit: `docs: document local send webhook and wire startup`.

---

### Task 6: Manual verification (user runs this)

**Files:** none.

- [ ] **Step 1:** Start the app (`go run .` or `wails dev`) and confirm the active account session is open.
- [ ] **Step 2:** Run:

```bash
curl -X POST http://127.0.0.1:17890/send-message \
  -H 'Content-Type: application/json' \
  -d '{ "to": "<your-phone>", "text": "test from webhook" }'
```

- [ ] **Step 3:** Expect the message in WhatsApp Web and `200 {"ok":true,...}`. A `504` means the DOM selectors in `script.go` need updating for that WhatsApp Web version.
