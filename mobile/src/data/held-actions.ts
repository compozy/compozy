import type { components } from "@compozy/client";
import type { PendingInteraction } from "@compozy/client-core";

import type { RequestTarget } from "./needs-you";

type Schema = components["schemas"];
export type Approval = Schema["ToolApprovalStatusResponse"];
export type Operation = Schema["ExternalOperation"];
export type HeldAction =
  | { approval: Approval; operation?: never }
  | { operation: Operation; approval?: never };
export type HeldDecision =
  | Schema["ResolveToolApprovalRequest"]
  | Pick<Schema["ResolveOperationRequest"], "sent">;

export interface HeldActionsApi {
  list(computerId: string): Promise<HeldAction[]>;
  read(target: RequestTarget): Promise<HeldAction>;
  resolve(target: RequestTarget, action: HeldAction, decision: HeldDecision): Promise<HeldAction>;
}

/** A decision can finish while the effect still needs a result or an acknowledgement. */
export function heldNeedsAttention(held?: HeldAction) {
  const status = held?.approval?.execution_status;
  return (
    held?.operation?.state === "uncertain" ||
    status === "dispatching" ||
    status === "failed" ||
    status === "uncertain"
  );
}

export function heldInteraction(action: HeldAction): PendingInteraction | null {
  const { approval, operation } = action;
  const id = approval?.approval_id ?? operation?.id;
  const session = approval?.session_id ?? operation?.session_id;
  const created = approval?.requested_at ?? operation?.created_at;
  if (!id || !session || !created) return null;
  return {
    kind: operation ? "operation" : "approval",
    interaction_id: id,
    provider_request_id: id,
    session_id: session,
    created_at: created,
    status: "pending",
    title: approval?.title,
    tool_id: approval?.tool_id ?? operation?.tool_id,
  };
}
