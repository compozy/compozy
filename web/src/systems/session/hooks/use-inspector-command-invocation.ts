import { useState } from "react";

import { SessionApiError } from "../adapters/session-api-errors";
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
  /** Command name of the request in flight, if any. */
  pendingName?: string;
  pending: boolean;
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
 */
export function useInspectorCommandInvocation(
  workspaceId: string,
  sessionId: string,
  catalog?: SessionCommandsResponse
): InspectorCommandInvocation {
  const invoke = useInvokeSessionCommand(workspaceId, sessionId);
  const [argsByToken, setArgsByToken] = useState<Record<string, string>>({});
  const [receiptByToken, setReceiptByToken] = useState<Record<string, string>>({});
  const [errorByToken, setErrorByToken] = useState<Record<string, string>>({});
  const [refused, setRefused] = useState<SessionCommandPayload | null>(null);
  const [confirming, setConfirming] = useState<SessionCommandPayload | null>(null);

  const run = (command: SessionCommandPayload, allowUnadvertised = false) => {
    const token = command.canonical_token;
    setErrorByToken(previous => ({ ...previous, [token]: "" }));
    invoke.mutate(
      {
        name: token.replace(/^\//u, ""),
        request: {
          args: argsByToken[token] ?? "",
          expected_catalog_revision: catalog?.revision,
          ...(allowUnadvertised ? { allow_unadvertised: true } : {}),
        },
      },
      {
        onSuccess: receipt => {
          setConfirming(null);
          setRefused(null);
          setReceiptByToken(previous => ({
            ...previous,
            [token]: receiptLabel(receipt.advertised, receipt.turn_id),
          }));
        },
        onError: error => {
          setErrorByToken(previous => ({ ...previous, [token]: error.message }));
          setRefused(
            error instanceof SessionApiError && error.code === "command_not_advertised"
              ? command
              : null
          );
          setConfirming(null);
        },
      }
    );
  };

  return {
    argsByToken,
    receiptByToken,
    errorByToken,
    refused,
    confirming,
    pendingName: invoke.variables?.name,
    pending: invoke.isPending,
    setArgs: (command, value) =>
      setArgsByToken(previous => ({ ...previous, [command.canonical_token]: value })),
    setConfirming,
    run,
  };
}
