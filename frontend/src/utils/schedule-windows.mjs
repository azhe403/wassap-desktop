// Time ranges for the auto blur schedule: { on: 'HH:MM', off: 'HH:MM' }.
// off < on runs past midnight, on === off covers 24 hours. Must agree with
// normalizeWindows in internal/config/config.go.

const DAY = 24 * 60;

function toMinutes(hhmm) {
    const [h, m] = hhmm.split(':').map(Number);
    return h * 60 + m;
}

function toHHMM(minutes) {
    const m = minutes % DAY;
    return `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;
}

/** Minutes from a forward to b on a 24-hour clock, 0..1439. */
function forward(a, b) {
    return (b - a + DAY) % DAY;
}

function overlaps(a, b) {
    const aOn = toMinutes(a.on);
    const bOn = toMinutes(b.on);
    const aLen = forward(aOn, toMinutes(a.off)) || DAY;
    const bLen = forward(bOn, toMinutes(b.off)) || DAY;
    return forward(aOn, bOn) < aLen || forward(bOn, aOn) < bLen;
}

export function sortWindows(windows) {
    return windows.slice().sort((a, b) => toMinutes(a.on) - toMinutes(b.on));
}

/** Indexes [i, j] of the first overlapping pair, or null. Touching is fine. */
export function findOverlap(windows) {
    for (let i = 0; i < windows.length; i++) {
        for (let j = i + 1; j < windows.length; j++) {
            if (overlaps(windows[i], windows[j])) return [i, j];
        }
    }
    return null;
}

/**
 * A free range to prefill a new row: up to one hour, starting where the last
 * range ends, or in the next gap if that spot is taken. Null when the ranges
 * already cover the whole day.
 */
export function suggestWindow(windows) {
    const sorted = sortWindows(windows);
    if (sorted.length === 0) return { on: '09:00', off: '17:00' };
    for (let k = 0; k < sorted.length; k++) {
        const current = sorted[(sorted.length - 1 + k) % sorted.length];
        const next = sorted[k];
        const start = toMinutes(current.off);
        // A lone range leaves the rest of the day; a lone 24-hour one leaves 0.
        const gap = forward(start, toMinutes(next.on));
        if (gap > 0) return { on: toHHMM(start), off: toHHMM(start + Math.min(60, gap)) };
    }
    return null;
}
