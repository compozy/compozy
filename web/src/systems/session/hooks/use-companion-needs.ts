import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { useStoreBinding } from "@/hooks/use-store-binding";
import { useWindowQuery } from "@/hooks/use-window-query";
import type { components } from "@compozy/client";
import * as m from "@compozy/i18n/messages/session_background";
import { useRelativeTick } from "@compozy/ui";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { agentKeys, markAgentInstanceSeen, releaseProposalKind } from "@/systems/agent";

import type { ComponentToolApprovalStatus } from "../adapters/session-component-api";
import {
  decideSuspicious,
  type SuspiciousItem,
  type ContentDecision,
  type NeedsRef,
} from "../adapters/companion-needs-api";
import type {
  CompanionScope,
  CompanionProposalItem,
} from "../components/always-on/companion/always-on-companion-types";
import { companionNeedsOptions } from "../lib/companion-needs-query-options";

export interface CompanionNeeds {
  ref: NeedsRef;
  session?: Pick<NonNullable<CompanionScope["session"]>, "id" | "workspace_id">;
  held: readonly ComponentToolApprovalStatus[];
  suspicious: readonly SuspiciousItem[];
  heldKinds: readonly components["schemas"]["ProposalKind"][];
  loading: boolean;
  error?: string;
  busy?: boolean;
  pendingCount: number;
  onRetry: () => void;
  onSeen?: (item: CompanionProposalItem) => void;
  onReleaseKind?: (kind: string) => void;
  onDecideSuspicious?: (id: string, decision: ContentDecision) => void;
  shownHeld?: (row: ComponentToolApprovalStatus) => void;
  dismissHeld?: (id: string) => void;
  pendingHeld?: ReadonlySet<string>;
  renderHeld?: (approval: ComponentToolApprovalStatus) => ReactNode;
}

type Decision = { kind: string } | { id: string; decision: ContentDecision };

function useNeedsActions(ref: NeedsRef, canWrite: boolean) {
  const client = useQueryClient();
  const options = companionNeedsOptions(ref);
  const mutation = useMutation({
    mutationFn: async (action: Decision) => {
      if ("kind" in action) {
        const result = await releaseProposalKind(ref, action.kind, ref.computerId);
        client.setQueryData(options.kinds.queryKey, result);
        return;
      }
      await decideSuspicious(ref, action.id, action.decision);
      client.setQueryData(options.suspicious.queryKey, rows =>
        rows?.filter(item => item.id !== action.id)
      );
    },
    retry: false,
    onSettled: (_data, _error, action) => {
      if ("kind" in action) {
        void client.invalidateQueries({ queryKey: options.kinds.queryKey });
        void client.invalidateQueries({
          queryKey: agentKeys.forComputer(ref.computerId).instanceProjectedReports(ref.id),
        });
      } else void client.invalidateQueries({ queryKey: options.suspicious.queryKey });
    },
  });
  const seen = useMutation({
    mutationFn: (item: CompanionProposalItem) =>
      markAgentInstanceSeen(ref, ref.computerId, [
        { report_id: item.reportId, proposal_index: item.index },
      ]),
    retry: false,
    onSuccess: () => void client.invalidateQueries({ queryKey: options.kinds.queryKey }),
  });
  return {
    busy: mutation.isPending,
    failed: mutation.isError || seen.isError,
    reset: () => {
      if (mutation.isError) mutation.reset();
      if (canWrite && seen.isError && seen.variables) seen.mutate(seen.variables);
    },
    onSeen: canWrite ? seen.mutate : undefined,
    onReleaseKind: canWrite ? (kind: string) => mutation.mutate({ kind }) : undefined,
    onDecideSuspicious: canWrite
      ? (id: string, decision: ContentDecision) => mutation.mutate({ id, decision })
      : undefined,
  };
}

function useNeedsSources(ref: NeedsRef) {
  const options = companionNeedsOptions(ref);
  const held = useWindowQuery(options.held);
  const suspicious = useWindowQuery(options.suspicious);
  const kinds = useWindowQuery(options.kinds);
  const queries = [held, suspicious, kinds];
  return {
    held: held.data ?? [],
    suspicious: suspicious.data ?? [],
    kinds: kinds.data?.kinds ?? [],
    loading: queries.some(query => query.isLoading),
    failed: queries.some(query => query.isError),
    retry: () => queries.forEach(query => void query.refetch()),
  };
}

