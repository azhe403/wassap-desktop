// Helpers for the time picker. Times are 'HH:MM' on a 24-hour clock.

const MINUTE_STEP = 5;
const pad = (n) => String(n).padStart(2, '0');

/** { hour, minute } of a time, or null when the field is empty/incomplete. */
export function parseTime(hhmm) {
    const match = /^(\d{2}):(\d{2})/.exec(hhmm || '');
    return match ? { hour: Number(match[1]), minute: Number(match[2]) } : null;
}

/** The time with its hour and/or minute replaced; missing parts become 0. */
export function withTimePart(hhmm, part) {
    const { hour, minute } = { hour: 0, minute: 0, ...parseTime(hhmm), ...part };
    return `${pad(hour)}:${pad(minute)}`;
}

/** Five-minute steps, plus the current minute when it was typed in between. */
export function minuteOptions(current) {
    const minutes = Array.from({ length: 60 / MINUTE_STEP }, (_, i) => i * MINUTE_STEP);
    if (Number.isInteger(current) && !minutes.includes(current)) minutes.push(current);
    return minutes.sort((a, b) => a - b);
}
