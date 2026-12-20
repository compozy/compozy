import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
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
  /** The name of a command the catalog does not list, typed by the operator. */
  unlistedName: string;
  /** The canonical token of the unlisted command the operator typed. */
  unlistedToken: string;
  setArgs: (command: SessionCommandPayload, value: string) => void;
  setConfirming: (command: SessionCommandPayload | null) => void;
  setUnlistedName: (value: string) => void;
  run: (command: SessionCommandPayload, allowUnadvertised?: boolean) => void;
  /** Runs a command the catalog does not list, to earn the refusal that offers the opt-in. */
  runUnlisted: () => void;
}

function receiptLabel(advertised: boolean, turnId: string, locale: Locale = getLocale()): string {
  if (!advertised) return m.session_actions_sent_not_advertised_2({}, { locale });
  return turnId
    ? m.session_actions_accepted_turn_turn_id({ turn_id: turnId }, { locale })
    : m.session_actions_accepted({}, { locale });
}

/** The bare command name of a canonical token: "/deploy" reads as "deploy". */
function bareToken(token: string): string {
  return token.replace(/^\//u, "");
}

/** The canonical token of a bare command name: "deploy" reads as "/deploy". */
function canonicalToken(name: string): string {
  const bare = bareToken(name.trim());
  return bare === "" ? "" : `/${bare}`;
}

/**
 * A row the catalog does not list. It is not a catalog row: the daemon owns the
 * truth about whether the agent announced the command, so this one only
 * carries the token the operator typed and the args beside it.
 */
function unlistedRow(token: string): SessionCommandPayload {
  return {
    id: `unlisted:${bareToken(token)}`,
    canonical_token: token,
    display_name: token,
    description: "",
    lane: "agent",
    source: { kind: "acp", scope: "session" },
    placements: ["standalone"],
    available: true,
  };
}

/** Reports whether a row names a command the catalog does not list. */
function isUnlistedRow(command: SessionCommandPayload): boolean {
  return command.id.startsWith("unlisted:");
}

/**
 * The row of a command the operator named by hand. The catalog does not list
 * it, so the daemon owns the truth about whether the agent announced it.
 */
export function unlistedCommandRow(token: string): SessionCommandPayload {
  return unlistedRow(canonicalToken(token));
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
  const locale = useLocale();

  const invoke = useInvokeSessionCommand(workspaceId, sessionId);
  const { mutateAsync } = invoke;
  const store = useStore(sessionInspectorCommandInvocationLogic);
  const state = useSelector(store, snapshot => snapshot.context);
  const revision = catalog?.revision;

  const attempt = useCallback(
    (command: SessionCommandPayload, allowUnadvertised: boolean, expectedRevision?: string) => {
      const token = command.canonical_token;
      // The typed arguments are read when the attempt starts, not when the
      // callback was created: the callback stays stable across keystrokes.
      const args = store.getSnapshot().context.argsByToken[token] ?? "";
      store.trigger.invocationStarted({ token });
      // Every attempt settles through its own promise, so a second command's
      // attempt never takes the first one's result with it.
      void mutateAsync({
        name: bareToken(token),
        request: {
          args,
          ...(expectedRevision ? { expected_catalog_revision: expectedRevision } : {}),
          ...(allowUnadvertised ? { allow_unadvertised: true } : {}),
        },
      })
        .then(receipt => {
          store.trigger.invocationAccepted({
            token,
            receipt: receiptLabel(receipt.advertised, receipt.turn_id, locale),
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
    [mutateAsync, store, locale]
  );

  const run = useCallback(
    (command: SessionCommandPayload, allowUnadvertised = false) => {
      // A name the catalog does not list has no catalog revision to check: the
      // daemon owns the truth about what the agent announced, and it refuses
      // the name it does not know. The revision is only the catalog's fence.
      const expected = isUnlistedRow(command) ? undefined : revision;
      attempt(command, allowUnadvertised, expected);
    },
    [attempt, revision]
  );

  const runUnlisted = useCallback(() => {
    const token = canonicalToken(store.getSnapshot().context.unlistedName);
    if (token === "") return;
    attempt(unlistedRow(token), false, undefined);
  }, [attempt, store]);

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
    unlistedName: state.unlistedName,
    unlistedToken: canonicalToken(state.unlistedName),
    setArgs: (command, value) => store.trigger.argsSet({ token: command.canonical_token, value }),
    setConfirming: command => store.trigger.confirmingSet({ command }),
    setUnlistedName: value => store.trigger.unlistedNameSet({ value }),
    run,
    runUnlisted,
  };
}
