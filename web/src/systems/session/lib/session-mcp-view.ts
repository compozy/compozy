import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { StatusDotTone } from "@compozy/ui";

import type {
  SessionMCPHostedServer,
  SessionMCPResponse,
  SessionMCPServerRow,
  SessionMCPServerTarget,
  SessionMCPSummary,
  SessionRuntimeMCPRow,
} from "../adapters/session-mcp-api";
import type { SessionPayload } from "../types";

export type { SessionMCPSummary } from "../adapters/session-mcp-api";

/**
 * The one action a CompozyOS row offers in the composer popover: sign in, review a project server
 * before allowing it, or see why it is not working and check it again.
 */
export type SessionMCPRowAction = "sign_in" | "allow" | "check";

/**
 * How a row reads. One vocabulary across the composer and Settings: Ready · Sign in · Review ·
 * Not working · Off. Ready rows show their tool count instead of a word.
 */
export interface SessionMCPStateView {
  label: string;
  /** A row that needs the operator leads with a dot of this tone. */
  attention?: StatusDotTone;
  action?: SessionMCPRowAction;
  /** Rows the session cannot use right now read quieter. */
  quiet?: boolean;
}

// Provider logos are keyed by provider, which differs from the runtime id for Qwen.
const RUNTIME_PROVIDER_KEYS: Readonly<Record<string, string>> = { "qwen-code": "qwen" };

export function sessionMCPRuntimeProvider(runtime: string): string {
  return RUNTIME_PROVIDER_KEYS[runtime] ?? runtime;
}

/** The composer shows its MCP control only for a session whose payload carries a summary. */
export function sessionMCPSummary(
  session: Pick<SessionPayload, "mcp_summary">
): SessionMCPSummary | null {
  return session.mcp_summary ?? null;
}

export function sessionMCPToolCount(count: number, locale: Locale): string {
  return count === 1
    ? m.session_status_1_tool({}, { locale })
    : m.session_status_count_tools(
        { count: new Intl.NumberFormat(locale).format(count) },
        { locale }
      );
}

export function sessionMCPStateView(state: string, locale: Locale): SessionMCPStateView {
  switch (state) {
    case "ready":
      return { label: m.session_status_ready({}, { locale }) };
    case "applies_next_message":
      return { label: m.session_status_next_message({}, { locale }) };
    case "needs_sign_in":
      return {
        label: m.session_status_sign_in({}, { locale }),
        attention: "warning",
        action: "sign_in",
      };
    case "waiting_approval":
      return {
        label: m.session_status_review_2({}, { locale }),
        attention: "warning",
        action: "allow",
      };
    case "failed":
      return {
        label: m.session_status_not_working({}, { locale }),
        attention: "destructive",
        action: "check",
      };
    case "not_available":
    case "off":
      return { label: m.session_status_off({}, { locale }), quiet: true };
    default:
      return { label: state };
  }
}

/** A runtime row's side word: nothing when it loads, where to approve it, or Off. */
export function sessionMCPRuntimeStateView(
  row: SessionRuntimeMCPRow,
  runtime: string,
  locale: Locale
): SessionMCPStateView | null {
  switch (row.state) {
    case "loaded_by_runtime":
      return null;
    case "waiting_in_runtime":
      return {
        label: m.session_status_approve_in_runtime({ runtime }, { locale }),
        attention: "warning",
      };
    case "off_in_compozy_sessions":
    case "off_in_runtime":
      return { label: m.session_status_off({}, { locale }), quiet: true };
    default:
      return { label: row.state };
  }
}

export interface SessionMCPHostedIssue {
  title: string;
  label: string;
  explanation?: string;
  runtimeReason?: string;
}

export interface SessionMCPRowView {
  target: SessionMCPServerTarget;
  name: string;
  server: SessionMCPServerRow | null;
  state: string;
  status: SessionMCPStateView;
  issue?: SessionMCPHostedIssue;
  overflow?: string;
}

function hostedIssue(
  name: string,
  row: SessionMCPHostedServer,
  locale: Locale
): SessionMCPHostedIssue | undefined {
  let label: string;
  switch (row.state) {
    case "not_connected":
      label = m.session_status_hosted_not_connected({}, { locale });
      break;
    case "rejected":
      label = m.session_status_hosted_rejected({}, { locale });
      break;
    case "failed":
      label = m.session_status_failed({}, { locale });
      break;
    default:
      return undefined;
  }
  const issue: SessionMCPHostedIssue = {
    title: m.session_status_hosted_issue({ server: name, state: label }, { locale }),
    label,
  };
  switch (row.reason_code) {
    case "not_read":
      issue.explanation = m.session_status_hosted_not_read({}, { locale });
      break;
    case "daemon_failed":
      issue.explanation = m.session_status_hosted_daemon_failed({}, { locale });
      break;
    case "runtime_skipped":
      issue.explanation = m.session_status_hosted_skipped({}, { locale });
      issue.runtimeReason = row.reason;
      break;
    case "runtime_rejected":
      issue.runtimeReason = row.reason;
      break;
  }
  return issue;
}

function hostedOverflow(row: SessionMCPHostedServer, catalogTools: number, locale: Locale) {
  const numbers = new Intl.NumberFormat(locale);
  const counts = {
    listed: numbers.format(row.listed_tools),
    count: numbers.format(row.overflow_tools),
  };
  const one = new Intl.PluralRules(locale).select(row.overflow_tools) === "one";
  if (catalogTools > 0) {
    return one
      ? m.session_status_hosted_router_one(counts, { locale })
      : m.session_status_hosted_router_other(counts, { locale });
  }
  return one
    ? m.session_status_hosted_unavailable_one(counts, { locale })
    : m.session_status_hosted_unavailable_other(counts, { locale });
}

