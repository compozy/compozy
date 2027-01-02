import { useState } from "react";
import type { SessionAgentLabelOf } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/shell_commands";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useDocumentVisible } from "@/hooks/use-document-visible";

import { dashboardKeys } from "@/systems/dashboard";
import {
  acknowledgeAttentionNotifications,
  attentionNotificationsOptions,
  notificationKeys,
  type AttentionNotification,
} from "@/systems/notifications";
import { useProfileReadScope } from "@/systems/profiles";
import { mcpAuthNoticeFailure } from "@/systems/settings";
import { getSessionDisplayTitle, toSessionBadge, useSessionAgentLabelOf } from "@/systems/session";
import { terminalInputAttentionTitle } from "@/systems/terminal";
import {
  hasBulkClearableNotifications,
  type OsAttentionRow,
  type OsAttentionSections,
  type OsTerminalInputAttentionRow,
} from "../lib/attention-model";
import {
  layoutNoticeText,
  operatorNoticeText,
  retiredHookText,
  sessionNoticeReason,
} from "../lib/attention-notice-text";
import { workspace_all_projects, workspace_user } from "@compozy/i18n/messages/workspace";
import {
  useTerminalInputOwners,
  type TerminalInputAsk,
  type TerminalInputOwner,
} from "./use-terminal-input-owners";

const BELL_PAGE_SIZE = 100;
const BELL_REFETCH_INTERVAL_MS = 5_000;
const BELL_HIDDEN_OR_ERROR_REFETCH_INTERVAL_MS = 30_000;
/** The daemon's own watcher opens a request for a prompt that it finds. It is not an agent. */
const TERMINAL_WATCH_REQUESTER = "terminal-watch";

type TerminalInputOwnerOf = (ask: TerminalInputAsk) => TerminalInputOwner;

export function useBellNotifications(mutedWorkspaceIds: ReadonlySet<string>) {
  const locale = useLocale();

  const { destination } = useProfileReadScope();
  const queryClient = useQueryClient();
  const documentVisible = useDocumentVisible();
  const [selection, setSelection] = useState({ destination, number: 1 });
  const number = selection.destination === destination ? selection.number : 1;
  const query = useQuery({
    ...attentionNotificationsOptions(destination, number),
    // The notification count also owns the tab title while the document is hidden,
    // where nobody reads the bell itself, so the hidden cadence only keeps that title.
    refetchInterval: query =>
      query.state.status === "error" || !documentVisible
        ? BELL_HIDDEN_OR_ERROR_REFETCH_INTERVAL_MS
        : BELL_REFETCH_INTERVAL_MS,
    refetchIntervalInBackground: true,
    refetchOnWindowFocus: false,
    retry: false,
  });
  const mutation = useMutation({
    mutationFn: ({ snapshot, id, profile }: { snapshot: string; id?: string; profile: string }) =>
      acknowledgeAttentionNotifications(
        { surface: "bell", profile, receipt_profile: profile },
        { snapshot, id }
      ),
    onSuccess: (_, { id, profile }) => {
      if (!id || query.data?.items.length === 1) setSelection({ destination: profile, number: 1 });
    },
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: notificationKeys.attentionRoot() }),
        queryClient.invalidateQueries({ queryKey: dashboardKeys.overviewRoot() }),
      ]),
  });
  const agentLabelOf = useSessionAgentLabelOf();
  const stale = query.isError || query.data === undefined;
  const ownerOf = useTerminalInputOwners(
    terminalInputAsks(query.data?.items),
    destination,
    agentLabelOf,
    locale
  );
  const sections = buildBellSections(
    query.data?.items,
    mutedWorkspaceIds,
    stale,
    agentLabelOf,
    ownerOf,
    locale
  );
  const clearable = hasBulkClearableNotifications(sections);
  const complete = isBellListComplete(stale, query.data);
  return {
    sections,
    page: {
      number,
      canAdvance: !stale && number * BELL_PAGE_SIZE < (query.data?.total ?? 0),
      onChange: (next: number) => setSelection({ destination, number: next }),
    },
    clearable,
    complete,
    count: stale ? 0 : (query.data?.needs_you ?? 0),
    total: query.data?.total ?? 0,
    snapshot: query.data?.snapshot,
    stale,
    loading: query.isLoading,
    pending: mutation.isPending,
    error: mutation.error?.message ?? null,
    acknowledge: (row?: OsAttentionRow) => {
      const snapshot = query.data?.snapshot;
      if (!snapshot || stale || mutation.isPending || (row && !row.notificationId)) return;
      if (!row && !clearable) return;
      mutation.mutate({ snapshot, id: row?.notificationId, profile: destination });
    },
  };
}

