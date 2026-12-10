# Custom Title Bar Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the native Windows caption with a frameless, app-drawn dark title bar whose window controls honor Close to Tray, while the embedded WhatsApp WebView2 session stays exactly below the bar.

**Architecture:** The Wails window becomes frameless and the frontend draws a 36px bar (drag region + minimize/maximize/power/close). The native embedded session is a `WS_CHILD` window positioned from the client rect; a new `ContentTop` inset (analogous to the existing `SidebarWidth`) shifts it below the bar in all three placement paths (initial create, re-parent, resize). Close reuses the Wails `Quit` path and thus the existing tray logic; a new bound `App.ExitApp` forces a full exit for the power control.

**Tech Stack:** Go 1.x + Wails v2.17.0, Win32 (WebView2 host in `internal/platform/windows/webview2`), vanilla HTML/CSS/JS frontend (Vite).

**Spec:** docs/superpowers/specs/2026-12-10-custom-title-bar-design.md

## Global Constraints

- Windows-only; geometry values are physical pixels from `GetClientRect`, CSS values are logical pixels. The Go constant `titleBarHeightPx = 36` and the CSS variable `--titlebar-height: 36px` must match; both carry a sync comment.
- `wails dev -tags native_webview2loader` is already running as an Eling shell job (`WAILS_DEV_ALLOWED_HOSTS=wails.localhost`); its watcher rebuilds on save. Do not start a second instance.
- Keep `Frameless: true` with default decorations (`DisableFramelessWindowDecorations` stays false) so the native drop shadow and resize border remain.
- No commits: the user reviews and verifies before any commit (repo workflow). Do not run `git add`/`git commit`.
- Follow existing style: file-scoped code in the existing packages, Indonesian user-facing text is not involved (the bar shows the app name only), English code comments.
- Default test scope is only the tests affected by the change, not the full suite.

## Review Focus

- **Non-100% DPI:** the bar is 36 CSS px but the inset must be physical pixels; a 125% display needs 45. Pinned by `TestTitleBarHeightPhysical` (120 → 45) and `childRect` consuming physical values.
- **Window at or below chrome size (min 480x400, but client can get smaller):** the child rectangle must clamp to 0 instead of going negative. Pinned by `TestChildRect` small-window cases.
- **Clicking a control must not drag the window:** `--wails-draggable` inherits from the bar, so the controls container must set `no-drag`. No DOM test harness exists; verified by reading the CSS step and a live click in Task 3's verification.
- **Session placement after account switch / first open:** the re-parent path sets the child position independently of the resize path; both must apply the inset or the view jumps under the bar. Pinned by using the single `childRect` helper in every path.
- **X hides vs power exits:** with Close to Tray on, close must hide and power must fully exit. Pinned by `TestExitAppForcesQuitDespiteCloseToTray` plus the live check.

---

### Task 1: Embedded-session top inset

**Files:**
- Modify: `internal/platform/windows/webview2/host.go` (Host struct ~73-128, `SetParentWindow` ~151, `ResizeChildren` ~161, re-parent block ~793-826)
- Modify: `internal/platform/windows/webview2/win32_windows.go` (~187-229)
- Modify: `internal/app/app_windows.go` (const ~24, `attachMainWindow` ~98, `ensureMainWindow` ~120)
- Modify: `internal/platform/windows/webview2/host_integration_test.go` (~54-60)
- Test: `internal/platform/windows/webview2/host_test.go` (create), `internal/app/app_windows_test.go` (create)

**Interfaces:**
- Consumes: `pmGetDpiForWindow` (already defined in `internal/app/windowgeom_windows.go`), `moveWindow`, `procGetClientRect`.
- Produces: `Host.ContentTop int`; `SetParentWindow(hwnd uintptr, sidebarWidth, contentTop int)`; `childRect(parentWidth, parentHeight, sidebarWidth, contentTop int) (x, y, w, h int)` in package `webview2`; `titleBarHeightPhysical(dpi uint32) int` in package `app`.

- [ ] **Step 1: Add the `childRect` helper and route the two placement paths through it**

In `host.go`, add above `ResizeChildren`:

```go
// childRect returns the client-area rectangle for an embedded session window:
// right of the sidebar and below the frontend title bar. Values are physical
// pixels, matching GetClientRect. Sizes clamp to zero so a window smaller than
// the chrome never produces inverted rectangles.
func childRect(parentWidth, parentHeight, sidebarWidth, contentTop int) (x, y, w, h int) {
	x = sidebarWidth
	y = contentTop
	w = parentWidth - sidebarWidth
	h = parentHeight - contentTop
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return x, y, w, h
}
```

