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
  BlockActionHandler,
  ChoiceOption,
  ComponentActionFeedback,
  ComponentBlockActionProps,
  DraftNode,
  ExtensionStatus,
  SourceItem,
} from "./types";

/** The token an action's `content` uses to mean "the draft variant the operator picked". */
export const ACTIVE_DRAFT_TOKEN = "$active_draft";

export const DEFAULT_ACTION_KINDS: readonly ActionKind[] = ["url", "copy"];

export interface BlockActionsValue {
  loadImage?: ComponentBlockActionProps["loadImage"];
  available: ReadonlySet<ActionKind>;
  /** Host-run action ids the daemon allows now; `null` when the host does not filter by id. */
  availableIds: ReadonlySet<string> | null;
  onAction?: BlockActionHandler;
  onChoose?: (option: ChoiceOption) => void;
  feedback: ComponentActionFeedback;
  extensionStatus: ExtensionStatus;
}

const FEEDBACK_IDLE: ComponentActionFeedback = { status: "idle" };

export const BlockActionsContext = createContext<BlockActionsValue>({
  available: new Set(DEFAULT_ACTION_KINDS),
  availableIds: null,
  feedback: FEEDBACK_IDLE,
  extensionStatus: "active",
});

/** The actions context of one block from its host wiring. */
export function blockActionsValue(
  props: ComponentBlockActionProps,
  extensionStatus: ExtensionStatus
): BlockActionsValue {
  return {
    available: new Set(props.availableActionKinds ?? DEFAULT_ACTION_KINDS),
    availableIds: props.availableActionIds ? new Set(props.availableActionIds) : null,
    loadImage: props.loadImage,
    onAction: props.onAction,
    onChoose: props.onChoose,
    feedback: props.actionFeedback ?? FEEDBACK_IDLE,
    extensionStatus,
  };
}

/** `url` and `copy` run in the renderer; every other kind runs through the host. */
export function isHostRunAction(action: BlockAction): boolean {
  return action.kind !== "url" && action.kind !== "copy";
}

/** True when the host can run the action now: its kind is available and, if filtered, its id. */
export function isActionAvailable(action: BlockAction, value: BlockActionsValue): boolean {
  if (!value.available.has(action.kind)) return false;
  if (!isHostRunAction(action) || value.availableIds === null) return true;
  return value.availableIds.has(action.id);
}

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

/** The variant id the daemon reads for `$active_draft` content; absent for other content. */
export function actionDraftVariant(
  action: BlockAction,
  draft: BlockDraftValue
): string | undefined {
  if (action.content !== ACTIVE_DRAFT_TOKEN) return undefined;
  return draft.selectedId ?? undefined;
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
