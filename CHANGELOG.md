# Changelog

All notable changes to Wassap Desktop are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased] - 2026-11-17

### Added

- **Linux sessions**: WhatsApp accounts now open on Linux in isolated WebKitGTK web views embedded in the main window, replacing the "platform not supported" stub.
- **Linux tray icon**: Close to Tray now works on Linux, with Open, Settings and Quit in the tray menu.
- **Linux window size**: the window reopens at the size it was closed with, including maximised. Wayland does not let apps keep their position.
- **Linux launcher**: the app adds itself to the application list, so the desktop shows its icon.
- **Linux updates**: the updater can now download, install and restart into new versions on Linux.
- **Start at Login**: opt-in Settings toggle (`autoStartAtLogin` in `config.json`) that registers the app in the HKCU Run key, with a startup reconcile that restores a deleted entry, a dev-build guard, and a disabled control in development builds.
- **Local webhook**: opt-in REST API (dedicated Settings → REST API section with a clickable console link and Copy button, persisted as `restApiEnabled`; off by default) with `POST http://127.0.0.1:<port>/send-message` (Chi, default port `17890` via `httpPort` in `config.json`) sends a text message through the already-open WhatsApp Web session (`EvalOne` + `send-result` page callback). `account`, `to` and `text` are all required; `GET /accounts` lists the account ids for the docs dropdown. `GET /health` is a health check; `GET /openapi.json` (also `/openapi.yaml`) serves the OpenAPI spec and the self-contained try-it console is served at `/`. The target account's session must be open; sends are serialized per account and confirmed by the page within ~10s.
- **Account avatar sync**: each account's sidebar and Profile Management avatar now follows its WhatsApp profile photo. A script injected into the isolated WebView2 session reads the self photo, caches it locally under `~/.local/share/wassap-desktop/avatars/`, and pushes updates to the UI; initials are used when no photo is available.
- **Auto updater**: ahead-only stable/nightly version checker with a throttled cache, verified background downloads with `.part` staging, rename-aside swap, startup sweep and relaunch mode. Added auto-update preferences and channel selection, Wails bindings and startup check, update settings with an About/version section and sidebar badge, and CI stamping of version and commit into release binaries.
- **Privacy blur**: vendored upstream blur engine with an adapter and script builders, persisted blur settings with atomic merge, per-session prelude injection and `eval-all`, cross-session broadcast on save, an in-page `Alt+/` write path, frontend settings section and sidebar shield toggle, and upstream attribution.
- **Background session lifecycle**: WebView2 controllers are hidden for `startHidden`/background sessions and stale `wails-shell/run-*` directories are swept at startup.
- **Settings page**: reorganized into tabbed panels with third-party notices.

### Changed

- The window uses the system's own title bar again, and the quit button moved to the sidebar.
- **Shell structure**: moved the Wails shell implementation from the repository root into `internal/app`, leaving a thin `main.go` at the root. Generated JS bindings moved from `window.go.main.App` to `window.go.app.App`.
- Added `.openchamber/screenshots` to `.gitignore`.

### Fixed

- The Nightly channel no longer offers the build you already run while a newer one is still being built.
- Automatic schedule times have a picker on Linux too, where the web view has none built in.
- Settings dropdowns are readable on Linux instead of showing light text on a white background.
- Avatar sync rejects WhatsApp's default silhouette (vendored `default-contact-refreshed` / `default-group-refreshed` selectors) so photoless accounts keep the app's initials.
- Auto updater discards a staged build that was superseded while downloading and applies the findings of the final review.
- Privacy blur broadcasts converge on the latest stored settings across sessions.
- Shell-profile cleanup runs only in the lock winner; background controllers are hidden consistently.
- Regenerated Wails bindings after the privacy blur settings change.
- CI zips the macOS `.app` bundle before publishing release assets.

[Unreleased]: https://github.com/azhe403/wassap-desktop/compare/v0.1.0...HEAD