Rewrite `ResizeChildren` to snapshot `h.ContentTop` next to `h.SidebarWidth` and call `moveWindow(s.hwnd, childRect(parentWidth, parentHeight, sidebarWidth, contentTop))`. In the re-parent block (~line 807-825), replace the manual `w := clientRect.Right - SidebarWidth` / `h := clientRect.Bottom` / `moveWindow(hwnd, SidebarWidth, 0, w, h)` with the same helper (pass `int(clientRect.Right)`, `int(clientRect.Bottom)`, `s.host.SidebarWidth`, `s.host.ContentTop`), keeping the existing log line but printing the helper's values. `ContentTop` is zero for now, so behavior is unchanged.

- [ ] **Step 2: Add `ContentTop` to the Host and extend `SetParentWindow`**

In `Host` (after `SidebarWidth int`):

```go
// ContentTop is the pixel height of the frontend title bar. Session
// windows start below it, exactly like they start right of SidebarWidth.
ContentTop int
```

Change `SetParentWindow(hwnd uintptr, sidebarWidth int)` to `SetParentWindow(hwnd uintptr, sidebarWidth, contentTop int)` and assign both fields under the mutex. Update the call in `host_integration_test.go` (`host.SetParentWindow(parentHwnd, 68, 0)`) and assert `host.ContentTop == 0`.

- [ ] **Step 3: Apply the inset at initial creation**

In `win32_windows.go` (~line 194-229), after `parentHwnd = s.host.ParentHWND`, apply the inset to the screen position and height before `CreateWindowExW`:

```go
contentTop := s.host.ContentTop
x = int(parentScreenRect.Left) + borderX + s.host.SidebarWidth
y = int(parentScreenRect.Top) + titleY + contentTop
w = int(clientRect.Right) - s.host.SidebarWidth
h = int(clientRect.Bottom) - contentTop
```

Keep the existing `w <= 0` / `h <= 0` fallbacks.

- [ ] **Step 4: Compute the physical inset from DPI in `app_windows.go`**

Next to `sidebarWidthPx`:

```go
// titleBarHeightPx must match the frontend's --titlebar-height CSS value.
const titleBarHeightPx = 36

// titleBarHeightPhysical converts the CSS-pixel title bar height to the
// physical pixels Win32 child geometry uses. Unknown DPI falls back to 96.
func titleBarHeightPhysical(dpi uint32) int {
	if dpi == 0 {
		dpi = 96
	}
	return (titleBarHeightPx*int(dpi) + 48) / 96
}
```

At both `SetParentWindow` call sites (`attachMainWindow`, `ensureMainWindow`):

```go
dpi, _, _ := pmGetDpiForWindow.Call(hwnd)
h.SetParentWindow(hwnd, sidebarWidthPx, titleBarHeightPhysical(uint32(dpi)))
```

- [ ] **Step 5: Write the geometry tests (after the implementation, per repo preference)**

`internal/platform/windows/webview2/host_test.go` (`//go:build windows`, `package webview2`):

```go
func TestChildRect(t *testing.T) {
	cases := []struct {
		name                       string
		pw, ph, sw, ct             int
		x, y, w, h                 int
	}{
		{"typical", 1000, 700, 68, 36, 68, 36, 932, 664},
		{"exact chrome", 68, 36, 68, 36, 68, 36, 0, 0},
		{"smaller than chrome", 50, 20, 68, 36, 68, 36, 0, 0},
		{"no chrome", 800, 600, 0, 0, 0, 0, 800, 600},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x, y, w, h := childRect(c.pw, c.ph, c.sw, c.ct)
			if x != c.x || y != c.y || w != c.w || h != c.h {
				t.Fatalf("childRect(%d,%d,%d,%d) = (%d,%d,%d,%d), want (%d,%d,%d,%d)",
					c.pw, c.ph, c.sw, c.ct, x, y, w, h, c.x, c.y, c.w, c.h)
			}
		})
	}
}
```

`internal/app/app_windows_test.go` (`//go:build windows`, `package app`):

```go
func TestTitleBarHeightPhysical(t *testing.T) {
	cases := []struct {
		dpi  uint32
		want int
	}{
		{0, 36},   // unknown DPI falls back to 96
		{96, 36},  // 100%
		{120, 45}, // 125%
		{144, 54}, // 150%
	}
	for _, c := range cases {
		if got := titleBarHeightPhysical(c.dpi); got != c.want {
			t.Errorf("titleBarHeightPhysical(%d) = %d, want %d", c.dpi, got, c.want)
		}
	}
}
```

