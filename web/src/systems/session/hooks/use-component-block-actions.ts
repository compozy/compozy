import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import {
  toast,
  type ComponentBlockAction,
  type ComponentBlockActionContext,
  type ComponentBlockActionKind,
  type ComponentBlockActionProps,
  type ComponentBlockChoiceOption,
  type TranscriptBlock,
} from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { useRef, useState } from "react";

import { createClientId } from "@/lib/client-id";
import { useOpenOsApp } from "@/systems/os";

import {
  runSessionComponentAction,
  type SessionComponentActionResult,
} from "../adapters/session-component-api";
import {
  blockHasHostActions,
  NO_COMPONENT_ACTION_IDS,
  READ_ONLY_COMPONENT_ACTION_KINDS,
  SESSION_COMPONENT_ACTION_KINDS,
  toastComponentActionFailure,
} from "../lib/component-actions";
import {
  componentActionBody,
  findPromptAction,
  isStaleComponentAction,
  LIVE_COMPONENT_ACTION_KINDS,
  liveHandlerActionIds,
  promptActionMessage,
} from "../lib/component-live-actions";
import type {
  ComponentLiveActions,
  ComponentLiveFrame,
  ComponentLiveFrameRef,
} from "../lib/component-live-frame";
import { sessionComponentActionsOptions } from "../lib/session-component-query-options";
import type { ComponentActionApprovalRequest } from "./use-component-action-approval";
import { useSendSessionPrompt } from "./use-session-prompt-actions";
import { useSessionComponentScope } from "./use-session-component-scope";

interface ActionRun {
  action: ComponentBlockAction;
  draftVariant?: string;
  /** The live frame the action runs in; `null` for a snapshot card. */
  frame: ComponentLiveFrameRef | null;
}

/**
 * The message waiting for the operator's confirmation: a card action or a `choice` option.
 * `changed` marks an action the daemon refused as stale: it then shows the current card's text.
 */
export type ComponentSendRequest =
  | (ActionRun & { kind: "action"; message: string; changed: boolean })
  | { kind: "choice"; message: string };

/**
 * After a stale refusal, the confirmation follows the current card: its text and its frame come
 * from the same render, so Send always posts the revision whose text the operator reads.
 */
function currentSendRequest(
  request: ComponentSendRequest | null,
  block: TranscriptBlock,
  frame: ComponentLiveFrameRef | null
): ComponentSendRequest | null {
  if (request?.kind !== "action" || !request.changed) return request;
  const action = findPromptAction(block, request.action.id);
  if (!action) return request;
  return {
    ...request,
    action,
    frame,
    message: promptActionMessage(block, action, request.draftVariant),
  };
}

function markChanged(request: ComponentSendRequest | null): ComponentSendRequest | null {
  return request?.kind === "action" ? { ...request, changed: true } : request;
}

/**
 * The host-run action ids the card shows. A live card uses its current frame: the declarative
 * ids the daemon allows at that revision plus the frame's `handler` ids. A snapshot card uses
 * the daemon's list for the persisted block.
 */
function actionIds(
  daemonIds: readonly string[] | undefined,
  live: ComponentLiveActions | null
): readonly string[] {
  if (!live) return daemonIds ?? NO_COMPONENT_ACTION_IDS;
  return [...live.frame.actionIds, ...liveHandlerActionIds(live.frame.block)];
}

/** The kinds the card runs: a read-only transcript writes nothing; a live card adds `handler`. */
function actionKinds(
  readOnly: boolean,
  live: ComponentLiveActions | null
): readonly ComponentBlockActionKind[] {
  if (readOnly) return READ_ONLY_COMPONENT_ACTION_KINDS;
  return live ? LIVE_COMPONENT_ACTION_KINDS : SESSION_COMPONENT_ACTION_KINDS;
}

/**
 * How long a `handler` press shows pending without a new frame: the daemon's 3 s acknowledgement
 * budget (`_spec.md` Business Rule 13). A missed budget lets the operator press again.
 */
const HANDLER_ACK_BUDGET_MS = 3_000;

/**
 * A pressed `handler` action. It shows pending until the next frame, the refusal, or the end of
 * the acknowledgement budget.
 */
interface HandlerPress {
  actionId: string;
  frame: ComponentLiveFrame;
}

/**
 * Runs the actions of one transcript component block (`_uiux.md` S4, S5). Host-run actions show
 * only once the daemon lists their ids, so an archived session, a disabled extension, or a
 * missing grant leaves them absent. One action runs at a time per block: a second press while
 * it runs sends nothing. A `prompt_session` action and a `choice` option wait for the
 * send-to-session confirmation; a `tool` action that needs approval opens the approval dialog.
 * On a live card (`live`), `handler` actions run as live events and every other host-run action
 * addresses the current frame. `block` stays the persisted snapshot. In a read-only transcript
 * the card still shows its live frames, but only `url`, `copy`, and `navigate` actions run.
 */
