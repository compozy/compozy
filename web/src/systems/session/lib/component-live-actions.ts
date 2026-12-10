// Actions of a live transcript card (`_spec.md` "Live data flow", S6 frame authority). A live
// frame adds `handler` actions, which run as live events. Its other host-run actions go to the
// daemon action route with the frame's `view_session` and `revision`, so the daemon runs the
// action as the operator saw it. A refused revision answers `component_action_stale`.

import type {
  ComponentBlockAction,
  ComponentBlockActionKind,
  ComponentBlockNode,
  TranscriptBlock,
} from "@compozy/ui";

import { SessionApiError } from "../adapters/session-api-errors";
import type { RunSessionComponentActionRequest } from "../adapters/session-component-api";
import { SESSION_COMPONENT_ACTION_KINDS } from "./component-actions";
import type { ComponentLiveFrameRef } from "./component-live-frame";

/** Kinds a live frame can run in a session transcript: the snapshot kinds plus `handler`. */
export const LIVE_COMPONENT_ACTION_KINDS: readonly ComponentBlockActionKind[] = [
  ...SESSION_COMPONENT_ACTION_KINDS,
  "handler",
];

const ACTIVE_DRAFT = "$active_draft";
const STALE_ACTION = "component_action_stale";

type DraftProps = Extract<ComponentBlockNode, { type: "draft" }>["props"];

function childNodes(node: ComponentBlockNode): readonly ComponentBlockNode[] {
  return node.type === "card" || node.type === "stack" ? (node.children ?? []) : [];
}

function collectActions(node: ComponentBlockNode, into: ComponentBlockAction[]): void {
  if (node.type === "actions") into.push(...node.props.items);
  for (const child of childNodes(node)) collectActions(child, into);
}

function findDraft(node: ComponentBlockNode): DraftProps | null {
  if (node.type === "draft") return node.props;
  for (const child of childNodes(node)) {
    const found = findDraft(child);
    if (found) return found;
  }
  return null;
}

function blockActions(block: TranscriptBlock): ComponentBlockAction[] {
  const actions: ComponentBlockAction[] = [];
  collectActions(block.root, actions);
  return actions;
}

/** Ids of the frame's `handler` actions. They run as live events, so the daemon never lists them. */
export function liveHandlerActionIds(block: TranscriptBlock): string[] {
  const ids: string[] = [];
  for (const action of blockActions(block)) {
    if (action.kind === "handler") ids.push(action.id);
  }
  return ids;
}

/** The `prompt_session` action with `id` in `block`; `null` when the block no longer has it. */
export function findPromptAction(block: TranscriptBlock, id: string): ComponentBlockAction | null {
  return (
    blockActions(block).find(action => action.id === id && action.kind === "prompt_session") ?? null
  );
}

/** The message a `prompt_session` action sends from `block`. `$active_draft` reads the variant. */
export function promptActionMessage(
  block: TranscriptBlock,
  action: ComponentBlockAction,
  draftVariant: string | undefined
): string {
  if (action.content !== ACTIVE_DRAFT) return action.content ?? "";
  const draft = findDraft(block.root);
  if (!draft) return "";
  const variants = draft.variants ?? [];
  const picked = variants.find(variant => variant.id === draftVariant) ?? variants[0];
  return picked?.body ?? draft.body;
}

/** The action route body: the picked draft variant and, for a live card, the frame it ran in. */
export function componentActionBody(
  draftVariant: string | undefined,
  frame: ComponentLiveFrameRef | null
): RunSessionComponentActionRequest {
  return {
    ...(draftVariant ? { draft_variant: draftVariant } : {}),
    ...(frame ? { view_session: frame.viewSession, revision: frame.revision } : {}),
  };
}

/** True when the daemon refused the action because the card moved past the frame it ran in. */
export function isStaleComponentAction(error: unknown): boolean {
  return error instanceof SessionApiError && error.code === STALE_ACTION;
}
