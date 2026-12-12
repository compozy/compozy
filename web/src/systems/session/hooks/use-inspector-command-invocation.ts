import { useSelector, useStore } from "@xstate/store-react";
import { useCallback } from "react";

import { SessionApiError } from "../adapters/session-api-errors";
import { sessionInspectorCommandInvocationLogic } from "../stores/session-inspector-command-invocation-store";
import type { SessionCommandPayload, SessionCommandsResponse } from "../types";
import { useInvokeSessionCommand } from "./use-invoke-session-command";

export interface InspectorCommandInvocation {
  /** Arguments typed per canonical token. */
  argsByToken: Record<string, string>;
  /** Accepted receipt per canonical token. */
  receiptByToken: Record<string, string>;
  /** Refusal message per canonical token. */
  errorByToken: Record<string, string>;
  /** The row the daemon refused as unadvertised; it may still be sent with opt-in. */
  refused: SessionCommandPayload | null;
  /** The row whose opt-in confirmation dialog is open. */
  confirming: SessionCommandPayload | null;
  /** The canonical tokens whose attempt is in flight. */
  pendingTokens: ReadonlySet<string>;
  setArgs: (command: SessionCommandPayload, value: string) => void;
  setConfirming: (command: SessionCommandPayload | null) => void;
  run: (command: SessionCommandPayload, allowUnadvertised?: boolean) => void;
}

function receiptLabel(advertised: boolean, turnId: string): string {
  if (!advertised) return "Sent (not advertised)";
  return turnId ? `Accepted · turn ${turnId}` : "Accepted";
}

/**
 * Owns the inspector's per-command arguments, receipts, and refusals. An
 * unadvertised refusal only offers an opt-in retry; every other refusal is final.
 *
 * The interaction state lives in an XState store, and every attempt settles
 * through its own promise: a second command's attempt never takes the first
 * one's result with it, so each started command keeps its completion handle.
 */
export function useInspectorCommandInvocation(
  workspaceId: string,
  sessionId: string,
  catalog?: SessionCommandsResponse
): InspectorCommandInvocation {
  const invoke = useInvokeSessionCommand(workspaceId, sessionId);
  const { mutateAsync } = invoke;
  const store = useStore(sessionInspectorCommandInvocationLogic);
  const state = useSelector(store, snapshot => snapshot.context);
  const revision = catalog?.revision;

  const run = useCallback(
    (command: SessionCommandPayload, allowUnadvertised = false) => {
      const token = command.canonical_token;
      // The typed arguments are read when the attempt starts, not when the
      // callback was created: the callback stays stable across keystrokes.
      const args = store.getSnapshot().context.argsByToken[token] ?? "";
      store.trigger.invocationStarted({ token });
      // Every attempt settles through its own promise, so a second command's
      // attempt never takes the first one's result with it.
      void mutateAsync({
        name: token.replace(/^\//u, ""),
        request: {
          args,
          expected_catalog_revision: revision,
          ...(allowUnadvertised ? { allow_unadvertised: true } : {}),
        },
      })
        .then(receipt => {
          store.trigger.invocationAccepted({
            token,
            receipt: receiptLabel(receipt.advertised, receipt.turn_id),
          });
        })
        .catch((error: unknown) => {
          store.trigger.invocationRefused({
            token,
            message: error instanceof Error ? error.message : String(error),
            unadvertised:
              error instanceof SessionApiError && error.code === "command_not_advertised"
                ? command
                : null,
          });
        });
    },
    [mutateAsync, revision, store]
  );

  const receiptByToken: Record<string, string> = {};
  const errorByToken: Record<string, string> = {};
  for (const [token, result] of Object.entries(state.resultByToken)) {
    if (result.receipt) receiptByToken[token] = result.receipt;
    if (result.error) errorByToken[token] = result.error;
  }

  return {
    argsByToken: { ...state.argsByToken },
    receiptByToken,
    errorByToken,
    refused: state.refused,
    confirming: state.confirming,
    pendingTokens: new Set(state.pendingTokens),
    setArgs: (command, value) => store.trigger.argsSet({ token: command.canonical_token, value }),
    setConfirming: command => store.trigger.confirmingSet({ command }),
    run,
  };
}