function operatorRow(server: SessionMCPServerRow, locale: Locale): SessionMCPRowView {
  return {
    target: sessionMCPServerTarget(server),
    name: server.name,
    server,
    state: server.state,
    status: sessionMCPStateView(server.state, locale),
  };
}

function hostedRow(
  server: SessionMCPServerRow | null,
  row: SessionMCPHostedServer,
  catalogTools: number,
  locale: Locale
): SessionMCPRowView {
  const name = server?.name ?? m.session_status_hosted_tools({}, { locale });
  const target = sessionMCPServerTarget(server ?? row);
  const issue = hostedIssue(name, row, locale);
  if (issue) {
    return {
      target,
      name,
      server,
      state: row.state,
      issue,
      status: { label: issue.label, attention: "destructive" },
    };
  }
  if (row.state === "waiting") {
    return {
      target,
      name,
      server,
      state: row.state,
      status: { label: m.session_status_hosted_waiting({}, { locale }) },
    };
  }
  const view = server
    ? operatorRow(server, locale)
    : {
        name,
        target,
        server,
        state: row.state,
        status: { label: "" },
      };
  if (row.overflow_tools <= 0) return view;
  return { ...view, overflow: hostedOverflow(row, catalogTools, locale) };
}

export interface SessionMCPControlView {
  runtimeId: string;
  runtimeName: string;
  compozy: readonly SessionMCPRowView[];
  unavailable: readonly SessionMCPRowView[];
  runtimeServers: readonly SessionRuntimeMCPRow[];
  reloadFailed: boolean;
}

function sourceKey(source: string, owner: string) {
  return JSON.stringify([source, owner]);
}

export function sessionMCPControlView(
  data: SessionMCPResponse,
  locale: Locale
): SessionMCPControlView {
  const { hosted } = data;
  const catalogTools = hosted?.catalog_tools ?? 0;
  const sources = new Map<string, SessionMCPHostedServer>();
  const compozy: SessionMCPRowView[] = [];
  const unavailable: SessionMCPRowView[] = [];
  for (const row of hosted?.servers ?? []) {
    if (row.source === "compozy" && row.owner === "") {
      if (
        row.state === "not_connected" ||
        row.state === "rejected" ||
        (row.state === "connected" && row.overflow_tools > 0)
      ) {
        compozy.push(hostedRow(null, row, catalogTools, locale));
      }
    } else if (hosted?.exposure === "per_source") {
      sources.set(sourceKey(row.source, row.owner), row);
    }
  }
  for (const server of data.compozy_servers) {
    if (server.state === "not_available") {
      unavailable.push(operatorRow(server, locale));
      continue;
    }
    const row = sources.get(sourceKey(server.name, server.owner));
    compozy.push(row ? hostedRow(server, row, catalogTools, locale) : operatorRow(server, locale));
  }
  const needsYou = (row: SessionMCPRowView) => row.status.attention !== undefined;
  return {
    runtimeId: data.runtime,
    runtimeName: data.runtime_display_name || data.runtime,
    compozy: [...compozy.filter(needsYou), ...compozy.filter(row => !needsYou(row))],
    unavailable,
    runtimeServers: data.runtime_servers.servers ?? [],
    reloadFailed: sessionMCPReadReloadFailed(data),
  };
}

/** Whether one MCP read records a failed reload whose change is still pending. */
export function sessionMCPReadReloadFailed(data: SessionMCPResponse): boolean {
  return data.pending_reload && data.last_reload?.outcome === "failed";
}

/**
 * Whether the closed trigger reports a failed reload. A failed reload keeps its change pending until
 * a reload applies, so a summary without a pending change has recovered, whatever an earlier read
 * cached; with one, the session MCP read (made while a change is pending) carries the outcome.
 */
export function sessionMCPReloadFailed(
  summary: SessionMCPSummary,
  data: SessionMCPResponse | null
): boolean {
  return summary.pending_reload && data?.last_reload?.outcome === "failed";
}

export function sessionMCPControlLabel(
  summary: SessionMCPSummary,
  options: { reloadFailed?: boolean } = {},
  locale: Locale
): string {
  const parts = [m.session_status_mcp_servers_usable_ready({ usable: summary.usable }, { locale })];
  if (summary.attention > 0)
    parts.push(
      m.session_status_pending_proposals_count_need_you(
        {
          pending_proposals_count: summary.attention,
        },
        { locale }
      )
    );
  if (options.reloadFailed)
    parts.push(m.session_status_couldnt_start_with_the_new_servers({}, { locale }));
  if (summary.pending_reload)
    parts.push(m.session_status_changes_apply_on_your_next_message({}, { locale }));
  return parts.join(", ");
}

/** The popover header's note, in order of what the operator most needs to know. */
export type SessionMCPHeaderNote = "stale" | "pending" | null;

export function sessionMCPHeaderNote(input: {
  stale: boolean;
  pendingReload: boolean;
  reloadFailed: boolean;
}): SessionMCPHeaderNote {
  if (input.stale) return "stale";
  // A failed reload has its own alert below; the caption would promise what just failed.
  if (input.pendingReload && !input.reloadFailed) return "pending";
  return null;
}

/** A server's full identity: names repeat across owners. */
export function sessionMCPServerTarget(row: SessionMCPServerTarget): SessionMCPServerTarget {
  return { name: row.name, owner: row.owner };
}

export function sameSessionMCPServer(
  left: SessionMCPServerTarget,
  right: SessionMCPServerTarget
): boolean {
  return left.name === right.name && left.owner === right.owner;
}

/** The row a check answered for, found by its full identity (names repeat across owners). */
export function sessionMCPCheckedRow(data: SessionMCPResponse, target: SessionMCPServerTarget) {
  return data.compozy_servers.find(row => sameSessionMCPServer(row, target));
}
