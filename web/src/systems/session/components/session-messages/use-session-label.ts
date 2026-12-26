import { sessionTitleNamesAgent, type SessionAgentLabelOf } from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/transcript_messages";
import type { ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQuery } from "@tanstack/react-query";

import { SessionNotFoundError } from "@/systems/session/adapters/session-api-errors";
import {
  SESSION_NAME_STALE_TIME_MS,
  sessionDetailOptions,
  sessionOwnerOptions,
} from "@/systems/session/lib/query-options";
import { getSessionDisplayTitle } from "@/systems/session/lib/session-display-title";
import { useSessionAgentLabelOf } from "@/systems/session/hooks/use-session-display-title";
import { useAgentInstances } from "@/systems/agent";
import { useWorkspace } from "@/systems/workspace";

import { reportAgent, type ReportAgent } from "../../lib/session-report-identity";
import type { SessionMessageParty } from "./session-message-party";

export interface SessionLabelInput {
  sessionId: string;
  /** The other session's workspace; empty resolves its canonical owner. */
  workspaceId: string;
  /** The transcript's own workspace: a different one is named beside the link (Gap 5). */
  currentWorkspaceId: string;
  /** What the daemon recorded with the message, used until the detail read lands. */
  agentName: string | null;
  titleAtSend?: string | null;
}

export interface SessionLabel extends SessionMessageParty {
  /** An empty workspace ID can mean either a resolved User owner or a pending lookup. */
  ownerResolved: boolean;
}

/**
 * Any session a message names (S1–S4), read through the canonical detail
 * cache like `useSubagentOrigin`: the current title (a rename shows the new
 * one), the provider mark, and "a deleted session" once the read answers 404.
 * While the read is in flight the recorded title stands in; with none, the
 * label is `pending` and names nothing. A failed read that is not a 404 keeps
 * the recorded title, or the session id, because the session may still exist.
 */
export function useSessionLabel({
  sessionId,
  workspaceId,
  currentWorkspaceId,
  agentName,
  titleAtSend = null,
}: SessionLabelInput): SessionLabel {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const owner = useQuery({
    ...sessionOwnerOptions(sessionId, computerId),
    enabled: workspaceId === "" && sessionId !== "",
  });
  // A failed refetch can leave stale owner data in the cache.
  const resolvedWorkspaceId =
    workspaceId || ownerWorkspaceSelector(owner.isSuccess ? owner.data : undefined);
  const detail = useQuery({
    ...sessionDetailOptions(resolvedWorkspaceId, sessionId, computerId),
    staleTime: SESSION_NAME_STALE_TIME_MS,
    enabled: resolvedWorkspaceId !== "" && sessionId !== "",
    refetchInterval: false,
    retry: false,
  });
  const crossWorkspace = resolvedWorkspaceId !== "" && resolvedWorkspaceId !== currentWorkspaceId;
  const userDestination = resolvedWorkspaceId === "@user";
  const workspace = useWorkspace(resolvedWorkspaceId, {
    computerId,
    enabled: crossWorkspace && !userDestination,
  });
  const agentLabelOf = useSessionAgentLabelOf({
    computerId,
    enabled: detail.data !== undefined && sessionTitleNamesAgent(detail.data),
    workspace: detail.data?.workspace_id,
    profile: detail.data?.profile_name,
  });
  const alwaysOn = useAlwaysOnIdentity(sessionId, computerId);
  const labelRead = resolvedWorkspaceId === "" ? owner : detail;
  const { title, pending } = sessionLabelTitle(
    { data: detail.data, error: labelRead.error, isError: labelRead.isError },
    sessionId,
    titleAtSend || null,
    agentLabelOf,
    locale
  );
  return {
    sessionId,
    ownerResolved: resolvedWorkspaceId !== "",
    workspaceId: userDestination ? "" : resolvedWorkspaceId,
    ...alwaysOnParty(title, pending, alwaysOn),
    agentName: detail.data?.agent_name || agentName,
    provider: sessionRuntimeProvider(detail.data?.runtime),
    workspaceName: sessionLabelWorkspaceName(
      crossWorkspace,
      userDestination,
      workspace.data?.workspace.name ?? owner.data?.workspace_name,
      locale
    ),
  };
}

/** An always-on agent's current main speaks as the agent, not as its session (S12). */
function useAlwaysOnIdentity(sessionId: string, computerId: ComputerId): ReportAgent | null {
  const alwaysOn = useAgentInstances(computerId).find(
    instance => sessionId !== "" && instance.main_session_id === sessionId
  );
  return alwaysOn ? reportAgent(alwaysOn, alwaysOn.agent_name) : null;
}

/** The title a party reads: an always-on main names its agent and never waits on its session read. */
function alwaysOnParty(
  title: string | null,
  pending: boolean | undefined,
  alwaysOn: ReportAgent | null
): Pick<SessionMessageParty, "title" | "pending" | "alwaysOn"> {
  // The cached agent list can still name a deleted session as its main.
  if (alwaysOn && (pending || title !== null)) return { title: alwaysOn.label, alwaysOn };
  return pending ? { title, pending } : { title };
}

interface SessionRuntimeRoutes {
  effective?: { provider?: string } | null;
  selected?: { provider?: string } | null;
}

function sessionRuntimeProvider(runtime: SessionRuntimeRoutes | null | undefined): string | null {
  return runtime?.effective?.provider?.trim() || runtime?.selected?.provider?.trim() || null;
}

interface SessionDetailRead {
  data?: Parameters<typeof getSessionDisplayTitle>[0];
  error: unknown;
  isError: boolean;
}

// The label's title: the current one once read, nothing for a deleted session,
// the recorded title while the read is in flight, and the id after a failed read.
function sessionLabelTitle(
  detail: SessionDetailRead,
  sessionId: string,
  recorded: string | null,
  agentLabelOf: SessionAgentLabelOf,
  locale: Locale
): { title: string | null; pending: boolean } {
  if (detail.error instanceof SessionNotFoundError) return { title: null, pending: false };
  if (detail.data)
    return { title: getSessionDisplayTitle(detail.data, agentLabelOf, locale), pending: false };
  if (detail.isError) return { title: recorded ?? sessionId, pending: false };
  return { title: recorded, pending: recorded === null };
}

/** An unresolved owner disables detail reads; a resolved owner without a project is User. */
function ownerWorkspaceSelector(owner: { workspace_id?: string } | undefined): string {
  return owner ? owner.workspace_id || "@user" : "";
}

/** Name foreign destinations without querying project metadata for the User scope. */
function sessionLabelWorkspaceName(
  crossWorkspace: boolean,
  user: boolean,
  name: string | undefined,
  locale: Locale
): string | null {
  if (!crossWorkspace) return null;
  return user ? m.transcript_messages_user({}, { locale }) : (name ?? null);
}
