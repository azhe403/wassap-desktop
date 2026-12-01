# Webhook for Sending WhatsApp Messages via Logged-In Session

**Date:** 2026-11-30
**Status:** Proposed
**Scope:** new `internal/webhook`, `internal/config/config.go`, `internal/app/` wiring, `internal/platform/windows/webview2/` (`EvalOne` + `send-result` message), `README.md`, `CHANGELOG.md`. No frontend UI.

## Intent & Why

Wassap Desktop opens a real WhatsApp Web session inside an isolated WebView2 profile per account. Local automation (curl, cron, Home Assistant) should be able to send an outbound message through that already-logged-in session without stealing focus or reimplementing an official WhatsApp Business API integration.

## Goals

- `POST /send` accepts `{account?, to, text}` on `http://127.0.0.1:<port>/send`.
- The selected account's live WebView2 sends `text` to `to` through WhatsApp Web UI automation.
- The response waits up to ~10 s for the page to report success or failure.
- No tokens: the listener is bound to the loopback interface only.

## Non-Goals

- No HTTPS, no CORS, no multi-machine access, no authentication beyond loopback binding.
- No media or group broadcast in v1.
- No new Settings UI in the frontend; `config.json` is enough for now.

## Approaches Considered

1. **In-page JS injection via a targeted `EvalOne` and the existing `MessageCallback` (chosen).** Go receives the HTTP request, evaluates a small script in the target session, and the page posts a `send-result` message back. This mirrors the privacy-blur and avatar bridges.
2. Navigate to `wa.me/<phone>?text=...` and press Enter via Win32 `SendInput`. Rejected: steals focus and is hard to confirm.
3. Page-side polling agent pulling from a local queue. Rejected: cross-origin from `web.whatsapp.com` to localhost hits CORS.

## Design

### Package boundaries

`internal/webhook` must **not** import `internal/app`: `internal/app` imports `internal/webhook`, so the reverse edge would be an import cycle. `internal/webhook` owns the exported `SendResult` type, the `Sender` interface, the sentinel errors, the HTTP server, and the injection script. `internal/app` implements `Sender` and holds `*webhook.Server`. `internal/browser` is the only shared domain package imported by both (for `browser.ProfileID`).

### 1. HTTP webhook server

`internal/webhook/webhook.go`:

- `func New(sender Sender, version string) (*Server, error)` — no `*app.App` or `app.HostController` parameter.
- `type Sender interface { SendViaSession(accountID, to, text string) (SendResult, error); GetActiveAccountID() string }`.
- `POST /send` — JSON body `{account?: string, to: string, text: string}`.
  - `to` is a phone number with country code, e.g. `+6281234567890`.
  - When `account` is omitted, `handleSend` calls `sender.GetActiveAccountID()` (which returns `string`).
  - Success: `200` with `SendResult` JSON `{"ok":true,"account":"...","to":"...","sent_at":"..."}`.
  - `400` for malformed JSON or missing `to`/`text`.
  - `404` when the account does not exist, `503` when the target session is not open, `504` when the page does not report back within ~10 s.
- `GET /` — `200` with `{"ok":true,"service":"wassap-desktop-webhook","version":"<injected version>"}`. The version comes from `New`, not from `main` or a build-flag import.
- `Listen(port int)` binds with `net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))`. `Close()` shuts the server down. Started from `App.startup()` after the Wails context is set, stopped in `shutdown()` before sessions close.

### 2. Config

Add `HTTPPort *int` to `config.AppConfig` with `json:"httpPort,omitempty"`. **Extend the `config.Store` interface** (`internal/config/config.go`) with `GetHTTPPort() (int, error)` and `SetHTTPPort(int) error`; `NewStore` returns `Store`, so a concrete-only method would be unreachable. Default is `17890` when unset, following the `GetSmartRAMSaver` pointer-plus-default pattern.

### 3. Bridge from Go to page

Add `EvalOne(id browser.ProfileID, script string) error` to `HostController` (`internal/app/app.go`) and its `!windows` stub. In `internal/platform/windows/webview2/host.go`, implement it via a locked `sessionByID(id)` lookup and `s.evalScript(script)`; return an error when no session is open.

`App.SendViaSession(accountID, to, text string) (webhook.SendResult, error)` validates the account and session, builds a request ID, registers a channel in `pendingSends`, evaluates `webhook.SendMessageScript(requestID, accountID, to, text)`, and waits up to 10 s.

### 4. Page to Go result

In `permissions_windows.go`, extend `MessageCallback` with `kind: "send-result"`, `values = {id, ok, error}`, and call the host's `onSendResult` hook using the session receiver (`s.host.sendResultHook()`, `s.profile`) — the same pattern as `avatarOnUpdate`. `app.go` installs the hook via `SetSendResultDelegate` and closes the matching `pendingSends` channel.

### 5. JavaScript

`internal/webhook/script.go` holds one exported function with one signature everywhere:

```go
func SendMessageScript(requestID, accountID, to, text string) string
```

It embeds all four values as JSON, opens the chat through the WhatsApp Web search box, fills `contenteditable[data-testid="chat-footer-compose-input"]`, clicks `[data-testid="icon-btn-send-msg"]`, polls for the sent checkmark for up to ~8 s, then posts `{"kind":"send-result","account":...,"values":{"id":...,"ok":...,"error":...}}` through `chrome.webview.postMessage`.

These are **send-automation** DOM targets, not a copy of the privacy-blur selector library. The upstream files under `internal/privacyblur/assets/upstream/` remain byte-identical; no selector from there is duplicated here.

### 6. Errors and result type

`SendResult` is exported and JSON-tagged so `encoding/json` and Wails bindings see its fields:

```go
type SendResult struct {
    OK      bool      `json:"ok"`
    Account string    `json:"account"`
    To      string    `json:"to"`
    SentAt  time.Time `json:"sent_at"`
    ErrMsg  string    `json:"error,omitempty"`
}
```

`internal/webhook` owns sentinel errors `ErrBadRequest`, `ErrAccountNotFound`, `ErrSessionClosed`, and `ErrTimeout`. `App.SendViaSession` returns them (wrapped where useful) and `handleSend` maps them with `errors.Is` to `400`/`404`/`503`/`504`.

## Files Touched

- `internal/webhook/webhook.go`, `webhook_test.go`, `script.go` (new)
- `internal/config/config.go`, `config_test.go`
- `internal/app/app.go`, `app_other.go`, `app_send_test.go` (new). `App.GetActiveAccountID() string` already exists (`app.go:404`) and satisfies `webhook.Sender`; no new method is needed for it.
- `internal/platform/windows/webview2/host.go`, `permissions_windows.go`
- `docs/architecture.md` (add `internal/webhook` to the Package Map)
- `README.md`, `CHANGELOG.md`

## Verification

- `go test ./internal/webhook/... ./internal/app/... ./internal/config/... -count=1` and `go build ./...`.
- `npm --prefix frontend run build` (no frontend change expected).
- A manual curl smoke test is specified in the implementation plan (Task 6); the JS selectors cannot be unit-tested without a live WhatsApp Web page.
