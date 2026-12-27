/**
 * The sidebar's quit button only shows while Close to Tray is on: with it
 * off, closing the window already exits the app.
 */
export function showExitControl(closeToTray) {
    return !!closeToTray;
}
