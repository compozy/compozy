/**
 * Session-window rail width, in CSS pixels. The default leaves a row's title
 * room beside its branch toggle (#1191); the bounds keep two-line rows legible at
 * the narrow end and stop the rail from becoming the window at the wide end.
 * The transcript's own floor lives with the layout (half the window).
 */
export const SESSION_SIDEBAR_DEFAULT_WIDTH = 360;
export const SESSION_SIDEBAR_MIN_WIDTH = 200;
export const SESSION_SIDEBAR_MAX_WIDTH = 480;

/**
 * A stored or measured width the rail can honor, or `null` when the value is
 * not a width at all — the caller then falls back to the default. Finite
 * numbers clamp into bounds and round to whole pixels.
 */
export function normalizeSessionSidebarWidth(value: unknown): number | null {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return null;
  }
  return Math.round(
    Math.min(SESSION_SIDEBAR_MAX_WIDTH, Math.max(SESSION_SIDEBAR_MIN_WIDTH, value))
  );
}

/**
 * The session window is in phone layout below this width, in CSS pixels: the sessions rail
 * carries the List | Kanban and computer controls, and the head keeps only the rail toggle.
 */
export const SESSION_WINDOW_PHONE_MAX_WIDTH = 720;

/** Whether a measured session window width is phone layout; an unmeasured window is not. */
export function isSessionWindowPhone(width: number | null): boolean {
  const pixels = Math.round(width ?? 0);
  return pixels > 0 && pixels < SESSION_WINDOW_PHONE_MAX_WIDTH;
}
