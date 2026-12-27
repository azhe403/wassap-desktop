/**
 * Hour/minute popover for an <input type="time">. WebKitGTK has no native
 * picker for that input, so the app brings its own on every platform; typing
 * into the input keeps working.
 */
import { minuteOptions, parseTime, withTimePart } from '../utils/time-parts.mjs';

let closeOpenPicker = null;

const hourLabel = new Intl.DateTimeFormat(undefined, { hour: 'numeric' });

function column(name, values, selected, labelOf, onPick) {
    const list = document.createElement('div');
    list.className = 'time-picker-column';
    list.setAttribute('role', 'listbox');
    list.setAttribute('aria-label', name);
    const focusable = values.includes(selected) ? selected : values[0];
    values.forEach((value) => {
        const option = document.createElement('button');
        option.type = 'button';
        option.className = 'time-picker-option';
        option.setAttribute('role', 'option');
        option.setAttribute('aria-selected', String(value === selected));
        option.tabIndex = value === focusable ? 0 : -1;
        option.textContent = labelOf(value);
        option.addEventListener('click', () => {
            list.querySelectorAll('.time-picker-option').forEach((other) => {
                other.setAttribute('aria-selected', String(other === option));
                other.tabIndex = other === option ? 0 : -1;
            });
            onPick(value);
        });
        list.appendChild(option);
    });
    return list;
}

function place(popover, input) {
    const anchor = input.getBoundingClientRect();
    const gap = 4;
    const below = anchor.bottom + gap;
    const fits = below + popover.offsetHeight <= window.innerHeight - gap;
    const top = fits ? below : anchor.top - gap - popover.offsetHeight;
    const left = Math.min(anchor.left, window.innerWidth - popover.offsetWidth - gap);
    popover.style.top = `${Math.max(gap, top)}px`;
    popover.style.left = `${Math.max(gap, left)}px`;
}

/**
 * Wires `button` to open a picker for `input`. The popover is added to `host`
 * so that focus stays inside it while picking.
 */
export function attachTimePicker(input, button, host) {
    button.setAttribute('aria-haspopup', 'dialog');
    button.setAttribute('aria-expanded', 'false');

    function open() {
        if (closeOpenPicker) closeOpenPicker();
        const current = parseTime(input.value);
        const popover = document.createElement('div');
        popover.className = 'time-picker';
        popover.setAttribute('role', 'dialog');
        popover.setAttribute('aria-label', button.getAttribute('aria-label'));

        const listeners = new AbortController();
        const close = () => {
            listeners.abort();
            closeOpenPicker = null;
            button.setAttribute('aria-expanded', 'false');
            // Move focus first: removing the focused option would drop it.
            if (popover.contains(document.activeElement)) button.focus();
            popover.remove();
        };

        const hours = column('Hour', Array.from({ length: 24 }, (_, h) => h), current?.hour,
            (h) => hourLabel.format(new Date(2000, 0, 1, h)),
            (hour) => {
                input.value = withTimePart(input.value, { hour });
                minutes.querySelector('[tabindex="0"]').focus();
            });
        const minutes = column('Minute', minuteOptions(current?.minute), current?.minute,
            (m) => String(m).padStart(2, '0'),
            (minute) => {
                input.value = withTimePart(input.value, { minute });
                close();
            });
        popover.append(hours, minutes);

        popover.addEventListener('keydown', (event) => {
            const option = event.target.closest('.time-picker-option');
            const target = {
                ArrowUp: option?.previousElementSibling,
                ArrowDown: option?.nextElementSibling,
                ArrowLeft: hours.querySelector('[tabindex="0"]'),
                ArrowRight: minutes.querySelector('[tabindex="0"]'),
            }[event.key];
            if (event.key === 'Escape') {
                event.stopPropagation();
                close();
            } else if (event.key.startsWith('Arrow')) {
                event.preventDefault();
                target?.focus();
            }
        });

        const isOutside = (event) => !popover.contains(event.target) && !button.contains(event.target);
        const closeIfOutside = (event) => { if (isOutside(event)) close(); };
        const options = { capture: true, signal: listeners.signal };
        document.addEventListener('pointerdown', closeIfOutside, options);
        document.addEventListener('focusin', closeIfOutside, options);
        // The popover is fixed to the viewport, so it cannot follow the input.
        document.addEventListener('scroll', closeIfOutside, options);
        window.addEventListener('resize', close, { signal: listeners.signal });

        host.appendChild(popover);
        place(popover, input);
        [hours, minutes].forEach((list) => {
            const option = list.querySelector('[tabindex="0"]');
            list.scrollTop = option.offsetTop - (list.clientHeight - option.offsetHeight) / 2;
        });
        button.setAttribute('aria-expanded', 'true');
        closeOpenPicker = close;
        hours.querySelector('[tabindex="0"]').focus({ preventScroll: true });
    }

    button.addEventListener('click', () => {
        if (button.getAttribute('aria-expanded') === 'true') closeOpenPicker();
        else open();
    });
}