function pendingApprovals(
  rows: CompanionNeeds["held"],
  instanceId: string,
  uncertain: readonly { approval_id?: string }[]
) {
  const excluded = new Set(uncertain.map(row => row.approval_id));
  const approvals = new Map<string, ComponentToolApprovalStatus>();
  for (const row of rows) {
    if (row.instance_id !== instanceId || row.approval_status !== "pending") continue;
    if (!row.approval_id || excluded.has(row.approval_id)) continue;
    approvals.set(row.approval_id, row);
  }
  return [...approvals.values()];
}

// A list refresh can remove a request before the detail query receives its final receipt.
const visibleApprovals = createStoreLogic({
  context: () => ({
    shown: new Map<string, ComponentToolApprovalStatus>(),
    closed: new Set<string>(),
  }),
  on: {
    shown: (context, { row }: { row: ComponentToolApprovalStatus }) => {
      const id = row.approval_id;
      if (!id || context.shown.has(id) || context.closed.has(id)) return context;
      return { ...context, shown: new Map(context.shown).set(id, row) };
    },
    dismissed: (context, { id }: { id: string }) => {
      const shown = new Map(context.shown);
      shown.delete(id);
      return { shown, closed: new Set(context.closed).add(id) };
    },
  },
});

function useVisibleApprovals(
  ref: NeedsRef,
  pending: CompanionNeeds["held"],
  uncertain: readonly { approval_id?: string }[],
  canWrite: boolean
) {
  const { store } = useStoreBinding(
    JSON.stringify([ref.computerId, ref.id, ref.profile_name, canWrite]),
    () => visibleApprovals.createStore()
  );
  const { shown, closed } = useSelector(store, state => state.context);
  const rows = new Map(shown);
  const pendingHeld = new Set<string>();
  for (const row of pending) {
    const id = row.approval_id;
    if (!id || closed.has(id)) continue;
    rows.set(id, row);
    pendingHeld.add(id);
  }
  for (const row of uncertain) if (row.approval_id) rows.delete(row.approval_id);
  return {
    held: [...rows.values()],
    pendingHeld,
    shownHeld: (row: ComponentToolApprovalStatus) => store.trigger.shown({ row }),
    dismissHeld: (id: string) => store.trigger.dismissed({ id }),
  };
}

function heldSuspiciousItems(rows: CompanionNeeds["suspicious"], instanceId: string) {
  const items = new Map<string, SuspiciousItem>();
  for (const row of rows) {
    if (row.instance_id === instanceId && row.state === "held") items.set(row.id, row);
  }
  return [...items.values()];
}

export function useCompanionNeeds(
  { instance, computerId, readOnly, archived, session }: CompanionScope,
  uncertain: readonly { approval_id?: string }[]
): CompanionNeeds {
  const locale = useLocale();
  const ref = { computerId, id: instance?.id ?? "", profile_name: instance?.profile_name ?? "" };
  const sources = useNeedsSources(ref);
  const { failed, reset, ...actions } = useNeedsActions(
    ref,
    Boolean(instance && !readOnly && !archived)
  );
  const approvals = useVisibleApprovals(
    ref,
    pendingApprovals(sources.held, ref.id, uncertain),
    uncertain,
    !readOnly && !archived
  );
  const suspicious = heldSuspiciousItems(sources.suspicious, ref.id);
  const now = useRelativeTick(ref.id);
  const heldKinds = sources.kinds.filter(row => row.held_until && Date.parse(row.held_until) > now);
  return {
    ref,
    session:
      session ??
      (instance
        ? { id: instance.main_session_id, workspace_id: instance.workspace_id }
        : undefined),
    ...approvals,
    suspicious,
    heldKinds,
    ...actions,
    pendingCount: approvals.pendingHeld.size + suspicious.length,
    loading: sources.loading,
    error: sources.failed
      ? m.session_background_needs_partial({}, { locale })
      : failed
        ? m.session_background_needs_failed({}, { locale })
        : undefined,
    onRetry: () => {
      reset();
      sources.retry();
    },
  };
}
