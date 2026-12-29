import { useDocumentVisible } from "@/hooks/use-document-visible";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";

import { useLoopRequestAttention } from "@/systems/loops";
import { notificationKeys } from "@/systems/notifications";
import { useProfileReadScope } from "@/systems/profiles";
import {
  deriveAttentionBadges,
  type OsAttentionBadges,
  type OsAttentionSections,
  type OsAttentionRow,
} from "../lib/attention-model";
import {
  sessionListSortParam,
  type SessionCatalogStreamStatus,
  type SessionPayload,
  useSessionWindowOrder,
  useSessionCatalog,
} from "@/systems/session";
import {
  projectTerminalBadge,
  terminalInputRequestsQuery,
  terminalScope,
  terminalScopeKey,
  useTerminalCatalogLive,
  useTerminalCatalogStream,
} from "@/systems/terminal";
import {
  useActiveWorkspace,
  useScopedWorktreeFilter,
  workspaceSelectorOrAll,
  USER_SCOPE_SELECTOR,
  type DataScope,
  type WorkspacePayload,
} from "@/systems/workspace";

import { useBellNotifications } from "./use-bell-notifications";

import { useAttentionPolicy } from "./use-attention-policy";
import { useAttentionSummary, type OsAttentionSummaryModel } from "./use-attention-summary";
import { useTerminalInputWaiting } from "./use-terminal-input-waiting";
import { useFocusedWorktreeReadScopeId } from "./use-worktree-scope";

const ATTENTION_REFETCH_INTERVAL_MS = 5_000;

export interface OsAttentionModel {
  workingProfileIds?: OsAttentionSummaryModel["workingProfileIds"];
  badges: OsAttentionBadges;
  notificationCount: number;
  notificationTotal?: number;
  notificationPage?: ReturnType<typeof useBellNotifications>["page"];
  notificationsComplete?: boolean;
  notificationSnapshot?: string;
  acknowledging?: boolean;
  acknowledgementError?: string | null;
  onAcknowledge?: (row?: OsAttentionRow) => void;
  sections: OsAttentionSections;
  sessions: SessionPayload[];
  attentionSessionsDisconnected: boolean;
  sessionsDisconnected: boolean;
  loopRequestsDisconnected: boolean;
  loading: boolean;
}

/**
 * The shell's attention view model. Session and terminal totals come from
 * scoped daemon projections; bell rows come from the notification ledger.
 * The optional modal page follows the focused window's workspace/worktree,
 * while the production session list owns explicit continuation separately.
 */
export function useOsAttention(
  runtimeWorkspace: WorkspacePayload | null | undefined,
  sessionCatalogStreamStatus: SessionCatalogStreamStatus,
  archived: boolean,
  modalEnabled = true
): OsAttentionModel {
  const { dataScope } = useActiveWorkspace();
  const documentVisible = useDocumentVisible();
  const workspaceId = runtimeWorkspace?.id ?? null;
  const sessions = useSessionAttentionSources({
    archived,
    dataScope,
    sessionCatalogStreamStatus,
    workspaceId,
    modalEnabled,
  });
  // The loops badge counts what the Loops listing shows: breadth + profile lens.
  const loops = useLoopRequestAttention(dataScope, true, documentVisible);
  // Terminals belong to a project or to User; All projects has no terminal badge.
  const terminal = useTerminalAttentionSources({
    documentVisible,
    terminalApprovals: sessions.summary.terminalApprovals,
    workspaceId: dataScope === null ? null : workspaceSelectorOrAll(dataScope),
  });
  const policy = useAttentionPolicy();

  const baseBadges = deriveAttentionBadges({
    summary: sessions.summary.summary,
    summaryStale: sessions.summary.stale,
    loopsPending: loops.pendingCount,
  });
  const badges = {
    ...baseBadges,
    ...(terminal.badge === undefined ? {} : { terminal: terminal.badge }),
  };
  const notifications = useBellNotifications(policy.mutedWorkspaceIds);
  useTerminalInputWaiting(notifications.sections);
  return {
    badges,
    workingProfileIds: sessions.summary.workingProfileIds,
    notificationCount: notifications.count,
    notificationTotal: notifications.total,
    notificationPage: notifications.page,
    notificationsComplete: notifications.complete,
    notificationSnapshot: notifications.snapshot,
    acknowledging: notifications.pending,
    acknowledgementError: notifications.error,
    onAcknowledge: notifications.acknowledge,
    sections: notifications.sections,
    sessions: sessions.modal,
    attentionSessionsDisconnected: notifications.stale,
    sessionsDisconnected: sessions.disconnected,
    loopRequestsDisconnected: notifications.stale,
    loading: notifications.loading,
  };
}

