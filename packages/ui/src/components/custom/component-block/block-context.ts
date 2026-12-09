/**
 * Contexts that coordinate sibling nodes inside one `ComponentBlock`:
 * - actions: which action kinds the host runs, the host callback, and action feedback;
 * - sources: `[n]` markers in `markdown` link to the block's `sources` items;
 * - draft: the variant the operator picked, used by `$active_draft` action content;
 * - slots: host-rendered content for slot nodes (the extension nodes of an `openui` fence).
 */
import { createContext, type ReactNode } from "react";

import type {
  ActionKind,
  BlockAction,
  ComponentActionFeedback,
  DraftNode,
  ExtensionStatus,
  SourceItem,
} from "./types";

/** The token an action's `content` uses to mean "the draft variant the operator picked". */
export const ACTIVE_DRAFT_TOKEN = "$active_draft";

export const DEFAULT_ACTION_KINDS: readonly ActionKind[] = ["url", "copy"];

export interface BlockActionsValue {
  available: ReadonlySet<ActionKind>;
  onAction?: (action: BlockAction) => void;
  feedback: ComponentActionFeedback;
  extensionStatus: ExtensionStatus;
}

export const BlockActionsContext = createContext<BlockActionsValue>({
  available: new Set(DEFAULT_ACTION_KINDS),
  feedback: { status: "idle" },
  extensionStatus: "active",
});

export const BlockSourcesContext = createContext<readonly SourceItem[] | null>(null);

export interface BlockDraftValue {
  draft: DraftNode["props"] | null;
  selectedId: string | null;
  select: (variantId: string) => void;
}

export const BlockDraftContext = createContext<BlockDraftValue>({
  draft: null,
  selectedId: null,
  select: () => {},
});

/** Body of the draft variant the operator picked, or the draft body when there are no variants. */
export function activeDraftBody(value: BlockDraftValue): string | null {
  const { draft, selectedId } = value;
  if (!draft) return null;
  const variants = draft.variants ?? [];
  const picked = variants.find(variant => variant.id === selectedId) ?? variants[0];
  return picked?.body ?? draft.body;
}

/** Resolves `$active_draft` in an action's `content`. */
export function resolveActionContent(
  action: BlockAction,
  draft: BlockDraftValue
): string | undefined {
  if (action.content === ACTIVE_DRAFT_TOKEN) return activeDraftBody(draft) ?? undefined;
  return action.content;
}

/** Node type of a host-filled slot inside a block tree. The daemon never sends it. */
export const BLOCK_SLOT_TYPE = "openui-slot";

/** Host content of each slot node, by slot key. */
export const BlockSlotsContext = createContext<ReadonlyMap<string, ReactNode> | null>(null);
