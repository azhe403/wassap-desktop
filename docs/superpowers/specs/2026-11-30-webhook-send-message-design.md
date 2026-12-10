# Webhook for Sending WhatsApp Messages via Logged-In Session

**Date:** 2026-11-30
**Status:** Proposed
**Scope:** new `internal/webhook`, `internal/config/config.go`, `internal/app/` wiring, `internal/platform/windows/webview2/` (`EvalOne` + `send-result` message), `README.md`, `CHANGELOG.md`. No frontend UI.

## Intent & Why

Wassap Desktop opens a real WhatsApp Web session inside an isolated WebView2 profile per account. Local automation (curl, cron, Home Assistant) should be able to send an outbound message through that already-logged-in session without stealing focus or reimplementing an official WhatsApp Business API integration.

## Goals

- `POST /send-message` accepts `{account, to, text}` on `http://127.0.0.1:<port>/send-message`.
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

`internal/webhook` must **not** import `internal/app`: `internal/app` imports `internal/webhook`, so the reverse edge would be an import cycle. `internal/webhook` owns the exported `Result` type, the `Sender` interface, the sentinel errors, the HTTP server, and the injection script. `internal/app` implements `Sender` and holds `*webhook.Server`. `internal/browser` is the only shared domain package imported by both (for `browser.ProfileID`).

### 1. HTTP webhook server

`internal/webhook/webhook.go`:

