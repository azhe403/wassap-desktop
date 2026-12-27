import assert from 'node:assert/strict';
import { minuteOptions, parseTime, withTimePart } from '../src/utils/time-parts.mjs';

assert.deepEqual(parseTime('09:05'), { hour: 9, minute: 5 });
assert.equal(parseTime(''), null);

assert.equal(withTimePart('09:05', { hour: 23 }), '23:05');
assert.equal(withTimePart('09:05', { minute: 0 }), '09:00');
assert.equal(withTimePart('', { hour: 7 }), '07:00', 'empty field');

assert.equal(minuteOptions(30).length, 12);
assert.deepEqual(minuteOptions(7).slice(0, 4), [0, 5, 7, 10], 'keeps a typed minute');
console.log('PASS timeParts');
