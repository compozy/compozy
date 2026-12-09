import {
  toast,
  type ComponentBlockAction,
  type ComponentBlockActionContext,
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
  componentActionFailure,
  NO_COMPONENT_ACTION_IDS,
  SESSION_COMPONENT_ACTION_KINDS,
} from "../lib/component-actions";
import { sessionComponentActionsOptions } from "../lib/session-component-query-options";
import type { ComponentActionApprovalRequest } from "./use-component-action-approval";
import { useSendSessionPrompt } from "./use-session-prompt-actions";
import { useSessionComponentScope } from "./use-session-component-scope";

/** The message waiting for the operator's confirmation: a card action or a `choice` option. */
export type ComponentSendRequest =
  | { kind: "action"; action: ComponentBlockAction; draftVariant?: string; message: string }
  | { kind: "choice"; message: string };

interface ActionRun {
  action: ComponentBlockAction;
  draftVariant?: string;
}

function runBody(run: ActionRun) {
  return run.draftVariant ? { draft_variant: run.draftVariant } : {};
}

/**
 * Runs the actions of one transcript component block (`_uiux.md` S4, S5). Host-run actions show
 * only once the daemon lists their ids, so an archived session, a disabled extension, or a
 * missing grant leaves them absent. One action runs at a time per block: a second press while
 * it runs sends nothing. A `prompt_session` action and a `choice` option wait for the
 * send-to-session confirmation; a `tool` action that needs approval opens the approval dialog.
 */
export function useComponentBlockActions(blockId: string | null, block: TranscriptBlock) {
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
  const inFlight = useRef<string | null>(null);

  const settle = (run: ActionRun, result: SessionComponentActionResult) => {
    if (run.action.kind === "prompt_session") setSendRequest(null);
    if (result.approval_id) {
      setApproval({ approvalId: result.approval_id, title: run.action.title });
      return;
    }
    if (result.kind === "navigate") {
      const app = result.app ?? run.action.app ?? "";
      if (openApp?.(app) !== true) toast.error(`Couldn't open "${app}"`);
      return;
    }
    if (result.kind === "tool") toast.success("Done", { description: run.action.title });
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
      runBody(run),
      scope.computerId
    )
      .then(result => settle(run, result))
      .catch((error: unknown) => {
        setSendRequest(null);
        toast.error(`Couldn't run "${run.action.title}"`, {
          description: componentActionFailure(error),
        });
      })
      .finally(() => {
        inFlight.current = null;
        setPendingId(null);
      });
  };

  const onAction = (action: ComponentBlockAction, context: ComponentBlockActionContext) => {
    if (action.kind !== "prompt_session") {
      execute({ action, ...context });
      return;
    }
    setSendRequest({ kind: "action", action, ...context, message: action.content ?? "" });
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
          toast.error("Couldn't send the message", { description: error.message });
        },
      }
    );
  };

  const actions: ComponentBlockActionProps = {
    onAction,
    availableActionKinds: SESSION_COMPONENT_ACTION_KINDS,
    availableActionIds: available.data ?? NO_COMPONENT_ACTION_IDS,
    actionFeedback:
      pendingId === null ? { status: "idle" } : { status: "pending", actionId: pendingId },
    ...(scope.ready
      ? {
          onChoose: (option: ComponentBlockChoiceOption) =>
            setSendRequest({ kind: "choice", message: option.title }),
        }
      : {}),
  };

  const sendingAction = sendRequest !== null && sendRequest.kind === "action" ? sendRequest : null;

  return {
    scope,
    actions,
    send: {
      request: sendRequest,
      busy: scope.running,
      pending:
        sendingAction === null ? sendPrompt.isPending : pendingId === sendingAction.action.id,
      confirm: () => {
        if (sendingAction !== null) execute(sendingAction);
        else if (sendRequest !== null) sendChoice(sendRequest.message);
      },
      cancel: () => setSendRequest(null),
    },
    approval: { request: approval, close: () => setApproval(null) },
  };
}
