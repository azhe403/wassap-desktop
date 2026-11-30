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
    const nightly = /^0\.0\.0-nightly\.([a-z0-9]+)$/i.exec(value);
    if (nightly) return `nightly ${nightly[1]}`;
    if (/^v\d/.test(value) || !/^\d/.test(value)) return value;
    return `v${value}`;
}