- [ ] **Step 6: Run the scoped tests and build**

Run: `go test ./internal/platform/windows/webview2/ -run TestChildRect -v`
Expected: PASS (4 subtests).

Run: `go test ./internal/app/ -run TestTitleBarHeightPhysical -v`
Expected: PASS.

Run: `go build ./...`
Expected: exit 0.

---

### Task 2: Frameless window and full-exit binding

**Files:**
- Modify: `main.go` (~169-192, `options.App`)
- Modify: `internal/app/app.go` (after `quitApp`, ~720)
- Test: `internal/app/app_test.go`

**Interfaces:**
- Produces: bound frontend method `App.ExitApp()` (no args, no return), reachable as `window.go.app.App.ExitApp()`.
- Consumes: `a.quitApp()` (sets `forceQuit`, calls `wailsRuntime.Quit` when the context exists).

- [ ] **Step 1: Add the bound exit method**

In `internal/app/app.go`, after `quitApp`:

```go
// ExitApp fully exits the application: the title bar's power control calls it
// so a close-to-tray user still has a way to really quit. It reuses the tray
// Quit path (forceQuit makes onBeforeClose skip the hide-to-tray branch).
func (a *App) ExitApp() {
	a.quitApp()
}
```

- [ ] **Step 2: Make the window frameless**

In `main.go`'s `options.App`, add `Frameless: true` next to `Title`. Leave `Windows: &windows.Options{...}` as is (default decorations keep the resize border and shadow).

- [ ] **Step 3: Write the exit test**

In `internal/app/app_test.go`:

```go
func TestExitAppForcesQuitDespiteCloseToTray(t *testing.T) {
	a := &App{closeToTray: true}
	a.ExitApp()
	if !a.forceQuit {
		t.Fatal("ExitApp must set forceQuit so onBeforeClose skips hide-to-tray")
	}
	if a.quitting {
		t.Fatal("ExitApp must not mark the app quitting before onBeforeClose runs")
	}
}
```

- [ ] **Step 4: Run the test and build**

Run: `go test ./internal/app/ -run TestExitAppForcesQuitDespiteCloseToTray -v`
Expected: PASS.

Run: `go build ./...`
Expected: exit 0.

- [ ] **Step 5: Let the dev job regenerate bindings**

The running `wails dev` watcher rebuilds on save and regenerates `frontend/wailsjs/go/app/App.js` + `App.d.ts` with `ExitApp`. Confirm the new method appears there (search for `ExitApp`); these generated files are tracked and belong in the final diff.

---

### Task 3: Title bar UI and layout

**Files:**
- Create: `frontend/src/utils/window-controls.mjs`
- Create: `frontend/src/components/titlebar.js`
- Create: `frontend/tests/titlebar.test.mjs`
- Modify: `frontend/src/main.js` (imports ~4-9, `#app` markup ~16-25, `handleCloseToTrayChange` ~377-394, `DOMContentLoaded` boot ~644-656)
- Modify: `frontend/src/state.js`
- Modify: `frontend/src/app.css` (`:root` ~2, `#app` ~39, `.app-sidebar` height ~51, `.content-container` ~308-310, new title bar section)

**Interfaces:**
- Consumes: `App.ExitApp()`, `App.GetCloseToTray()`, and the Wails runtime globals `WindowMinimise`, `WindowToggleMaximise`, `WindowIsMaximised`, `Quit`.
- Produces: `renderTitleBar(container, { closeToTray })`, `updateTitleBar(closeToTray)` from `titlebar.js`; `showExitControl(closeToTray)` from `window-controls.mjs`; `state.closeToTray`.

- [ ] **Step 1: Add the pure helper and its test**

`frontend/src/utils/window-controls.mjs`:

```js
/**
 * Window controls shown by the custom title bar. The power (fully exit)
 * control only exists while Close to Tray is on: with it off, close already
 * exits the app, so a second exit button would be noise.
 */
export function showExitControl(closeToTray) {
    return !!closeToTray;
}
```

`frontend/tests/titlebar.test.mjs`:

```js
import assert from 'node:assert/strict';
import { showExitControl } from '../src/utils/window-controls.mjs';

assert.equal(showExitControl(true), true);
assert.equal(showExitControl(false), false);
assert.equal(showExitControl(undefined), false);
console.log('PASS titlebar');
```

Run: `node tests/titlebar.test.mjs` (from `frontend/`)
Expected: `PASS titlebar`.

- [ ] **Step 2: Build the title bar component**

`frontend/src/components/titlebar.js` (no DOM access at import time; `titlebar.test.mjs` must be able to import neighbours safely):

