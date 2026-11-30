/**
 * Renders a version value for display.
 *
 * The checker returns stable tags as "v0.1.0" and nightly identities as
 * "nightly 2026-11-27T15:34Z". Adding a "v" unconditionally produces
 * "vv0.1.0" for stable and "vnightly ..." for nightly, so the prefix is
 * applied only to a bare numeric version.
 */
export function versionLabel(value) {
    if (!value) return '';
    if (/^v\d/.test(value) || !/^\d/.test(value)) return value;
    return `v${value}`;
}
