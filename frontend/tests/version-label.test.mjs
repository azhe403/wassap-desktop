import assert from 'node:assert/strict';
import { versionLabel } from '../src/utils/version-label.mjs';

// Stable tags arrive from the checker as "v0.1.0"; nightly identities are
// "nightly <timestamp>" and must never be prefixed with a stray "v".
assert.equal(versionLabel('0.1.0'), 'v0.1.0');
assert.equal(versionLabel('v0.1.0'), 'v0.1.0');
assert.equal(versionLabel('nightly 2026-11-27T15:34Z'), 'nightly 2026-11-27T15:34Z');
assert.equal(versionLabel('v0.1.0'), 'v0.1.0');
// CI stamps nightly builds with a placeholder 0.0.0 core that means nothing
// to a user; show the channel and sha instead.
assert.equal(versionLabel('0.0.0-nightly.9c59aee'), 'nightly 9c59aee');
assert.equal(versionLabel('dev'), 'dev');
assert.equal(versionLabel(''), '');
console.log('PASS versionLabel');
