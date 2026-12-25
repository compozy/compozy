import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { applyJSONPatch } from "@/lib/json-patch";

import type { CmdPaletteViewFrame, CmdPaletteViewPayload } from "./cmd-palette-types";

/** Applies the validated RFC 6902 subset accepted by the daemon. */
export function payloadFromProgramFrame(
  current: CmdPaletteViewPayload | null,
  frame: CmdPaletteViewFrame,
  locale: Locale = getLocale()
): CmdPaletteViewPayload {
  if (frame.payload) return structuredClone(frame.payload);
  if (!frame.patch || current === null) {
    throw new Error(m.shell_commands_the_view_sent_a_patch_without_a_base({}, { locale }));
  }
  const document = applyJSONPatch(current, frame.patch.ops, locale);
  if (!isRecord(document) || document.view !== "v1") {
    throw new Error(m.shell_commands_the_view_patch_did_not_produce_a_valid({}, { locale }));
  }
  return document as CmdPaletteViewPayload;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}
