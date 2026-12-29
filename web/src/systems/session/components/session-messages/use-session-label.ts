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
import { useProfiles } from "@/systems/profiles";
import { useWorkspace } from "@/systems/workspace";

import type { SessionPeerAddress } from "../../lib/session-peer-computer";
import { reportAgent, type ReportAgent } from "../../lib/session-report-identity";
import type { SessionPayload } from "../../types";
import type { SessionMessageParty } from "./session-message-party";

/** The workspace selector of a session without a project. */
const USER_WORKSPACE = "@user";

export interface SessionLabelInput {
  sessionId: string;
  /** The other session's workspace; empty resolves its canonical owner. */
  workspaceId: string;
  /** The transcript's own workspace: a different one is named beside the link (Gap 5). */
  currentWorkspaceId: string;
  /** What the daemon recorded with the message, used until the detail read lands. */
  agentName: string | null;
  titleAtSend?: string | null;
  profileId?: string;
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
  profileId = "",
  address = null,
}: SessionLabelInput): SessionLabel {
  const locale = useLocale();

  const currentComputerId = useCurrentComputerId();
  const computer = useSessionPeerComputer(address);
  const computerId = computer?.id ?? currentComputerId;
  // The IDs of a computer that this app cannot reach mean nothing to the one it shows.
  const reachable = computer?.id !== null;
  const read = useSessionLabelRead(reachable ? sessionId : "", workspaceId, computerId);
  const workspaceName = useForeignWorkspaceName({
    workspaceId: read.workspaceId,
    // Another computer is named instead of its workspace.
    currentWorkspaceId: computer ? read.workspaceId : currentWorkspaceId,
    computerId,
    ownerName: read.ownerWorkspaceName,
  });
  const agentLabelOf = useSessionAgentLabelOf({
    computerId,
    enabled: read.data !== undefined && sessionTitleNamesAgent(read.data),
    workspace: read.data?.workspace_id,
    profile: read.data?.profile_name,
  });
  const recordedProfile = useRecordedProfileName(
    reachable && read.data === undefined ? profileId : "",
    computerId
  );
  const alwaysOn = useAlwaysOnIdentity(reachable ? sessionId : "", computerId);
  const recorded = titleAtSend || null;
  const { title, pending } = reachable
    ? sessionLabelTitle(read, sessionId, recorded, agentLabelOf, locale)
    : { title: recorded ?? sessionId, pending: false };
  return {
    sessionId,
    ownerResolved: reachable && read.workspaceId !== "",
    workspaceId: read.workspaceId === USER_WORKSPACE ? "" : read.workspaceId,
    ...alwaysOnParty(title, pending, alwaysOn),
    ...currentIdentity(read.data, agentName, recordedProfile),
    workspaceName,
    ...(computer ? { computer } : {}),
  };
}

/** Finds the workspace of a session, then reads the session there. An empty ID reads nothing. */
function useSessionLabelRead(sessionId: string, workspaceId: string, computerId: ComputerId) {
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
  const { error, isError } = resolvedWorkspaceId === "" ? owner : detail;
  return {
    data: detail.data,
    error,
    isError,
    workspaceId: resolvedWorkspaceId,
    ownerWorkspaceName: owner.data?.workspace_name,
  };
}

/** The name of a workspace that is not the one of this transcript. */
function useForeignWorkspaceName({
  workspaceId,
  currentWorkspaceId,
  computerId,
  ownerName,
}: {
  workspaceId: string;
  currentWorkspaceId: string;
  computerId: ComputerId;
  ownerName: string | undefined;
}): string | null {
  const locale = useLocale();
  const foreign = workspaceId !== "" && workspaceId !== currentWorkspaceId;
  const user = workspaceId === USER_WORKSPACE;
  const workspace = useWorkspace(workspaceId, { computerId, enabled: foreign && !user });
  return sessionLabelWorkspaceName(
    foreign,
    user,
    workspace.data?.workspace.name ?? ownerName,
    locale
  );
}

/** The name of the profile that the message recorded, until the session itself gives it. */
function useRecordedProfileName(profileId: string, computerId: ComputerId): string | null {
  const profiles = useProfiles(profileId !== "", computerId);
  return profiles.data?.find(profile => profile.id === profileId)?.name ?? null;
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

/** Who the session is now, or what the message recorded until the session read lands. */
function currentIdentity(
  session: Pick<SessionPayload, "agent_name" | "profile_name" | "runtime"> | undefined,
  recordedAgent: string | null,
  recordedProfile: string | null
): Pick<SessionMessageParty, "agentName" | "provider" | "profileName"> {
  return {
    agentName: session?.agent_name || recordedAgent,
    provider: sessionRuntimeProvider(session?.runtime),
    profileName: session?.profile_name || recordedProfile,
  };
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
  return owner ? owner.workspace_id || USER_WORKSPACE : "";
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
