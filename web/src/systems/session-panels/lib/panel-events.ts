/**
 * Program events that the media, timeline and graph blocks send (`_dx.md` "Transport", ADR-007).
 * They are UI conveniences, not actions: the program decides what a focus or a replay changes.
 */
export const PANEL_FOCUS_HANDLER = "focus";
export const PANEL_REPLAY_HANDLER = "replay";

const SWARM_BLOCK_HANDLERS = new Set([
  "search",
  "filter",
  "range",
  PANEL_FOCUS_HANDLER,
  PANEL_REPLAY_HANDLER,
]);

/** History selection uses positional filter arguments, so it stays as it is. */
export function swarmBlockArgs(swarmId: string, handler: string, args: readonly unknown[]) {
  if (args.length !== 1 || !SWARM_BLOCK_HANDLERS.has(handler)) return args;
  const payload = args[0];
  if (!payload || typeof payload !== "object" || !("block" in payload)) return args;
  // A delayed event keeps the Swarm that it names.
  if (typeof payload.block !== "string" || "swarm_id" in payload) return args;
  return [{ ...payload, swarm_id: swarmId }];
}

/** What the operator focused in a block. No target clears the focus. */
export type PanelFocusTarget =
  | { node: string }
  | { edge: { from: string; to: string } }
  | { ref: string }
  | null;

/** `focus` arguments: `[{block, node? | edge? | ref?}]`. */
export function panelFocusArgs(blockId: string | undefined, target: PanelFocusTarget): unknown[] {
  return [{ block: blockId ?? "", ...target }];
}

/** `focus` arguments of a roster row. An empty member clears the focus. */
export function panelMemberFocusArgs(block: string, member: string) {
  return [{ block, member }];
}

/**
 * `replay` arguments: `[{block, at, live}]`. `at` is the cursor time in Unix milliseconds, the unit
 * of the block's `range`; `live` is true at the end of the range.
 */
export function panelReplayArgs(blockId: string | undefined, at: number, live: boolean): unknown[] {
  return [{ block: blockId ?? "", at, live }];
}
