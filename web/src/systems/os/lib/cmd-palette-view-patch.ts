import { applyJSONPatch } from "@/lib/json-patch";

import type { CmdPaletteViewFrame, CmdPaletteViewPayload } from "./cmd-palette-types";

/** Applies the validated RFC 6902 subset accepted by the daemon. */
export function payloadFromProgramFrame(
  current: CmdPaletteViewPayload | null,
  frame: CmdPaletteViewFrame
): CmdPaletteViewPayload {
  if (frame.payload) return structuredClone(frame.payload);
  if (!frame.patch || current === null) {
    throw new Error("The view sent a patch without a base frame.");
  }
  const document = applyJSONPatch(current, frame.patch.ops);
  if (!isRecord(document) || document.view !== "v1") {
    throw new Error("The view patch did not produce a valid payload.");
  }
  return document as CmdPaletteViewPayload;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}