function isBellListComplete(
  stale: boolean,
  data: { items: readonly unknown[]; total: number } | undefined
): boolean {
  return !stale && data !== undefined && data.items.length >= data.total;
}

function terminalInputAsk(item: AttentionNotification): TerminalInputAsk {
  return { requestId: item.source_id, workspaceId: item.workspace_id };
}

function terminalInputAsks(
  items: readonly AttentionNotification[] | undefined
): TerminalInputAsk[] {
  return (items ?? []).flatMap(item =>
    item.kind === "terminal-input" ? [terminalInputAsk(item)] : []
  );
}

/** The session leads the row when it is known. Without one, the row says what is asked. */
function terminalInputRow(
  item: AttentionNotification,
  owner: TerminalInputOwner,
  stale: boolean,
  locale: Locale
): OsTerminalInputAttentionRow {
  const asked = terminalInputAttentionTitle(item.redacted, locale);
  const prompt = owner.prompt || item.detail;
  const requester = item.agent_name === TERMINAL_WATCH_REQUESTER ? "" : (item.agent_name ?? "");
  return {
    kind: "terminal-input",
    id: item.source_id,
    notificationId: item.id,
    title: owner.title ?? asked,
    workspaceId: item.workspace_id,
    workspaceLabel: item.workspace_label,
    agentName: owner.agentName ?? requester,
    terminalId: item.terminal_id ?? "",
    reason: owner.title && prompt ? `${asked}: ${prompt}` : prompt || asked,
    requestedAt: item.occurred_at,
    redacted: item.redacted,
    stale,
    ...(owner.sessionId ? { sessionId: owner.sessionId } : {}),
    ...(owner.waitingSessionIds ? { waitingSessionIds: owner.waitingSessionIds } : {}),
    ...(owner.pending ? { ownerPending: true } : {}),
  };
}

function buildBellSections(
  items: readonly AttentionNotification[] | undefined,
  mutedWorkspaceIds: ReadonlySet<string>,
  stale: boolean,
  agentLabelOf: SessionAgentLabelOf,
  ownerOf: TerminalInputOwnerOf,
  locale: Locale
): OsAttentionSections {
  const sections: OsAttentionSections = { needsYou: [], finished: [] };
  if (!items) return sections;
  for (const item of items) {
    const row = notificationRow(item, mutedWorkspaceIds, stale, agentLabelOf, ownerOf, locale);
    if (row === null) continue;
    // The daemon marks what asks nothing of the operator finished; only those kinds go there.
    if (item.finished && (row.kind === "session" || row.kind === "layout-upgrade")) {
      sections.finished.push(row);
    } else sections.needsYou.push(row);
  }
  return sections;
}

/** Keep the pause reason separate from the unread count, which can span successful runs. */
function automationFailureReason(item: AttentionNotification, locale: Locale): string {
  const count = item.failure_streak ?? 0;
  const unread = item.unread_failures ?? 0;
  if (count === 0 && unread > 1) {
    return m.shell_commands_unread_failed_runs(
      { count: unread.toLocaleString(locale) },
      { locale }
    );
  }
  if (count === 0) {
    return unread === 1 || item.detail === "Run failed"
      ? m.shell_commands_run_failed({}, { locale })
      : item.detail;
  }
  if (!item.paused_job) return m.shell_commands_failed_runs_in_a_row({ count }, { locale });
  return new Intl.PluralRules(locale).select(count) === "one"
    ? m.shell_commands_paused_after_one_failed_run({ count }, { locale })
    : m.shell_commands_paused_after_failed_runs({ count }, { locale });
}