```js
import { showExitControl } from '../utils/window-controls.mjs';

const ICONS = {
    minimise: '<svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M0 5h10" stroke="currentColor"/></svg>',
    maximise: '<svg class="icon-max" width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="0.5" y="0.5" width="9" height="9" fill="none" stroke="currentColor"/></svg>',
    restore: '<svg class="icon-restore" width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><rect x="0.5" y="2.5" width="7" height="7" fill="none" stroke="currentColor"/><path d="M2.5 2.5v-2h7v7h-2" fill="none" stroke="currentColor"/></svg>',
    power: '<svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true"><path d="M6 1v5" stroke="currentColor" stroke-width="1.4"/><path d="M3.2 2.7a4.4 4.4 0 1 0 5.6 0" fill="none" stroke="currentColor" stroke-width="1.4"/></svg>',
    close: '<svg width="10" height="10" viewBox="0 0 10 10" aria-hidden="true"><path d="M0 0l10 10M10 0L0 10" stroke="currentColor"/></svg>',
};

function wailsRuntime() {
    return window.runtime || null;
}

export function renderTitleBar(container, { closeToTray } = {}) {
    container.innerHTML = `
        <header id="titlebar">
            <span class="titlebar-title">Wassap Desktop</span>
            <div class="titlebar-controls">
                <button class="titlebar-btn" data-action="minimise" title="Minimize" aria-label="Minimize">${ICONS.minimise}</button>
                <button class="titlebar-btn" data-action="maximise" title="Maximize" aria-label="Maximize">${ICONS.maximise}${ICONS.restore}</button>
                <button class="titlebar-btn titlebar-btn-exit" data-action="exit" title="Quit Wassap Desktop" aria-label="Quit Wassap Desktop">${ICONS.power}</button>
                <button class="titlebar-btn titlebar-btn-close" data-action="close" title="Close" aria-label="Close">${ICONS.close}</button>
            </div>
        </header>
    `;
    wireControls(container);
    updateTitleBar(closeToTray);
}

export function updateTitleBar(closeToTray) {
    const btn = document.querySelector('[data-action="exit"]');
    if (btn) {
        btn.classList.toggle('hidden', !showExitControl(closeToTray));
    }
}

function wireControls(container) {
    const bar = container.querySelector('#titlebar');
    if (!bar) return;

    bar.addEventListener('click', (e) => {
        const btn = e.target.closest('[data-action]');
        if (!btn) return;
        const rt = wailsRuntime();
        switch (btn.dataset.action) {
            case 'minimise':
                if (rt && rt.WindowMinimise) rt.WindowMinimise();
                break;
            case 'maximise':
                if (rt && rt.WindowToggleMaximise) rt.WindowToggleMaximise();
                syncMaximise();
                break;
            case 'exit': {
                const api = window.go && window.go.app && window.go.app.App;
                if (api && api.ExitApp) api.ExitApp();
                break;
            }
            case 'close':
                // Same path as the native X: onBeforeClose decides tray vs exit.
                if (rt && rt.Quit) rt.Quit();
                break;
        }
    });

    // Double-click anywhere on the bar except the buttons toggles maximize.
    bar.addEventListener('dblclick', (e) => {
        if (e.target.closest('.titlebar-controls')) return;
        const rt = wailsRuntime();
        if (rt && rt.WindowToggleMaximise) rt.WindowToggleMaximise();
        syncMaximise();
    });

    window.addEventListener('resize', syncMaximise);
    syncMaximise();
}

async function syncMaximise() {
    const btn = document.querySelector('[data-action="maximise"]');
    const rt = wailsRuntime();
    if (!btn || !rt || !rt.WindowIsMaximised) return;
    try {
        const maximised = await rt.WindowIsMaximised();
        btn.classList.toggle('is-maximised', !!maximised);
        const label = maximised ? 'Restore' : 'Maximize';
        btn.title = label;
        btn.setAttribute('aria-label', label);
    } catch (_) {
        // Runtime not ready yet; the icon keeps its default state.
    }
}
```

- [ ] **Step 3: Restructure the app shell in `main.js`**

Change the `app.innerHTML` block (~16-25) to:

```js
app.innerHTML = `
    <div id="titlebar-container"></div>
    <div id="app-body">
        <div id="sidebar-container"></div>
        <main id="content-container" class="content-container">
            <div id="content-view" class="empty-state-view">
                <div class="mini-spinner" style="width: 32px; height: 32px;"></div>
                <p style="margin-top: 16px; color: var(--text-secondary);">Loading Wassap Desktop...</p>
            </div>
        </main>
    </div>
    <div id="toast-container" class="toast-container" aria-live="polite"></div>
