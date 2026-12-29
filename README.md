# Wassap Desktop

A multi-account WhatsApp Web desktop application built with **Wails v2.17.0**, **Go**, and **Vanilla HTML/CSS/JS** for Windows and Linux, using native **WebView2** and **WebKitGTK** engine bindings for fully isolated, persistent browser profiles.

## Features

- **Multi-account switching**: Manage multiple WhatsApp Web accounts inside a single desktop window.
- **Native profile isolation**: Each account keeps its cookies, storage and cache in its own folder (`~/.local/share/wassap-desktop/profiles/<id>/EBWebView`, the same path on both platforms).
- **Single main window architecture**: Account switching happens inside the existing Wails window using embedded native web views (WebView2 `WS_CHILD` windows on Windows, WebKitGTK widgets on Linux) — no separate top-level desktop windows, iframes, or reverse proxies.
- **Persistent active account state**: Last active account is automatically restored when the app restarts.
- **Start at login** (optional, Windows only): registers the app in the current user's Run key so it launches with Windows; off by default and unavailable in development builds.
- **Disk guard** (optional, Windows only): hourly best-effort cache cleanup above 90% disk usage.
- **Local REST API** (optional): a localhost webhook for sending messages through the open session.

See [Supported Platforms](#supported-platforms) for what differs on Linux.

## Architecture

- **Pecut 1**: Single WhatsApp Web session with persistent storage.
- **Pecut 2**: Proof of concept for multi-account profile isolation using separate WebView2 User Data Folders.
- **Pecut 3**: Account management backend (domain model, validation, JSON persistence, Wails bindings).
- **Pecut 4**: Account Switcher UI — vertical sidebar, desktop-first modal dialogs, embedded native WebView2 switching.
- **Linux host**: `internal/platform/linux/webkitgtk` implements the same session host with WebKitGTK, drawn over the content area of the Wails window.

## Directory Layout

```text
~/.local/share/wassap-desktop/
├── accounts.json                  # Account metadata (atomic JSON writes)
├── profiles/
│   └── <ulid>/
│       ├── EBWebView/             # Isolated browser storage per account
│       └── profile.lock
├── profiles.json                  # Profile manifest
└── EBWebView/                     # Legacy Pecut 1 shared profile (untouched)

~/.config/wassap-desktop/
└── config.json                    # Application settings (activeAccountId)
```

## Installing

Download the file for your platform from the [Releases](https://github.com/azhe403/wassap-desktop/releases) page.

- **Windows**: run `wassap-desktop-windows-amd64.exe` (or `-arm64.exe`).
- **Linux**: downloaded files are not executable, so allow the binary to run first:

  ```bash
  sudo apt-get install libgtk-3-0 libwebkit2gtk-4.1-0   # Debian/Ubuntu; often already installed
  chmod +x wassap-desktop-linux-amd64
  ./wassap-desktop-linux-amd64
  ```

  Later versions can be installed from **Settings → Software Update**, which keeps the permission. Keep the file in a folder you can write to, such as `~/.local/bin`.

  On its first start the app adds itself to your application list, and updates that entry when you move the file. To remove it, delete the file and:

  ```bash
  rm ~/.local/share/applications/io.github.azhe403.WassapDesktop.desktop
  rm ~/.local/share/icons/hicolor/512x512/apps/io.github.azhe403.WassapDesktop.png
  ```

## Building and Running

You need Go 1.26, Node.js 20 or newer, and the Wails CLI:

```bash
go install github.com/wailsapp/wails/v2/cmd/wails@v2.17.0
```

### Windows

```bash
wails dev      # development, with live reload
wails build    # production binary in build/bin/
```

### Linux

Install the compiler and the GTK and WebKitGTK headers (Debian/Ubuntu names):

```bash
sudo apt-get install build-essential pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev
```

Then build with the `webkit2_41` tag, which selects WebKitGTK 4.1:

```bash
WAILS_DEV_ALLOWED_HOSTS=wails.localhost wails dev -tags webkit2_41
wails build -tags webkit2_41
```

Without `WAILS_DEV_ALLOWED_HOSTS`, the Wails dev server rejects a request from the app's own window.

Only one instance runs at a time: close an installed copy first, or `wails dev` exits as soon as it starts.

### Legacy Pecut 1 Mode

Start the built binary with `--pecut1` for a single WhatsApp session without account management.

## Updating

Wassap Desktop can check the [GitHub Releases](https://github.com/azhe403/wassap-desktop/releases) page for newer builds and apply them in place — no reinstall needed.

- **Auto-update is OFF by default.** Nothing is downloaded unless you turn it on in **Settings → Software Update** when you want it.
- **Channels:** `Stable` (default) follows tagged releases (`v*`); `Nightly` follows `main` and may break things. Switching channels never downgrades the app — an update is offered only when the channel's build contains commits your running build does not.
- **Applying an update:** when a newer build is found, enable **Auto-update** (or click **Update**), then click **Restart to update** when it has downloaded. The app swaps the binary and relaunches itself. Until you click, nothing changes.
- **Windows and Linux (amd64) only.** On macOS, download new versions by hand. On Linux, builds older than this feature need one last manual download.
- **Versions ≤ v0.1.0 have no updater** and don't know about this feature; their first update is a manual download from the Releases page. Every release after that can update itself.
- Development builds (no version stamp) disable the updater entirely.
- **Version and build date:** Settings → Software Update shows the installed and available version with their build/publish dates side by side when an update exists; the About row shows the installed build date. Dates are UTC.

## Testing

Build the frontend first; the Go binary embeds `frontend/dist`.

```bash
cd frontend && npm ci && npm run build && cd ..
```

```bash
# Windows
go test ./...

# Linux: session tests need a display, so give them a virtual one
GDK_BACKEND=x11 dbus-run-session xvfb-run -a go test -tags webkit2_41 ./...
```

## Privacy Blur

Wassap Desktop can blur sensitive WhatsApp content until you hover it — names, profile photos, message previews, bubbles, stickers, media and the typing field — via **Settings → Privacy Blur** or the shield button in the sidebar (`Alt+/` toggles in a chat). Everything runs locally; nothing is sent anywhere. An optional **Automatic schedule** turns blur on/off at set times, with one or more time ranges per day, on chosen days (Weekday/Weekend/Custom).

## Local Webhook (Send Messages over HTTP)

Wassap Desktop ships a localhost-only webhook so local automation can send a message through the app's already-logged-in WhatsApp Web session.

- **Off by default.** Enable it in **Settings → REST API** (or set `restApiEnabled` in `~/.config/wassap-desktop/config.json`). When enabled, that section shows the console address as a clickable link (opens in a new browser window) with a Copy button.
- Endpoint: `POST http://127.0.0.1:<port>/send-message`
- Default port: `17890`. Change it with `httpPort` in `~/.config/wassap-desktop/config.json`.
- Body: `{ "account": "<account-id>", "to": "+6281234567890", "text": "hello" }`. All three fields are required; `GET /accounts` lists the account ids.

```bash
curl -X POST http://127.0.0.1:17890/send-message \
  -H 'Content-Type: application/json' \
  -d '{ "account": "account-a", "to": "+6281234567890", "text": "hello from webhook" }'
```

The target account's session must already be open in the app. The webhook waits up to ~10 seconds for WhatsApp Web to confirm the send and returns JSON (`ok`, `account`, `to`, `sentAt`); failures map to `400` (bad request), `404` (unknown account), `503` (session not open), `504` (timeout), or `502` (page reported a send failure). The console try-it page is served at `/`; `GET /health` is a health check and `GET /openapi.json` (also `/openapi.yaml`) serves the OpenAPI spec.

## Credits

The privacy blur engine is adapted from **WhatsApp Privacy Blur** by Nyihui —
[Firefox Add-on](https://addons.mozilla.org/en-US/firefox/addon/whatsapp-privacy-blur/) · [source](https://github.com/Nyihui/WhatsappPrivacyBlur-Extension) — MIT licensed.
Its selector library and blur engine are vendored **unmodified** under `internal/privacyblur/assets/upstream/` (v3.2.1 @ `dcbab84`); Wassap Desktop adds its own adapter (`assets/adapter.js`) and native controls instead of the add-on's in-page panel.

## Supported Platforms

- **Windows 10/11** with the WebView2 Runtime installed.
- **Linux** on X11 or Wayland, with GTK 3 and WebKitGTK 4.1 (`libwebkit2gtk-4.1-0` on Debian/Ubuntu). Tested on Ubuntu 26.04 with GNOME.

macOS builds are published, but they cannot open WhatsApp sessions yet.

| Feature | Windows | Linux |
|---|---|---|
| Sessions, account switching, profile isolation | Yes | Yes |
| Privacy blur, avatar sync, notifications, REST API | Yes | Yes (new, lightly tested) |
| REST API console | App window | Default browser |
| Tray icon (Close to Tray) | Yes | Yes, where the desktop shows tray icons |
| Start at Login | Yes | No |
| Smart RAM Saver, Disk Guard, memory statistics | Yes | No |
| Saved window size and position | Yes | Size only (Wayland sets the position) |
| Auto-update | Yes | Yes (amd64) |

On Linux, the Settings page still shows switches for some unavailable features; they have no effect.
