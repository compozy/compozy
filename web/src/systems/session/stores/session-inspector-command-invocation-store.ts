import { createStoreLogic } from "@xstate/store";

import type { SessionCommandPayload } from "../types";

/**
 * The inspector's per-command result. One command owns one result at a time:
 * a new attempt replaces the previous receipt or refusal, so a refusal never
 * sits beside the receipt of an earlier attempt.
 */
export interface SessionInspectorCommandResult {
  /** The accepted receipt, when the last attempt was accepted. */
  receipt?: string;
  /** The refusal message, when the last attempt was refused. */
  error?: string;
}

interface SessionInspectorCommandInvocationContext {
  /** Each command's arguments, keyed by its canonical token. */
  argsByToken: Record<string, string>;
  /** Each command's last result, keyed by its canonical token. */
  resultByToken: Record<string, SessionInspectorCommandResult>;
  /** The commands whose attempt is in flight, keyed by their canonical token. */
  pendingTokens: string[];
  /** The row the daemon refused as unadvertised; it may still be sent with opt-in. */
  refused: SessionCommandPayload | null;
  /** The row whose opt-in confirmation dialog is open. */
  confirming: SessionCommandPayload | null;
  /** The name of a command the catalog does not list, typed by the operator. */
  unlistedName: string;
}

function withoutResult(
  record: Record<string, SessionInspectorCommandResult>,
  key: string
): Record<string, SessionInspectorCommandResult> {
  const { [key]: _previous, ...rest } = record;
  return rest;
}

/**
 * The inspector's command interaction state: the typed arguments, each command's
 * last result, the attempts in flight, and the unadvertised opt-in dialog.
 *
 * Every started attempt keeps its own completion handle: the pending set names
 * the tokens in flight, so a second command's attempt never takes the first
 * one's result with it, and each token's receipt or refusal lands on the token
 * that started it. One command's result never clears another's.
 */
export const sessionInspectorCommandInvocationLogic = createStoreLogic({
  context: (): SessionInspectorCommandInvocationContext => ({
    argsByToken: {},
    resultByToken: {},
    pendingTokens: [],
    refused: null,
    confirming: null,
    unlistedName: "",
  }),
  on: {
    /** Typing arguments for one command touches no other command's state. */
    argsSet: (
      context,
      { token, value }: { token: string; value: string }
    ): SessionInspectorCommandInvocationContext => ({
      ...context,
      argsByToken: { ...context.argsByToken, [token]: value },
    }),
    /**
     * A new attempt owns its command's result: the previous receipt or refusal
     * leaves before the daemon answers, so a refusal never shows beside an
     * older acceptance.
     */
    invocationStarted: (
      context,
      { token }: { token: string }
    ): SessionInspectorCommandInvocationContext => ({
      ...context,
      resultByToken: withoutResult(context.resultByToken, token),
      pendingTokens: context.pendingTokens.includes(token)
        ? context.pendingTokens
        : [...context.pendingTokens, token],
      refused: context.refused?.canonical_token === token ? null : context.refused,
      confirming: context.confirming?.canonical_token === token ? null : context.confirming,
    }),
    /**
     * The accepted receipt of one attempt replaces that command's result alone.
     * The opt-in offer of that command leaves with it; another command's offer
     * stays.
     */
    invocationAccepted: (
      context,
      { token, receipt }: { token: string; receipt: string }
    ): SessionInspectorCommandInvocationContext => ({
      ...context,
      resultByToken: { ...context.resultByToken, [token]: { receipt } },
      pendingTokens: context.pendingTokens.filter(pending => pending !== token),
      refused: context.refused?.canonical_token === token ? null : context.refused,
      confirming: context.confirming?.canonical_token === token ? null : context.confirming,
    }),
    /**
     * The refusal of one attempt replaces that command's result alone. An
     * unadvertised refusal offers the opt-in retry; every other refusal is
     * final and leaves no offer behind. Another command's offer stays.
     */
    invocationRefused: (
      context,
      {
        token,
        message,
        unadvertised,
      }: { token: string; message: string; unadvertised: SessionCommandPayload | null }
    ): SessionInspectorCommandInvocationContext => ({
      ...context,
      resultByToken: { ...context.resultByToken, [token]: { error: message } },
      pendingTokens: context.pendingTokens.filter(pending => pending !== token),
      refused:
        unadvertised ?? (context.refused?.canonical_token === token ? null : context.refused),
      confirming: context.confirming?.canonical_token === token ? null : context.confirming,
    }),
    /** The opt-in dialog opens for one row and closes for none. */
    confirmingSet: (
      context,
      { command }: { command: SessionCommandPayload | null }
    ): SessionInspectorCommandInvocationContext => ({
      ...context,
      confirming: command,
    }),
    /**
     * The operator names a command the catalog does not list. The name is
     * plain text until an attempt starts; the daemon owns the truth about
     * whether the agent announced it. A renamed command owns no refusal: the
     * previous refusal described the name the operator has now replaced.
     */
    unlistedNameSet: (
      context,
      { value }: { value: string }
    ): SessionInspectorCommandInvocationContext => ({
      ...context,
      unlistedName: value,
      refused: context.refused?.id.startsWith("unlisted:") ? null : context.refused,
      confirming: context.confirming?.id.startsWith("unlisted:") ? null : context.confirming,
    }),
  },
});

export type SessionInspectorCommandInvocationStore = ReturnType<
  typeof sessionInspectorCommandInvocationLogic.createStore
>;