`;
```

After the container lookups, render the bar once:

```js
import { renderTitleBar, updateTitleBar } from './components/titlebar.js';
...
renderTitleBar(document.querySelector('#titlebar-container'), { closeToTray: state.closeToTray });
```

- [ ] **Step 4: Cache Close to Tray in state and keep it live**

`state.js`: add `closeToTray: false, // persisted preference; drives the title bar's exit control`.

In `handleCloseToTrayChange` (`main.js` ~377), after a successful save:

```js
state.closeToTray = enabled;
updateTitleBar(enabled);
```

In the `DOMContentLoaded` bootstrap where `goApp` is resolved (~644), add:

```js
if (goApp && goApp.GetCloseToTray) {
    goApp.GetCloseToTray().then((v) => {
        state.closeToTray = !!v;
        updateTitleBar(state.closeToTray);
    }).catch(() => {});
}
```

- [ ] **Step 5: Lay out and style the bar**

In `app.css`:

```css
:root {
    ...
    --titlebar-height: 36px; /* must match titleBarHeightPx in internal/app/app_windows.go */
}

#app {
    display: flex;
    flex-direction: column;
    width: 100vw;
    height: 100vh;
}

#app-body {
    display: flex;
    flex: 1;
    min-height: 0;
}
```

Change `.app-sidebar` and `.content-container` from `height: 100vh` to `height: 100%`.

New section:

```css
/* ==========================================================================
   Custom Title Bar
   ========================================================================== */

#titlebar {
    height: var(--titlebar-height);
    flex-shrink: 0;
    display: flex;
    align-items: center;
    justify-content: space-between;
    background-color: var(--bg-sidebar);
    border-bottom: 1px solid var(--border-color);
    --wails-draggable: drag;
    z-index: 60;
}

.titlebar-title {
    padding-left: 14px;
    font-size: 12px;
    color: var(--text-secondary);
    letter-spacing: 0.02em;
}

/* The drag property inherits: controls must opt out or clicks would drag. */
.titlebar-controls {
    display: flex;
    height: 100%;
    --wails-draggable: no-drag;
}

.titlebar-btn {
    width: 46px;
    height: 100%;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    display: flex;
    align-items: center;
    justify-content: center;
    outline: none;
}

.titlebar-btn:hover {
    background-color: var(--bg-sidebar-hover);
    color: var(--text-primary);
}

.titlebar-btn:focus-visible {
    outline: 1px solid var(--accent-emerald);
    outline-offset: -2px;
}

.titlebar-btn-close:hover {
    background-color: #e81123;
    color: #fff;
}

.titlebar-btn-exit:hover {
    background-color: rgba(234, 67, 53, 0.18);
    color: var(--danger-red);
}

.titlebar-btn.hidden {
    display: none;
}

.titlebar-btn .icon-restore {
    display: none;
}

.titlebar-btn.is-maximised .icon-max {
    display: none;
}

.titlebar-btn.is-maximised .icon-restore {
    display: block;
}
```

- [ ] **Step 6: Verify the frontend**

Run: `cd frontend; node tests/titlebar.test.mjs`
Expected: `PASS titlebar`.

Run: `cd frontend; npm run build`
Expected: Vite build succeeds.

Check the running dev job log (`shell_job_log` on job `fa9ed02701e24f2d8afbcf4c57074241`) for a successful rebuild with no errors.

Live check (user or agent at the window): bar visible and dark; drag by the bar moves the window and the WhatsApp view stays glued; double-click toggles maximize; minimize works; X hides to tray when Close to Tray is on; power appears only then and fully exits; with Close to Tray off, power is gone and X exits.

---

### Task 4: Full verification and docs

**Files:**
- Modify: `docs/superpowers/specs/2026-12-10-custom-title-bar-design.md` only if the implementation diverged (record deltas).
- No source changes expected.

- [ ] **Step 1: Run the broader Go checks**

Run: `go vet ./...`
Expected: exit 0.

Run: `go test ./internal/platform/windows/webview2/ ./internal/app/ ./internal/config/`
Expected: PASS (WebView2-spinning tests may flake on this machine; rerun once before concluding a regression).

- [ ] **Step 2: Final live smoke**

With the dev job running, switch accounts once, maximize and restore, then hide to tray and reopen from the tray. Confirm the session is always below the bar with no overlap and no 36px gap. Record any deviation in the spec doc as a delta.

- [ ] **Step 3: Hand over for review**

Summarize the changed files and the live checks the user should eyeball. Do not commit.
