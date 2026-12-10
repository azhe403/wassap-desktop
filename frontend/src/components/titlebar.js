import { showExitControl } from '../utils/window-controls.mjs';

/**
 * Custom title bar for the frameless main window.
 *
 * The bar is the only draggable region of the shell UI
 * (`--wails-draggable: drag`); the controls opt out explicitly because that
 * CSS property inherits. Close reuses the Wails Quit path, so the existing
 * Close to Tray decision in the Go backend applies unchanged; the power
 * control calls the bound ExitApp to force a real quit.
 */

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