- `func NewServer(sender Sender, version string) *Server` — no `*app.App` or `app.HostController` parameter. The router is Chi (`github.com/go-chi/chi/v5`), which stays on `net/http` handlers.
- `type Sender interface { SendMessage(accountID, to, text string) (Result, error) }`.
- `POST /send-message` — JSON body `{account: string, to: string, text: string}`.
  - `to` is a phone number with country code, e.g. `+6281234567890`.
  - `account` is required (the console's dropdown lists ids from `GET /accounts`); `App.sendViaSession` still falls back to the active account internally when called with an empty id.
  - Success: `200` with `Result` JSON `{"ok":true,"account":"...","to":"...","sentAt":"..."}`.
  - `400` for malformed JSON or missing `account`/`to`/`text`.
  - `404` when the account does not exist, `503` when the target session is not open, `504` when the page does not report back within ~10 s, `502` when the page reports a send failure.
- `GET /health` — `200` with `{"ok":true,"service":"wassap-desktop-webhook","version":"<injected version>"}`. The version comes from `NewServer`, not from `main` or a build-flag import.
- `GET /openapi.json` and `GET /openapi.yaml` serve the OpenAPI 3.1 description of these routes (JSON is valid YAML 1.2, so both return the same bytes with different `Content-Type`). `GET /` serves the console: a self-contained try-it page with no CDN, usable offline against the same localhost server. The console is intentionally not part of the OpenAPI document. `openapi.go` owns this surface, and `TestOpenAPIDocumentsEveryRoute` cross-checks the documented paths against the chi router so the two cannot drift silently. **2026-12-07 decision:** the OpenAPI/console surface is kept and documented here (the earlier version of this spec omitted it).
- `Start(port int)` binds with `net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))` and serves in the background. `Close()` shuts the server down. Started from `App.startup()` after the Wails context is set, stopped in `shutdown()` before sessions close.

### 2. Config

Add `HTTPPort *int` to `config.AppConfig` with `json:"httpPort,omitempty"`. **Extend the `config.Store` interface** (`internal/config/config.go`) with `GetHTTPPort() (int, error)` and `SetHTTPPort(int) error`; `NewStore` returns `Store`, so a concrete-only method would be unreachable. Default is `17890` when unset, following the `GetSmartRAMSaver` pointer-plus-default pattern.

The server is opt-in: `RESTAPIEnabled *bool` (`restApiEnabled`, default false) plus `GetRESTAPIEnabled`/`SetRESTAPIEnabled` on the store. `App.startWebhook` starts nothing unless it is on. The bound methods `GetRESTAPIEnabled`, `SetRESTAPIEnabled(bool)` (starts/stops the server immediately; the setting is saved only after a successful start) and `GetRESTAPIURL` (console address while running) back the dedicated **Settings → REST API** section: when the toggle is on it shows the console address as a link plus a Copy button with a clipboard fallback. **2026-12-10 decision:** the link opens the console in its own in-app WebView2 window through the `OpenConsoleWindow` binding (profile `rest-api-console` under the data dir), not in the system browser; the copy button hands over the plain address for external use.

### 3. Bridge from Go to page

Add `EvalOne(id browser.ProfileID, script string) error` to `HostController` (`internal/app/app.go`) and its `!windows` stub. In `internal/platform/windows/webview2/host.go`, implement it via a locked `sessionByID(id)` lookup and `s.evalScript(script)`; return an error when no session is open.

`App.sendViaSession(accountID, to, text string) (webhook.Result, error)` validates the account and session, builds a request ID, registers a channel in `pendingSends`, evaluates `webhook.SendMessageScript(requestID, accountID, to, text)`, and waits up to 10 s. It stays unexported so Wails does not expose it as a frontend binding; the `webhookSender` adapter in `app/webhook.go` implements `webhook.Sender`. Sends for one account are serialized by a per-account lock (`sendLocks`), because the page automation types into one visible chat at a time. `EvalOne` propagates a delivery error (dead session or no browser), which maps to `503` instead of a 10 s wait ending in `504`.

### 4. Page to Go result

In `permissions_windows.go`, extend `MessageCallback` with `kind: "send-result"`, `values = {id, ok, error, chat}`, and call the host's `onSendResult` hook using the session receiver (`s.host.sendResultHook()`, `s.profile`) — the same pattern as `avatarOnUpdate`. The hook signature is `func(browser.ProfileID, string, bool, string, string)`; `chat` is the opened conversation's header, used only for logging and diagnosis. `app.go` installs the hook via `SetSendResultDelegate` and completes the matching `pendingSends` channel.

### 5. JavaScript

`internal/webhook/script.go` holds one exported function with one signature everywhere:

```go
func SendMessageScript(requestID, accountID, to, text string) string
```

It embeds all four values as JSON, opens the chat through the WhatsApp Web search box (matching the target number against the row's phone/title area; results under the "Messages" section are ignored; a single unambiguous result may be opened), fills the composer (`[data-testid="chat-footer-compose-input"]` first, then the current lexical-editor selectors scoped to `#main` so the search box is never typed into), verifies the opened chat before typing (phone JID from message `data-id` first, then header number, then header-vs-row title), and sends via the send button or Enter. It then polls for the sent checkmark (`msg-check`/`msg-dblcheck`/`msg-dblcheck-ack`). An emptied composer alone is not success immediately: it is also what an offline or stuck message looks like, so the checkmark is preferred; if the composer stays empty for 3 s without a checkmark, the script reports `ok:true` with the note `checkmark not observed` (the message left the composer) instead of a failure that would make automation resend and duplicate it. It finally posts `{"kind":"send-result","account":...,"values":{"id":...,"ok":...,"error":...,"chat":...}}` through `chrome.webview.postMessage`.

These are **send-automation** DOM targets, not a copy of the privacy-blur selector library. The upstream files under `internal/privacyblur/assets/upstream/` remain byte-identical; no selector from there is duplicated here.

### 6. Errors and result type

`Result` is exported and JSON-tagged so `encoding/json` sees its fields:

```go
type Result struct {
    OK      bool   `json:"ok"`
    Account string `json:"account,omitempty"`
    To      string `json:"to,omitempty"`
    SentAt  string `json:"sentAt,omitempty"` // RFC3339; a string, not time.Time
    Error   string `json:"error,omitempty"`
}
```

`SentAt` is an RFC3339 string because this is a plain HTTP payload, not a Wails binding.

`internal/webhook` owns sentinel errors `ErrAccountNotFound`, `ErrSessionNotOpen`, `ErrSendTimeout`, and `ErrSendFailed`. `App.sendViaSession` returns them (wrapped where useful) and `handleSendMessage` maps them with `errors.Is` to `404`/`503`/`504`; a page-reported failure (`ok:false`, no error) maps to `502`. `ErrSendFailed` is the default error text for that `502` path; it is not returned as a Go error, so it has no `errors.Is` case.

## Files Touched

- `internal/webhook/webhook.go`, `webhook_test.go`, `script.go`, `openapi.go` (new)
- `go.mod`, `go.sum` (`github.com/go-chi/chi/v5`)
- `internal/config/config.go`, `config_httpport_test.go` (new)
- `internal/app/app.go`, `app_other.go`, `webhook.go` (new), `app_send_test.go` (new), `app_privacy_test.go`. `App.GetActiveAccountID() string` already exists and is used internally by `sendViaSession` (which stays unexported so Wails does not bind it) when `account` is empty.
- `internal/platform/windows/webview2/host.go`, `permissions_windows.go`, `host_eval_one_test.go` (new)
- `docs/architecture.md` (add `internal/webhook` to the Package Map)
- `README.md`, `CHANGELOG.md`

## Verification

- `go test ./internal/webhook/... ./internal/app/... ./internal/config/... -count=1` and `go build ./...`.
- `npm --prefix frontend run build` (no frontend change expected).
- A manual curl smoke test is specified in the implementation plan (Task 6); the JS selectors cannot be unit-tested without a live WhatsApp Web page.
