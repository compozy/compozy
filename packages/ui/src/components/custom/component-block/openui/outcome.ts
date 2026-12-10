/**
 * What one extension slot of a fence shows: a render, a skeleton, a notice, the limit row, or
 * nothing. A persisted snapshot always wins over a resolver result.
 */
import type { ComponentBlockErrorCode, TranscriptBlock } from "../types";
import type { OpenUISlotState } from "./model";
import type { ResolveEntry } from "./resolve-store";

export type OpenUISlotOutcome =
  | { kind: "loading"; componentId: string; title: string }
  | {
      kind: "block";
      componentId: string;
      block: TranscriptBlock;
      blockId?: string;
      live?: boolean;
    }
  | { kind: "notice"; title: string; code: ComponentBlockErrorCode }
  | { kind: "limit" }
  | { kind: "none" };

const NONE: OpenUISlotOutcome = { kind: "none" };
const LIMIT: OpenUISlotOutcome = { kind: "limit" };

function snapshotOutcome(state: Extract<OpenUISlotState, { kind: "snapshot" }>): OpenUISlotOutcome {
  const { snapshot } = state;
  if (snapshot.status === "ok" && snapshot.block) {
    return {
      kind: "block",
      componentId: snapshot.componentId,
      block: snapshot.block,
      ...(snapshot.blockId ? { blockId: snapshot.blockId } : {}),
      ...(snapshot.live ? { live: true } : {}),
    };
  }
  return {
    kind: "notice",
    title: snapshot.title,
    code: snapshot.errorCode ?? "component_block_invalid",
  };
}

function resolvedOutcome(
  entry: ResolveEntry | undefined,
  componentId: string,
  title: string
): OpenUISlotOutcome {
  if (entry === undefined || entry === "pending") return { kind: "loading", componentId, title };
  switch (entry.kind) {
    case "block":
      return {
        kind: "block",
        componentId,
        block: entry.block,
        ...(entry.blockId ? { blockId: entry.blockId } : {}),
        ...(entry.live ? { live: true } : {}),
      };
    case "notice":
      return { kind: "notice", title, code: entry.code };
    case "limit":
      return LIMIT;
    default:
      return NONE;
  }
}

export function slotOutcome(
  state: OpenUISlotState | undefined,
  results: ReadonlyMap<string, ResolveEntry>
): OpenUISlotOutcome {
  switch (state?.kind) {
    case "snapshot":
      return snapshotOutcome(state);
    case "pending":
      return { kind: "loading", componentId: state.componentId, title: state.title };
    case "inactive":
      return { kind: "notice", title: state.title, code: "component_extension_inactive" };
    case "limit":
      return LIMIT;
    case "resolve": {
      const entry = state.requestKey ? results.get(state.requestKey) : undefined;
      return resolvedOutcome(entry, state.componentId, state.title);
    }
    default:
      return NONE;
  }
}
