import assert from 'node:assert/strict';
import { findOverlap, sortWindows, suggestWindow } from '../src/utils/schedule-windows.mjs';

const w = (on, off) => ({ on, off });

// A range added later but starting in between moves into place.
assert.deepEqual(
    sortWindows([w('08:00', '11:00'), w('13:00', '16:00'), w('11:30', '12:30')]),
    [w('08:00', '11:00'), w('11:30', '12:30'), w('13:00', '16:00')],
);

assert.equal(findOverlap([w('08:00', '11:00'), w('13:00', '16:00')]), null);
assert.equal(findOverlap([w('08:00', '11:00'), w('11:00', '13:00')]), null, 'touching is allowed');
assert.deepEqual(findOverlap([w('08:00', '11:00'), w('10:59', '13:00')]), [0, 1]);
assert.deepEqual(findOverlap([w('08:00', '16:00'), w('10:00', '11:00')]), [0, 1], 'contained');
assert.deepEqual(findOverlap([w('08:00', '09:00'), w('05:00', '07:00'), w('22:00', '06:00')]), [1, 2], 'overnight tail');
assert.equal(findOverlap([w('22:00', '06:00'), w('06:00', '07:00')]), null, 'overnight touching');
assert.deepEqual(findOverlap([w('00:00', '00:00'), w('08:00', '09:00')]), [0, 1], '24 hours');

assert.deepEqual(suggestWindow([w('08:00', '11:00')]), w('11:00', '12:00'));
assert.deepEqual(suggestWindow([w('13:00', '16:00'), w('08:00', '11:00')]), w('16:00', '17:00'));
assert.deepEqual(suggestWindow([w('00:00', '10:00'), w('10:30', '00:00')]), w('10:00', '10:30'), 'fits a short gap');
assert.deepEqual(suggestWindow([w('08:00', '23:30')]), w('23:30', '00:30'));
assert.equal(suggestWindow([w('09:00', '09:00')]), null);
assert.equal(suggestWindow([w('00:00', '12:00'), w('12:00', '00:00')]), null);
console.log('PASS scheduleWindows');
