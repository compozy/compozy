import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import type { CmdPaletteAction } from "./cmd-palette-types";

/** Matches `cmdpalette.MaxViewTextBytes`. */
export const PALETTE_COPY_MAX_BYTES = 4 * 1024;
export const COPY_ACTION_CONTENT_KEY = "content";
export function copyRequiresTargetReason(locale: Locale = getLocale()) {
  return m.shell_commands_action_copy_requires_its_target({}, { locale });
}
export function copyContentTooLargeReason(locale: Locale = getLocale()) {
  return m.shell_commands_action_copy_content_exceeds_bytes(
    { maxBytes: PALETTE_COPY_MAX_BYTES },
    { locale }
  );
}
export function clipboardUnavailableReason(locale: Locale = getLocale()) {
  return m.shell_commands_clipboard_access_is_unavailable({}, { locale });
}

const EXTRA_COPY_FIELD_TARGETS = [
  ["op", "client_op"],
  ["tool", "tool"],
  ["view", "view"],
  ["app", "navigate"],
  ["url", "url"],
] as const;

export function copyCannotCarryReason(target: string, locale: Locale = getLocale()): string {
  return m.shell_commands_action_copy_cannot_carry_target({ target }, { locale });
}

export type PaletteCopyResolution =
  | { readonly ok: true; readonly content: string }
  | { readonly ok: false; readonly reason: string };

/**
 * Host-side copy policy. The daemon already rejects these shapes at admit time;
 * the seam repeats the same gates so a synthesized view action cannot fall
 * through to invoke or write the clipboard.
 */
export function resolvePaletteCopyContent(
  action: CmdPaletteAction,
  args: Readonly<Record<string, unknown>>,
  locale: Locale = getLocale()
): PaletteCopyResolution {
  for (const [field, target] of EXTRA_COPY_FIELD_TARGETS) {
    const value = Reflect.get(action, field);
    if (typeof value === "string" && value.trim() !== "") {
      return { ok: false, reason: copyCannotCarryReason(target, locale) };
    }
  }
  const extras = Object.keys(args)
    .filter(key => key !== COPY_ACTION_CONTENT_KEY)
    .sort();
  const extra = extras[0];
  if (extra !== undefined) {
    return { ok: false, reason: copyCannotCarryReason(extra, locale) };
  }
  const raw = args[COPY_ACTION_CONTENT_KEY];
  if (typeof raw !== "string") {
    return { ok: false, reason: copyRequiresTargetReason(locale) };
  }
  const content = raw.trim();
  if (content === "") {
    return { ok: false, reason: copyRequiresTargetReason(locale) };
  }
  if (new TextEncoder().encode(content).byteLength > PALETTE_COPY_MAX_BYTES) {
    return { ok: false, reason: copyContentTooLargeReason(locale) };
  }
  return { ok: true, content };
}

export async function writePaletteClipboard(content: string): Promise<void> {
  const clipboard = typeof navigator === "undefined" ? undefined : navigator.clipboard;
  if (clipboard === undefined || typeof clipboard.writeText !== "function") {
    throw new Error(clipboardUnavailableReason(getLocale()));
  }
  await clipboard.writeText(content);
}
