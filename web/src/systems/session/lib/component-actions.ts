// Transcript component actions (`_uiux.md` S4, S5): which action kinds the session host runs,
// whether a block has any action the daemon must authorize, and the operator-facing sentence
// for a refused action. `url` and `copy` run in the renderer and never reach the daemon.

import {
  toast,
  type ComponentBlockActionKind,
  type ComponentBlockNode,
  type TranscriptBlock,
} from "@compozy/ui";

import { SessionApiError } from "../adapters/session-api-errors";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";

/**
 * Kinds a snapshot block can run in a session transcript. `handler` needs a live frame (S7),
 * so a snapshot never shows it.
 */
export const SESSION_COMPONENT_ACTION_KINDS: readonly ComponentBlockActionKind[] = [
  "tool",
  "url",
  "copy",
  "navigate",
  "prompt_session",
];

/**
 * Kinds a card runs in a read-only transcript: the ones that write nothing to the session.
 * `navigate` opens an app, so only `tool`, `prompt_session`, and live `handler` are absent.
 */
export const READ_ONLY_COMPONENT_ACTION_KINDS: readonly ComponentBlockActionKind[] = [
  "url",
  "copy",
  "navigate",
];

/** No host-run action is allowed until the daemon lists the block's action ids. */
export const NO_COMPONENT_ACTION_IDS: readonly string[] = [];

function nodeHasHostActions(node: ComponentBlockNode): boolean {
  if (node.type === "actions") {
    return node.props.items.some(item => item.kind !== "url" && item.kind !== "copy");
  }
  if (node.type === "card" || node.type === "stack") {
    return (node.children ?? []).some(nodeHasHostActions);
  }
  return false;
}

/** True when the block has an action only the daemon can authorize and run. */
export function blockHasHostActions(block: TranscriptBlock): boolean {
  return nodeHasHostActions(block.root);
}

const INVALID_INPUT = "component_action_invalid_input";

const ACTION_FAILURES: Record<string, string> = {
  component_action_forbidden: "The extension isn't allowed to run this action.",
  component_extension_inactive: "The extension is disabled.",
  [INVALID_INPUT]: "The extension rejected the action's input.",
  component_action_stale: "The card changed. Check it and try again.",
  component_action_not_found: "This action is no longer on the card.",
  component_block_not_found: "This card is no longer in the session.",
};

/** The sentence under a failed action's toast; the daemon message for an unknown code. */
export function componentActionFailure(error: unknown): string {
  const code = error instanceof SessionApiError ? error.code : null;
  if (code && Object.hasOwn(ACTION_FAILURES, code)) return ACTION_FAILURES[code] ?? "";
  return error instanceof Error ? error.message : "Something went wrong.";
}

/**
 * The toast of a refused action. Invalid input reads "Action failed: invalid input" with the
 * action title (US-006.EC-4). Other refusals name the action and give the reason.
 */
export function toastComponentActionFailure(title: string, error: unknown): void {
  if (error instanceof SessionApiError && error.code === INVALID_INPUT) {
    toast.error("Action failed: invalid input", { description: title });
    return;
  }
  toast.error(`Couldn't run "${title}"`, { description: componentActionFailure(error) });
}

/** True while an approval still waits for a decision or its tool still runs. */
export function componentApprovalSettling(
  status: ComponentToolApprovalStatus | undefined
): boolean {
  return (
    !status ||
    status.approval_status === "pending" ||
    (status.approval_status === "approved" && status.execution_status === "dispatching")
  );
}

const APPROVAL_POLL_MS = 1_000;
const APPROVAL_POLL_LIMIT = 120;

function delay(ms: number): Promise<void> {
  return new Promise(resolve => {
    setTimeout(resolve, ms);
  });
}

/**
 * Reads an approved action until its tool finishes. The daemon runs the tool after the decision,
 * so the first status after approving usually reads `dispatching`.
 */
export async function settleComponentApproval(
  status: ComponentToolApprovalStatus,
  read: () => Promise<ComponentToolApprovalStatus>
): Promise<ComponentToolApprovalStatus> {
  let current = status;
  for (let reads = 0; componentApprovalSettling(current) && reads < APPROVAL_POLL_LIMIT; reads++) {
    await delay(APPROVAL_POLL_MS);
    current = await read();
  }
  return current;
}

/** The operator-facing outcome of a decided approval; `null` when the operator denied it. */
export function componentApprovalOutcome(
  status: ComponentToolApprovalStatus
): { tone: "success" | "error"; message: string } | null {
  if (status.approval_status === "denied") return null;
  if (status.approval_status === "timeout") {
    return { tone: "error", message: "The approval expired. The action did not run." };
  }
  if (status.approval_status === "canceled") {
    return { tone: "error", message: "The approval was canceled. The action did not run." };
  }
  if (status.execution_status === "completed") return { tone: "success", message: "Done" };
  if (status.execution_status === "uncertain") {
    return { tone: "error", message: "The action's result could not be confirmed." };
  }
  return { tone: "error", message: "The action failed." };
}
