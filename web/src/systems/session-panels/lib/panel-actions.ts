import { SessionPanelApiError } from "../adapters/session-panels-api";
import type { PanelAction, PanelActionRequest, PanelBlock } from "../types";

/**
 * The action request body (ADR-007 decision 2). It names the binding by revision and action id.
 * The bound tool input never leaves the daemon, so it is never part of the body.
 */
export function panelActionRequest(input: {
  revision: string;
  actionId: string;
  fields?: Record<string, unknown>;
  confirmed: boolean;
  idempotencyKey: string;
}): PanelActionRequest {
  const body: PanelActionRequest = {
    revision: input.revision,
    action_id: input.actionId,
    confirmed: input.confirmed,
    idempotency_key: input.idempotencyKey,
  };
  if (input.fields && Object.keys(input.fields).length > 0) body.fields = input.fields;
  return body;
}

export function newIdempotencyKey(): string {
  return globalThis.crypto.randomUUID();
}

/** The copy the host shows at an action after `action_stale`; the panel reloads at the same time. */
export const PANEL_ACTION_STALE_MESSAGE = "This changed. Try again.";

export type PanelActionFailure =
  | { kind: "denied"; message: string }
  | { kind: "stale"; message: string }
  | { kind: "failed"; message: string };

/** Maps a refused or failed action to what the host shows at that action (ADR-007 decision 4). */
export function panelActionFailure(error: unknown): PanelActionFailure {
  if (error instanceof SessionPanelApiError) {
    if (error.code === "tool_denied") return { kind: "denied", message: error.message };
    if (error.code === "action_stale")
      return { kind: "stale", message: PANEL_ACTION_STALE_MESSAGE };
  }
  const message =
    error instanceof Error && error.message !== "" ? error.message : "The action failed.";
  return { kind: "failed", message };
}

/**
 * An action or menu block may carry its binding inline (`tool`, `label`, `input` on the block)
 * instead of in `action`. Both forms resolve to one `PanelAction`.
 */
export function blockAction(block: PanelBlock): PanelAction | null {
  if (block.action) return block.action;
  if (!block.tool || !block.id || !block.label) return null;
  return {
    id: block.id,
    label: block.label,
    tool: block.tool,
    input: block.input ?? {},
    ...(block.confirm ? { confirm: block.confirm } : {}),
    ...(block.tone ? { tone: block.tone } : {}),
  };
}

export type PanelActionStatus =
  | { status: "running" }
  | { status: "denied"; message: string }
  | { status: "failed"; message: string };

export interface PanelActionsContext {
  /** Per action id. No entry: the action is idle. */
  byAction: Record<string, PanelActionStatus>;
  /** The action whose host-drawn confirmation is open. */
  confirming: { action: PanelAction; revision: string; fields?: Record<string, unknown> } | null;
}

export const INITIAL_PANEL_ACTIONS: PanelActionsContext = { byAction: {}, confirming: null };

function withStatus(
  context: PanelActionsContext,
  actionId: string,
  status: PanelActionStatus | null
): PanelActionsContext {
  const byAction = { ...context.byAction };
  if (status) byAction[actionId] = status;
  else delete byAction[actionId];
  return { ...context, byAction };
}

export const panelActionTransitions = {
  confirmRequested: (
    context: PanelActionsContext,
    event: { action: PanelAction; revision: string; fields?: Record<string, unknown> }
  ): PanelActionsContext => ({
    ...context,
    confirming: { action: event.action, fields: event.fields, revision: event.revision },
  }),
  confirmClosed: (context: PanelActionsContext): PanelActionsContext =>
    context.confirming ? { ...context, confirming: null } : context,
  started: (context: PanelActionsContext, event: { actionId: string }): PanelActionsContext =>
    withStatus(context, event.actionId, { status: "running" }),
  succeeded: (context: PanelActionsContext, event: { actionId: string }): PanelActionsContext =>
    withStatus(context, event.actionId, null),
  failed: (
    context: PanelActionsContext,
    event: { actionId: string; failure: PanelActionFailure }
  ): PanelActionsContext =>
    withStatus(context, event.actionId, {
      status: event.failure.kind === "denied" ? "denied" : "failed",
      message: event.failure.message,
    }),
  /** A new panel tree has new bindings; a denial or an error of the old one no longer applies. */
  reset: (context: PanelActionsContext): PanelActionsContext => {
    const running = Object.entries(context.byAction).filter(
      ([, status]) => status.status === "running"
    );
    return { ...context, byAction: Object.fromEntries(running) };
  },
};

export function actionIsRunning(context: PanelActionsContext, actionId: string): boolean {
  return context.byAction[actionId]?.status === "running";
}
