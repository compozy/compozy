import * as m from "@compozy/i18n/messages/session_api";
import { useLocale } from "@compozy/i18n/react";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createStoreLogic } from "@xstate/store";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect, useEffectEvent } from "react";

import {
  decideHeldAction,
  HeldActionError,
  type HeldActionDecision,
  type HeldActionScope,
} from "../adapters/held-actions-api";
import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";
import { sessionHeldActionsOptions, sessionTranscriptOptions } from "../lib/query-options";
import { heldReceiptOptions } from "../lib/session-component-query-options";
import { requestSessionFind } from "../lib/session-find-request";
import { sessionMessageWake } from "../lib/session-message-wakes";

// Keep the displayed ID when another device removes it from the pending list.
// Only the authoritative detail can tell us which decision won.
const queueLogic = createStoreLogic({
  context: () => ({ active: "", initial: null as Set<string> | null, closed: new Set<string>() }),
  on: {
    loaded: (context, event: { ids: string[] }) => ({ ...context, initial: new Set(event.ids) }),
    shown: (context, event: { id: string }) => ({ ...context, active: event.id }),
    dismissed: (context, event: { id: string }) => ({
      ...context,
      active: "",
      closed: new Set(context.closed).add(event.id),
    }),
  },
});

export function useHeldActionQueue(scope: HeldActionScope) {
  const store = useStore(queueLogic);
  const { active, initial, closed } = useSelector(store, state => state.context);
  const query = useQuery(sessionHeldActionsOptions(scope));
  const pending =
    query.data?.approvals.filter(
      row =>
        row.session_id === scope.sessionId &&
        row.approval_status === "pending" &&
        row.approval_id &&
        !closed.has(row.approval_id)
    ) ?? [];
  const rows = query.data?.approvals;
  useEffect(() => {
    if (rows && !initial) store.trigger.loaded({ ids: rows.map(row => row.approval_id ?? "") });
  }, [store, rows, initial]);
  const id = active || pending[0]?.approval_id || "";
  useEffect(() => {
    if (id && !active) store.trigger.shown({ id });
  }, [store, id, active]);
  return {
    id,
    announce: initial !== null && !initial.has(id),
    pending: pending.find(row => row.approval_id === id),
    count: pending.length,
    dismiss: () => store.trigger.dismissed({ id }),
    query,
  };
}

export function useHeldActionDecision(
  scope: HeldActionScope,
  id: string,
  pending: ComponentToolApprovalStatus | undefined,
  dismiss: () => void
) {
  const locale = useLocale();
  const client = useQueryClient();
  const queue = sessionHeldActionsOptions(scope);
  const detail = heldReceiptOptions(scope, id);
  const mutationKey = [...detail.queryKey, "decide"] as const;
  const decision = useMutation({
    mutationKey,
    mutationFn: (request: HeldActionDecision) => decideHeldAction(scope, id, request),
    retry: false,
    onSuccess: async status => {
      await client.cancelQueries({ queryKey: detail.queryKey, exact: true });
      client.setQueryData(detail.queryKey, status);
    },
    onSettled: () => {
      void client.invalidateQueries({ queryKey: queue.queryKey, exact: true });
    },
  });
  const problem = decision.error instanceof HeldActionError ? decision.error.problem : undefined;
  const conflict = problem?.error === "approval_terminal";
  const invalid = problem?.error === "approval_no_longer_valid";
  const receipt = useQuery({
    ...detail,
    enabled: !pending || decision.isSuccess || conflict || invalid,
  });
  const terminal = receipt.data?.approval_status !== "pending" ? receipt.data : undefined;
  // A conflict can arrive before the final read. Never show the losing draft as accepted.
  const fallback: ComponentToolApprovalStatus | undefined =
    (conflict && problem?.approval_status) || invalid
      ? {
          approval_id: id,
          approval_status: problem?.approval_status ?? "approved",
          decided_by: problem?.decided_by,
          edited: problem?.edited,
          ...(invalid ? { execution_status: "failed", error: { code: problem?.error } } : {}),
        }
      : undefined;
  const approval = terminal ?? decision.data ?? fallback ?? (conflict ? undefined : pending);
  const decidedElsewhere = Boolean(
    !decision.isSuccess &&
    !decision.isPending &&
    !invalid &&
    approval &&
    (approval.approval_status === "approved" || approval.approval_status === "denied") &&
    approval.execution_status !== "failed"
  );
  const close = useEffectEvent(dismiss);
  useEffect(() => {
    if (!decidedElsewhere) return;
    const handle = setTimeout(() => close(), 5000);
    return () => clearTimeout(handle);
  }, [decidedElsewhere, id]);
  const error =
    decision.isError && !conflict && !invalid ? decisionError(problem?.error, locale) : undefined;
  return {
    approval,
    decidedElsewhere,
    isSubmitting: decision.isPending,
    fieldErrors: problem?.fields,
    error,
    receipt,
    decide: (request: HeldActionDecision) => {
      if (
        approval?.approval_status !== "pending" ||
        decision.isPending ||
        client.isMutating({ mutationKey, exact: true })
      )
        return;
      decision.mutate(request);
    },
  };
}

function decisionError(code: string | undefined, locale: ReturnType<typeof useLocale>) {
  switch (code) {
    case "approval_edit_not_allowed":
      return m.session_api_held_invalid_edit({}, { locale });
    case "person_only":
      return m.session_api_held_person_only({}, { locale });
    case "cannot_defer_secrets":
      return m.session_api_held_remove_credentials({}, { locale });
    default:
      return m.session_api_failed_to_record_approval_decision({}, { locale });
  }
}

/** Subscribe to the existing transcript without starting another history read. */
export function useHeldActionTurn(scope: HeldActionScope, id: string) {
  const locale = useLocale();
  const { data: sequence } = useInfiniteQuery({
    ...sessionTranscriptOptions(scope.workspaceId, scope.sessionId, scope.computerId, locale),
    enabled: false,
    select: data => {
      for (const page of data.pages) {
        for (const entry of page.entries) {
          const wake = sessionMessageWake(entry.message.metadata, locale);
          if (wake?.kind === "approval" && wake.approvalId === id) return entry.start_sequence;
        }
      }
      return null;
    },
  });
  return sequence == null ? undefined : () => requestSessionFind(scope, { text: "", sequence });
}
