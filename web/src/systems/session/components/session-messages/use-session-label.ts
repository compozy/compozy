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
import { useSessionPeerComputer } from "@/systems/session/hooks/use-session-peer-computer";
import { useAgentInstances } from "@/systems/agent";
import { useWorkspace } from "@/systems/workspace";

import type { SessionPeerAddress } from "../../lib/session-peer-computer";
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
  /** The recorded computer of the other session; absent on the computer of this transcript. */
  address?: SessionPeerAddress | null;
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
 * A session on another computer reads from that computer. When this app cannot
 * reach it, nothing is read: the recorded title stays and has no link.
 */
export function useSessionLabel({
  sessionId,
  workspaceId,
  currentWorkspaceId,
  agentName,
  titleAtSend = null,
  address = null,
}: SessionLabelInput): SessionLabel {
  const locale = useLocale();

  const currentComputerId = useCurrentComputerId();
  const computer = useSessionPeerComputer(address);
  const computerId = computer?.id ?? currentComputerId;
  // The IDs of a computer that this app cannot reach mean nothing to the one it shows.
  const reachable = computer?.id !== null;
  const owner = useQuery({
    ...sessionOwnerOptions(sessionId, computerId),
    enabled: reachable && workspaceId === "" && sessionId !== "",
  });
  // A failed refetch can leave stale owner data in the cache.
  const resolvedWorkspaceId =
    workspaceId || ownerWorkspaceSelector(owner.isSuccess ? owner.data : undefined);
  const detail = useQuery({
    ...sessionDetailOptions(resolvedWorkspaceId, sessionId, computerId),
    staleTime: SESSION_NAME_STALE_TIME_MS,
    enabled: reachable && resolvedWorkspaceId !== "" && sessionId !== "",
    refetchInterval: false,
    retry: false,
  });
  // Another computer is named instead of its workspace.
  const crossWorkspace =
    !computer && resolvedWorkspaceId !== "" && resolvedWorkspaceId !== currentWorkspaceId;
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
  const alwaysOn = useAlwaysOnIdentity(reachable ? sessionId : "", computerId);
  const labelRead = resolvedWorkspaceId === "" ? owner : detail;
  const recorded = titleAtSend || null;
  const { title, pending } = reachable
    ? sessionLabelTitle(
        { data: detail.data, error: labelRead.error, isError: labelRead.isError },
        sessionId,
        recorded,
        agentLabelOf,
        locale
      )
    : { title: recorded ?? sessionId, pending: false };
  return {
    sessionId,
    ownerResolved: reachable && resolvedWorkspaceId !== "",
    workspaceId: userDestination ? "" : resolvedWorkspaceId,
    ...alwaysOnParty(title, pending, alwaysOn),
    agentName: reachable ? detail.data?.agent_name || agentName : agentName,
    provider: reachable ? sessionRuntimeProvider(detail.data?.runtime) : null,
    workspaceName: sessionLabelWorkspaceName(
      crossWorkspace,
      userDestination,
      workspace.data?.workspace.name ?? owner.data?.workspace_name,
      locale
    ),
    ...(computer ? { computer } : {}),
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
