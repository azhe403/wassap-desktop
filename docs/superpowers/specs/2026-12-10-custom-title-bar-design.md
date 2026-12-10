# Custom Title Bar Design

Date: 2026-12-10
Status: approved in chat (Wassap Desktop)

## Intent

The main window currently uses the native Windows caption: the chrome does not
match the app's dark WhatsApp-style theme, and it disappears under the
embedded WebView2 look. Replace it with a custom title bar drawn by the
frontend, on a frameless Wails window, so the whole shell is one consistent
dark surface.

The embedded WhatsApp session is a real Win32 child window that covers the
content area from the client origin. A custom bar therefore only works if the
native session starts below it - the geometry code must learn a top inset the
same way it already knows the 68px sidebar width.

## Goals

- Frameless main window with an app-drawn title bar (full width, dark theme).
- Window controls on the right: minimize, maximize/restore, close.
- Close follows the existing Close to Tray preference: hide to tray when it is
  on and the tray is registered, otherwise fully exit.
- When Close to Tray is on, an extra power control fully exits the app (the
  same path as tray Quit), so the window can always really be closed.
- Draggable bar, double-click to maximize/restore, resize borders preserved.
- The embedded session sits exactly below the bar at every size, account
  switch, maximize and restore.

## Non-Goals

- Styling the native caption dark (the bar is fully custom instead).
- A bar that only spans the sidebar column.
- Showing account names, update badges or other content in the bar; it shows
  the app name and window controls only.
- Changing the existing sidebar geometry or fixing its DPI behaviour.

## Constraints

- Windows-only geometry uses physical pixels (`GetClientRect`); the bar is
  sized in CSS pixels, so the Go inset is derived from `GetDpiForWindow`.
- The Go constant (`titleBarHeightPx = 36`) and the CSS variable
  (`--titlebar-height: 36px`) must stay in sync; both carry a comment saying so.
- The session windows are re-parented to `WS_CHILD` after creation, so they
  follow the parent window on drag automatically; only explicit geometry
  (resize/maximize/re-parent) needs the inset applied.
- No commits until the user has reviewed the change (repo workflow).

## Approaches Considered

1. **Frameless + full-width HTML bar (chosen).** Standard Windows layout,
   controls on the right, one drag strip across the top. Cost: native caption
   affordances (e.g. Windows 11 snap layouts via the maximize button) are not
   automatic.
2. Bar only over the sidebar. Avoids the content inset but puts window
   controls on the left, which feels foreign on Windows.
3. Keep the native frame and only enable the dark title bar. Cheapest, but not
   a custom bar and inconsistent with the app theme.

## Decisions

- Control order: minimize, maximize/restore, power (only with Close to Tray
  on), close. Close stays the right-most, most familiar control; power is
  visually distinct (red hover) and only appears when close would hide.
- Close calls the Wails `Quit` runtime, which runs `onBeforeClose` and thus
  reuses the tray logic; power calls a new bound `App.ExitApp` that sets
  `forceQuit` and reuses `quitApp`.
- The frontend caches Close to Tray in shared state at boot and updates it
  when the Settings toggle changes, so the power control appears/disappears
  live.
- Buttons opt out of dragging explicitly (`--wails-draggable: no-drag`),
  because the drag property inherits from the bar.

## What Is Left To The Builder

Exact DOM structure, SVG icons and CSS values; where the pure helpers live so
they can be tested without a DOM; the precise table tests for the geometry
helper and the DPI conversion.