export function useComponentBlockActions(
  blockId: string | null,
  block: TranscriptBlock,
  live: ComponentLiveActions | null = null
) {
  const locale = useLocale();

  const scope = useSessionComponentScope();
  const openApp = useOpenOsApp();
  const sendPrompt = useSendSessionPrompt({ workspaceId: scope.workspaceId });
  const daemonActions = blockId !== null && blockHasHostActions(block);
  const available = useQuery(
    sessionComponentActionsOptions(
      scope.workspaceId,
      scope.sessionId,
      scope.profile,
      blockId ?? "",
      { enabled: daemonActions && scope.ready, computerId: scope.computerId }
    )
  );
  const [pendingId, setPendingId] = useState<string | null>(null);
  const [sendRequest, setSendRequest] = useState<ComponentSendRequest | null>(null);
  const [approval, setApproval] = useState<ComponentActionApprovalRequest | null>(null);
  const [handlerPress, setHandlerPress] = useState<HandlerPress | null>(null);
  const inFlight = useRef<string | null>(null);
  // A handler press is pending while its frame is still the current one.
  const handlerPending =
    handlerPress !== null && live?.frame === handlerPress.frame ? handlerPress.actionId : null;

  const settle = (run: ActionRun, result: SessionComponentActionResult) => {
    if (run.action.kind === "prompt_session") setSendRequest(null);
    if (result.approval_id) {
      setApproval({ approvalId: result.approval_id, title: run.action.title });
      return;
    }
    if (result.kind === "navigate") {
      const app = result.app ?? run.action.app ?? "";
      if (openApp?.(app) !== true)
        toast.error(m.session_actions_couldnt_open_app({ app }, { locale }));
      return;
    }
    if (result.kind === "tool")
      toast.success(m.session_actions_done({}, { locale }), { description: run.action.title });
  };

  const execute = (run: ActionRun) => {
    if (blockId === null || inFlight.current !== null) return;
    inFlight.current = run.action.id;
    setPendingId(run.action.id);
    runSessionComponentAction(
      scope.sessionId,
      blockId,
      run.action.id,
      scope.profile || undefined,
      componentActionBody(run.draftVariant, run.frame),
      scope.computerId
    )
      .then(result => settle(run, result))
      .catch((error: unknown) => {
        if (run.action.kind === "prompt_session" && isStaleComponentAction(error)) {
          setSendRequest(markChanged);
          return;
        }
        setSendRequest(null);
        toastComponentActionFailure(run.action.title, error, locale);
      })
      .finally(() => {
        inFlight.current = null;
        setPendingId(null);
      });
  };

  const sendHandler = (action: ComponentBlockAction) => {
    if (!live || !action.handler || handlerPending !== null || inFlight.current !== null) return;
    const press: HandlerPress = { actionId: action.id, frame: live.frame };
    const release = () => setHandlerPress(current => (current === press ? null : current));
    setHandlerPress(press);
    setTimeout(release, HANDLER_ACK_BUDGET_MS);
    live.sendHandler(action.handler).catch((error: unknown) => {
      release();
      toastComponentActionFailure(action.title, error, locale);
    });
  };

  const kinds = actionKinds(scope.readOnly, live);

  const onAction = (action: ComponentBlockAction, context: ComponentBlockActionContext) => {
    if (!kinds.includes(action.kind)) return;
    if (action.kind === "handler") {
      sendHandler(action);
      return;
    }
    const run: ActionRun = { action, ...context, frame: live?.frame ?? null };
    if (action.kind !== "prompt_session") {
      execute(run);
      return;
    }
    setSendRequest({ kind: "action", ...run, message: action.content ?? "", changed: false });
  };

  const sendChoice = (message: string) => {
    sendPrompt.mutate(
      {
        id: scope.sessionId,
        idempotencyKey: createClientId(),
        messageId: createClientId(),
        message,
      },
      {
        onSuccess: () => setSendRequest(null),
        onError: error => {
          setSendRequest(null);
          toast.error(m.session_actions_couldnt_send_the_message({}, { locale }), {
            description: error.message,
          });
        },
      }
    );
  };

  const shownPending = pendingId ?? handlerPending;
  const actions: ComponentBlockActionProps = {
    onAction,
    availableActionKinds: kinds,
    availableActionIds: actionIds(available.data, live),
    actionFeedback:
      shownPending === null ? { status: "idle" } : { status: "pending", actionId: shownPending },
    ...(scope.acceptsMessages
      ? {
          onChoose: (option: ComponentBlockChoiceOption) =>
            setSendRequest({ kind: "choice", message: option.title }),
        }
      : {}),
  };

  const shown = currentSendRequest(sendRequest, live?.frame.block ?? block, live?.frame ?? null);
  const sendingAction = shown?.kind === "action" ? shown : null;

  return {
    scope,
    actions,
    send: {
      request: shown,
      changed: sendingAction?.changed === true,
      busy: scope.running,
      pending:
        sendingAction === null ? sendPrompt.isPending : pendingId === sendingAction.action.id,
      confirm: () => {
        if (sendingAction !== null) execute(sendingAction);
        else if (shown !== null) sendChoice(shown.message);
      },
      cancel: () => setSendRequest(null),
    },
    approval: { request: approval, close: () => setApproval(null) },
  };
}
