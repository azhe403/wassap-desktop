/**
 * Window controls shown by the custom title bar. The power (fully exit)
 * control only exists while Close to Tray is on: with it off, close already
 * exits the app, so a second exit button would be noise.
 */
export function showExitControl(closeToTray) {
    return !!closeToTray;
}
