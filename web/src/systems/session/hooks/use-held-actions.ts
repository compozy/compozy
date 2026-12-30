import * as m from "@compozy/i18n/messages/session_api";
import { useLocale } from "@compozy/i18n/react";
import {
  useMutationState,
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { agentKeys } from "@/systems/agent";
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
import { sessionKeys } from "../lib/query-keys";
import { heldReceiptOptions } from "../lib/session-component-query-options";
import { requestSessionFind } from "../lib/session-find-request";
import { sessionMessageWake } from "../lib/session-message-wakes";

// Keep the displayed ID when another device removes it from the pending list.
// Only the authoritative detail can tell us which decision won.
const queueLogic = createStoreLogic({
  context: (): {
    active?: ComponentToolApprovalStatus;
    initial: Set<string> | null;
    closed: Set<string>;
  } => ({ initial: null, closed: new Set<string>() }),
  on: {
    loaded: (context, event: { ids: string[] }) => ({ ...context, initial: new Set(event.ids) }),
    shown: (context, event: { row: ComponentToolApprovalStatus }) => ({
      ...context,
      active: event.row,
    }),
    dismissed: (context, event: { id: string }) => ({
      ...context,
      active: undefined,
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
  const first = pending[0];
  const id = active?.approval_id || first?.approval_id || "";
  useEffect(() => {
    if (first && !active) store.trigger.shown({ row: first });
  }, [store, first, active]);
  return {
    id,
    snapshot: active ?? first,
    announce: initial !== null && !initial.has(id),
    pending: pending.find(row => row.approval_id === id),
    count: pending.length,
    // A queue refresh can drop the active request before its decision returns.
    hasNext: pending.some(row => row.approval_id !== id),
    dismiss: () => store.trigger.dismissed({ id }),
    query,
  };
}

export function useHeldActionDecision(
  scope: HeldActionScope,
  id: string,
  pending: ComponentToolApprovalStatus | undefined,
  dismiss: () => void,
  hasNext = false,
  snapshot = pending
) {
  const locale = useLocale();
  const client = useQueryClient();
  const { mutationKey, decision, detail } = useDecisionMutation(scope, id, snapshot);
  const failure = decisionFailure(id, decision.error);
  const receipt = useQuery({
    ...detail,
    enabled: !pending || decision.isSuccess || failure.final,
  });
  const approval = displayedApproval(receipt.data, decision.data, failure, snapshot);
  const { local, busy } = useLocalDecision(mutationKey, approval);
  const decidedElsewhere = isExternalDecision(approval, local, failure.invalid);
  const delay = receiptDelay(approval, local, decidedElsewhere, hasNext);
  const close = useEffectEvent(dismiss);
  useEffect(() => {
    if (delay === null) return;
    if (delay === 0) {
      close();
      return;
    }
    const handle = setTimeout(() => close(), delay);
    return () => clearTimeout(handle);
  }, [delay, id]);
  const error =
    decision.isError && !failure.final ? decisionError(failure.code, locale) : undefined;
  return {
    approval,
    decidedElsewhere,
    isSubmitting: busy || decision.isPending,
    checking: !pending && approval?.approval_status === "pending",
    fieldErrors: failure.fields,
    error,
    receipt,
    decide: (request: HeldActionDecision) => {
      if (
        !pending ||
        approval?.approval_status !== "pending" ||
        decision.isPending ||
        client.isMutating({ mutationKey, exact: true })
      )
        return;
      decision.mutate(request);
    },
  };
}

function useDecisionMutation(
  scope: HeldActionScope,
  id: string,
  snapshot: ComponentToolApprovalStatus | undefined
) {
  const client = useQueryClient();
  const keys = sessionKeys.forComputer(scope.computerId);
  const detail = heldReceiptOptions(scope, id);
  const mutationKey = keys.approvalDecision(scope.profile, id);
  const decision = useMutation({
    mutationKey,
    mutationFn: (request: HeldActionDecision) => decideHeldAction(scope, id, request),
    retry: false,
    onSuccess: async status => {
      const copies = {
        queryKey: keys.all,
        predicate: ({ queryKey }: { queryKey: readonly unknown[] }) =>
          keys.matchesApproval(queryKey, scope.profile, id),
      };
      await client.cancelQueries(copies);
      client.setQueriesData(copies, status);
    },
    onSettled: status => {
      void client.invalidateQueries({
        queryKey: keys.all,
        predicate: ({ queryKey }) =>
          keys.matchesHeldActions(queryKey, scope.profile, scope.sessionId),
      });
      const instance = status?.instance_id || snapshot?.instance_id;
      if (instance)
        void client.invalidateQueries({
          queryKey: agentKeys
            .forComputer(scope.computerId)
            .needsYou(instance, scope.profile, "held"),
          exact: true,
        });
    },
  });
  return { mutationKey, decision, detail };
}

// A conflict can arrive before the final read. Never show the losing draft as accepted.
function decisionFailure(id: string, error: unknown) {
  const problem = error instanceof HeldActionError ? error.problem : undefined;
  const code = problem?.error;
  const conflict = code === "approval_terminal";
  const invalid = code === "approval_no_longer_valid";
  const fallback: ComponentToolApprovalStatus | undefined =
    (conflict && problem?.approval_status) || invalid
      ? {
          approval_id: id,
          approval_status: problem?.approval_status ?? "approved",
          decided_by: problem?.decided_by,
          edited: problem?.edited,
          ...(invalid ? { execution_status: "failed", error: { code } } : {}),
        }
      : undefined;
  return { code, fields: problem?.fields, final: conflict || invalid, invalid, fallback };
}

function displayedApproval(
  receipt: ComponentToolApprovalStatus | undefined,
  local: ComponentToolApprovalStatus | undefined,
  failure: ReturnType<typeof decisionFailure>,
  pending: ComponentToolApprovalStatus | undefined
) {
  const final =
    receipt && receipt.approval_status !== "pending"
      ? receipt
      : (local ?? (failure.final ? failure.fallback : undefined));
  if (!final) return pending;
  return {
    ...final,
    title: final.title || pending?.title,
    tool_id: final.tool_id || pending?.tool_id,
  };
}

// A decision can be final while the tool still runs. The turn keeps the result,
// so a queued request need not wait for the tool to finish.
function receiptDelay(
  approval: ComponentToolApprovalStatus | undefined,
  local: boolean,
  elsewhere: boolean,
  hasNext: boolean
) {
  if (!approval || approval.grant_state === "expired") return null;
  const { approval_status: status, execution_status: execution } = approval;
  if (execution === "uncertain" || execution === "failed") return null;
  if (status === "timeout" || status === "canceled" || elsewhere) return 5000;
  if (!local || (status !== "approved" && status !== "denied")) return null;
  return hasNext ? 0 : 1500;
}

// The dock and companion share the decision, including a request whose response was lost.
function useLocalDecision(
  mutationKey: readonly unknown[],
  approval: ComponentToolApprovalStatus | undefined
) {
  const attempts = useMutationState({
    filters: { mutationKey, exact: true },
    select: ({ state: { status, variables, error } }) => {
      if (status === "error" && error instanceof HeldActionError && error.status < 500) return null;
      if (!variables || typeof variables !== "object" || !("decision" in variables)) return null;
      return { status, decision: variables.decision };
    },
  });
  return {
    busy: attempts.some(attempt => attempt?.status === "pending"),
    local: attempts.some(attempt => attempt && attempt.decision === approval?.approval_status),
  };
}

function isExternalDecision(
  approval: ComponentToolApprovalStatus | undefined,
  local: boolean,
  invalid: boolean
) {
  if (local || invalid) return false;
  if (!approval || approval.execution_status === "failed") return false;
  return approval.approval_status === "approved" || approval.approval_status === "denied";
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
