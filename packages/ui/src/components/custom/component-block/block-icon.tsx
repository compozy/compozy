import { cn } from "../../../lib/utils";
import { BLOCK_ICON_TOKENS } from "./block-icon-registry";

/** Draws a CompozyOS icon token at 16 px (pass `size-5` for 20 px headers). Unknown tokens draw nothing. */
export function BlockIcon({ token, className }: { token?: string; className?: string }) {
  if (!token) return null;
  const Glyph = BLOCK_ICON_TOKENS[token.trim().toLowerCase()];
  if (!Glyph) return null;
  return <Glyph aria-hidden="true" className={cn("size-4 shrink-0", className)} />;
}