function useSessionAttentionSources({
  archived,
  dataScope,
  sessionCatalogStreamStatus,
  workspaceId,
  modalEnabled,
}: {
  modalEnabled: boolean;
  archived: boolean;
  dataScope: DataScope | null;
  sessionCatalogStreamStatus: SessionCatalogStreamStatus;
  /** The focused project; only a project narrows to a worktree. */
  workspaceId: string | null;
}) {
  const enabled = dataScope !== null;
  // By value, or the shell re-renders on every focus change (`useFocusedWorktreeReadScopeId`).
  const worktree = useScopedWorktreeFilter(workspaceId, useFocusedWorktreeReadScopeId(), {
    enabled: enabled && dataScope.kind === "project",
  });
  // The modal renders the order of the window it follows (the focused one).
  const listPreferences = useSessionWindowOrder();
  const summary = useAttentionSummary(sessionCatalogStreamStatus);
  // Sessions-modal content: a shell surface, so it follows the focused window's
  // scope exactly like the menubar chip. Distinct query key, no shared snapshot.
  const modalSessionsQuery = useSessionCatalog(
    dataScope,
    {
      include_health: true,
      limit: 100,
      sort: sessionListSortParam(listPreferences.sort, { shelved: archived }),
      worktree: worktree.worktreeId,
      ...(archived ? { archive: "only" as const } : {}),
    },
    modalEnabled && enabled && worktree.resolved,
    { facets: false }
  );
  return {
    disconnected:
      !enabled ||
      (worktree.resolved &&
        (sessionCatalogStreamStatus === "stale" || (modalEnabled && modalSessionsQuery.failed))),
    loading: enabled && (!worktree.resolved || summary.loading || modalSessionsQuery.loading),
    modal: modalSessionsQuery.sessions,
    summary,
  };
}

/** The bell polls. A change in the open terminal requests makes it read at once. */
function useBellReread(openRequests: string | undefined): void {
  const queryClient = useQueryClient();
  const readRef = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (openRequests === undefined || readRef.current === openRequests) return;
    const first = readRef.current === undefined;
    readRef.current = openRequests;
    // The bell's own first read covers what was open at the start.
    if (first) return;
    void queryClient.invalidateQueries({ queryKey: notificationKeys.attentionRoot() });
  }, [openRequests, queryClient]);
}

function useTerminalAttentionSources({
  documentVisible,
  terminalApprovals,
  workspaceId,
}: {
  documentVisible: boolean;
  terminalApprovals: OsAttentionSummaryModel["terminalApprovals"];
  workspaceId: string | null;
}) {
  const profile = useProfileReadScope();
  const enabled = workspaceId !== null;
  const terminalReadScope = terminalScope(workspaceId ?? "", profile.destination);
  // One shared stream for the focused scope, so a prompt reaches the bell also while the app is
  // hidden and no window shows its session. Polling covers the time without an open stream.
  useTerminalCatalogStream({
    workspaceId: workspaceId ?? "",
    profileKey: profile.destination,
    enabled: enabled && profile.destination !== "",
  });
  const live = useTerminalCatalogLive(terminalReadScope);
  const terminalRequests = useQuery({
    ...terminalInputRequestsQuery(terminalReadScope),
    enabled,
    refetchInterval: documentVisible && !live ? ATTENTION_REFETCH_INTERVAL_MS : false,
  });
  useBellReread(terminalRequests.data?.pending.map(request => request.id).join(" "));
  const ready =
    enabled &&
    !terminalRequests.isError &&
    terminalRequests.data !== undefined &&
    terminalApprovals !== undefined;
  const profileId = profile.destinationOwner?.id;
  const approvalCount =
    terminalApprovals?.find(
      approval =>
        approval.workspace_id === (workspaceId === USER_SCOPE_SELECTOR ? "" : workspaceId) &&
        approval.profile_id === profileId
    )?.count ?? 0;
  return {
    badge:
      !ready || !profileId
        ? undefined
        : projectTerminalBadge({
            scopeKey: terminalScopeKey(
              terminalReadScope.key.workspaceId,
              terminalReadScope.key.profileKey
            ),
            profileId,
            inputRequests: terminalRequests.data?.pending ?? [],
            pendingApprovalCount: approvalCount,
          }).count,
    loading: terminalRequests.isLoading || terminalApprovals === undefined,
    ready,
  };
}
