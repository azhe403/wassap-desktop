import assert from 'node:assert/strict';
import { showExitControl } from '../src/utils/window-controls.mjs';

// Close to Tray on: close hides the window, so a separate fully-exit control
// is needed.
assert.equal(showExitControl(true), true);
// Off: close already exits; no second exit button.
assert.equal(showExitControl(false), false);
assert.equal(showExitControl(undefined), false);
console.log('PASS windowControls');
