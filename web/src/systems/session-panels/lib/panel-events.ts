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

/** History selection uses positional filter arguments. Member retries already carry their origin. */
export function swarmBlockArgs(swarmId: string, handler: string, args: readonly unknown[]) {
  if (args.length !== 1 || !SWARM_BLOCK_HANDLERS.has(handler)) return args;
  const payload = args[0];
  if (!payload || typeof payload !== "object" || !("block" in payload)) return args;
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

/** A roster clear sends an empty member, still bound to the originating Swarm. */
export function panelMemberFocusArgs(block: string, member: string, swarmId?: string) {
  return [swarmId ? { block, member, swarm_id: swarmId } : { block, member }];
}

/**
 * `replay` arguments: `[{block, at, live}]`. `at` is the cursor time in Unix milliseconds, the unit
 * of the block's `range`; `live` is true at the end of the range.
 */
export function panelReplayArgs(blockId: string | undefined, at: number, live: boolean): unknown[] {
  return [{ block: blockId ?? "", at, live }];
}
