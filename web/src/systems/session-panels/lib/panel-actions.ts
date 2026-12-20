import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { SessionPanelApiError } from "../adapters/session-panels-api";
import type { PanelAction, PanelActionRequest, PanelBlock } from "../types";

/**
 * The action request body (ADR-007 decision 2). It names the binding by revision and action id.
 * The bound tool input never leaves the daemon, so it is never part of the body.
 */
function panelActionRequest(input: {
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

function newIdempotencyKey(): string {
  return globalThis.crypto.randomUUID();
}

/**
 * True when the daemon may have run the action: the request got no daemon answer, so the call
 * may have run with its response lost. A daemon error answer is a known outcome.
 */
export function panelActionOutcomeUnknown(error: unknown): boolean {
  return !(error instanceof SessionPanelApiError) || error.status === 0;
}

function sameActionIntent(previous: PanelActionRequest, next: PanelActionRequest): boolean {
  return (
    previous.action_id === next.action_id &&
    previous.confirmed === next.confirmed &&
    JSON.stringify(previous.fields ?? {}) === JSON.stringify(next.fields ?? {})
  );
}

/**
 * The request of one run (ADR-007 decision 7). A retry of an action whose last outcome is unknown
 * resends that request with its key, so the daemon returns the first result and runs nothing
 * twice, even when the panel drew a new revision in between. Other fields or another
 * confirmation make a new action with a new key.
 */
export function nextPanelActionRequest(
  unknownOutcome: PanelActionRequest | undefined,
  input: {
    revision: string;
    actionId: string;
    fields?: Record<string, unknown>;
    confirmed: boolean;
  }
): PanelActionRequest {
  const request = panelActionRequest({ ...input, idempotencyKey: "" });
  if (unknownOutcome && sameActionIntent(unknownOutcome, request)) return unknownOutcome;
  return { ...request, idempotency_key: newIdempotencyKey() };
}

/** The copy the host shows at an action after `action_stale`; the panel reloads at the same time. */
export const panelActionStaleMessage = m.panels_action_stale;

export type PanelActionFailure =
  | { kind: "denied"; message: string }
  | { kind: "stale"; message: string }
  | { kind: "failed"; message: string };

/** Maps a refused or failed action to what the host shows at that action (ADR-007 decision 4). */
export function panelActionFailure(
  error: unknown,
  locale: Locale = getLocale()
): PanelActionFailure {
  if (error instanceof SessionPanelApiError) {
    if (error.code === "tool_denied") return { kind: "denied", message: error.message };
    if (error.code === "action_stale") return { kind: "stale", message: panelActionStaleMessage() };
  }
  const message =
    error instanceof Error && error.message !== ""
      ? error.message
      : m.panels_the_action_failed({}, { locale });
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
  /** Per action id: the last request whose outcome is unknown; a retry resends it. */
  unknownOutcome: Record<string, PanelActionRequest>;
}

export const INITIAL_PANEL_ACTIONS: PanelActionsContext = {
  byAction: {},
  confirming: null,
  unknownOutcome: {},
};

function withUnknownOutcome(
  context: PanelActionsContext,
  actionId: string,
  request: PanelActionRequest | undefined
): PanelActionsContext {
  const unknownOutcome = { ...context.unknownOutcome };
  if (request) unknownOutcome[actionId] = request;
  else delete unknownOutcome[actionId];
  return { ...context, unknownOutcome };
}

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
    withUnknownOutcome(withStatus(context, event.actionId, null), event.actionId, undefined),
  /** `unknownOutcome`: the request got no daemon answer; the next run of the action resends it. */
  failed: (
    context: PanelActionsContext,
    event: { actionId: string; failure: PanelActionFailure; unknownOutcome?: PanelActionRequest }
  ): PanelActionsContext =>
    withUnknownOutcome(
      withStatus(context, event.actionId, {
        status: event.failure.kind === "denied" ? "denied" : "failed",
        message: event.failure.message,
      }),
      event.actionId,
      event.unknownOutcome
    ),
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