function notificationRow(
  item: AttentionNotification,
  muted: ReadonlySet<string>,
  stale: boolean,
  agentLabelOf: SessionAgentLabelOf,
  ownerOf: TerminalInputOwnerOf,
  locale: Locale = getLocale()
): OsAttentionRow | null {
  const common = {
    id: item.source_id,
    notificationId: item.id,
    title: item.title,
    workspaceId: item.workspace_id,
    workspaceLabel:
      item.workspace_id === "user" || (!item.workspace_id && item.workspace_label === "User")
        ? workspace_user({}, { locale })
        : item.workspace_id === "global"
          ? workspace_all_projects({}, { locale })
          : item.workspace_label,
  };
  switch (item.kind) {
    case "operator-notice":
      return {
        ...common,
        kind: "operator-notice",
        id: item.id,
        sessionId: item.source_id,
        resource: item.resource,
        action: item.action,
        reason: item.detail,
        occurredAt: item.occurred_at,
        stale,
        ...(item.action === "restart_limit_reached" && item.resource && !item.redacted
          ? {
              title: m.shell_commands_extension_auto_disabled({ name: item.resource }, { locale }),
              reason: m.shell_commands_extension_auto_disabled_recovery({}, { locale }),
            }
          : operatorNoticeText(item, locale)),
      };
    case "automation-job-failure":
    case "automation-trigger-failure":
      return {
        ...common,
        kind: "automation-failure",
        id: item.run_id ?? item.source_id,
        automationId: item.source_id,
        automationKind: item.kind === "automation-job-failure" ? "job" : "trigger",
        reason: automationFailureReason(item, locale),
        occurredAt: item.occurred_at,
        stale,
      };
    case "session":
      return {
        ...common,
        kind: "session",
        // The daemon titles an untitled session by its id; show it as its window does, naming
        // an automation or always-on origin rather than "New session".
        title: getSessionDisplayTitle(
          {
            id: item.source_id,
            name: item.title,
            agent_name: item.agent_name,
            type: item.session_type,
            instance_id: item.instance_id,
          },
          agentLabelOf,
          locale
        ),
        badge: toSessionBadge(item.badge),
        agentName: item.agent_name ?? "",
        reason: sessionNoticeReason(item, locale),
        changedAt: item.occurred_at,
        muted: muted.has(item.workspace_id),
        stale,
      };
    case "loop-request":
      return {
        ...common,
        kind: "loop-request",
        runId: item.run_id ?? "",
        nodeId: item.node_id ?? "",
        itemIndex: item.item_index,
        loopName: item.loop_name ?? "",
        openedAt: item.occurred_at,
        requestKind: item.request_kind === "review" ? "review" : "ask",
        stale,
      };
    case "loop-node": {
      const state =
        item.detail === "waiting"
          ? "waiting"
          : item.detail === "quarantined"
            ? "quarantined"
            : "attention";
      return {
        ...common,
        kind: "loop-node",
        runId: item.run_id,
        state,
        ...(state === "quarantined"
          ? { reason: m.shell_commands_needs_a_decision({}, { locale }) }
          : {}),
        changedAt: item.occurred_at,
      };
    }
    case "retired-hook":
      return {
        ...common,
        kind: "retired-hook",
        reason: item.detail ?? "",
        ...retiredHookText(item, locale),
        occurredAt: item.occurred_at,
        stale,
      };
    case "terminal-input":
      return terminalInputRow(item, ownerOf(terminalInputAsk(item)), stale, locale);
    case "layout-upgrade":
      return {
        ...common,
        kind: "layout-upgrade",
        ...layoutNoticeText(item, locale),
        occurredAt: item.occurred_at,
        stale,
      };
    case "mcp-auth-grant-rejected":
      if (!item.mcp_auth) break;
      return {
        ...common,
        kind: "mcp-auth",
        title: m.shell_commands_sign_in_ended(
          { server_name: item.mcp_auth.target.server_name },
          { locale }
        ),
        id: item.id,
        reason: m.shell_commands_sign_in_again(
          {
            mcpAuthNoticeFailure: mcpAuthNoticeFailure(item.mcp_auth),
          },
          { locale }
        ),
        occurredAt: item.occurred_at,
        stale,
        target: item.mcp_auth.target,
      };
  }
  // Retired Task notification kinds and unknown kinds are ignored without clearing seen state.
  return null;
}
