import {
  alwaysOnInstanceRef,
  isAlwaysOnSession,
  isArchivedAlwaysOnSession,
} from "@compozy/client-core/always-on";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useRouter } from "@tanstack/react-router";

import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  GLOBAL_SCOPE,
  agentInstanceBinding,
  agentInstanceDefinitionGone,
  agentInstanceMoving,
  agentInstanceResumeBlocked,
  useAgentInstanceActions,
  useAgentInstances,
  type AgentInstancePayload,
} from "@/systems/agent";

import type { SessionMenuAlwaysOn } from "../lib/session-menu-always-on";
import { sessionAgentMovedAway } from "../lib/agent-move-place";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionComputerOf } from "../lib/session-row-ref";
import { requestSessionNewSideChat } from "../lib/session-side-toggle-request";
import type { SessionListTarget, SessionPayload } from "../types";
import { requestAlwaysOnArchiveDialog } from "./use-always-on-archive-dialog";
import { useSessionDisplayTitle } from "./use-session-display-title";

type InstanceRef = NonNullable<ReturnType<typeof alwaysOnInstanceRef>>;
type InstanceBinding = ReturnType<typeof agentInstanceBinding>;

/** What the live agent allows. Without it, the summary of the session is all that is known. */
function agentFacts(session: SessionPayload, instance: AgentInstancePayload | undefined) {
  if (!instance) {
    const binding: InstanceBinding = {
      workspace: session.workspace_id || GLOBAL_SCOPE,
      profile: session.profile_name,
    };
    return {
      paused: session.instance_summary?.state === "paused",
      moving: false,
      resumeBlocked: false,
      definitionGone: false,
      binding,
    };
  }
  return {
    paused: instance.state === "paused",
    moving: agentInstanceMoving(instance),
    resumeBlocked: agentInstanceResumeBlocked(instance),
    definitionGone: agentInstanceDefinitionGone(instance),
    binding: agentInstanceBinding(instance),
  };
}

function sideChatVerb(
  session: SessionPayload,
  onOpen: (() => void) | undefined,
  openSession: ((target: SessionListTarget) => void) | null | undefined
): Pick<SessionMenuAlwaysOn, "onNewSideChat"> {
  if (!onOpen && !openSession) return {};
  return {
    onNewSideChat: () => {
      if (onOpen) onOpen();
      else openSession?.(session);
      requestSessionNewSideChat(session.id);
    },
  };
}

/** Removes the verbs that do not apply while a move holds the agent or after it moved away. */
function allowedVerbs(
  menu: SessionMenuAlwaysOn,
  moving: boolean,
  movedAway: boolean
): SessionMenuAlwaysOn {
  // A move holds the agent, so nothing starts work here or archives it.
  if (moving) {
    return {
      ...menu,
      onCheckNow: undefined,
      onPreviewRead: undefined,
      onNewSideChat: undefined,
      onArchiveAgent: undefined,
    };
  }
  // The agent works on another computer, so only the row in its window can restore it here.
  return movedAway ? { ...menu, onRestoreAgent: undefined } : menu;
}

/** The verbs that call the daemon for the agent of the session. */
function useAgentVerbs(session: SessionPayload, remoteId: ComputerId | undefined) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const title = useSessionDisplayTitle(session);
  const actions = useAgentInstanceActions(remoteId);
  const settle = (call: Promise<unknown>, done?: string) => {
    void call
      .then(async () => {
        if (done) toast.message(done);
        await invalidateSessionMutationQueries(
          queryClient,
          session.workspace_id ?? "",
          session.id,
          remoteId
        );
      })
      .catch(() => undefined);
  };
  return (ref: InstanceRef, paused: boolean) => ({
    onCheckNow: () =>
      settle(actions.checkNowAsync(ref), m.session_actions_checking_title({ title }, { locale })),
    onTogglePause: () => settle(paused ? actions.resumeAsync(ref) : actions.pauseAsync(ref)),
    onArchiveAgent: () =>
      requestAlwaysOnArchiveDialog({
        session,
        title,
        ...(remoteId ? { computerId: remoteId } : {}),
      }),
    onRestoreAgent: () =>
      settle(actions.unarchiveAsync(ref), m.session_actions_restored_title({ title }, { locale })),
  });
}

/** Uses `useRouter({ warn: false })` so router-less unit tests never throw. */
function useOpenAgentPage() {
  const router = useRouter({ warn: false });
  return (name: string, search: InstanceBinding, page?: "check-ins") => {
    if (!router) return;
    if (page) {
      void router.navigate({ to: "/agents/$name/$page", params: { name, page }, search });
      return;
    }
    void router.navigate({ to: "/agents/$name", params: { name }, search });
  };
}

/**
 * Instance-safe handlers for an always-on main session's context/`…` menu and Archive Restore.
 */
export function useAlwaysOnSessionMenu(
  session: SessionPayload,
  onOpen?: () => void,
  openSession?: ((target: SessionListTarget) => void) | null
): SessionMenuAlwaysOn | null {
  const isAlwaysOn = isAlwaysOnSession(session);
  const computerId = sessionComputerOf(session);
  const remoteId = isRemoteComputerId(computerId) ? computerId : undefined;
  const agentVerbs = useAgentVerbs(session, remoteId);
  const openAgentPage = useOpenAgentPage();
  const instances = useAgentInstances(remoteId, isAlwaysOn);

  if (!isAlwaysOn) return null;

  const ref = alwaysOnInstanceRef(session);
  const { paused, moving, resumeBlocked, definitionGone, binding } = agentFacts(
    session,
    instances.find(item => item.id === ref?.id)
  );
  const menu: SessionMenuAlwaysOn = {
    paused,
    archived: isArchivedAlwaysOnSession(session),
    resumeBlocked,
    ...(ref ? agentVerbs(ref, paused) : {}),
    ...(remoteId || definitionGone
      ? {}
      : {
          onPreviewRead: () => openAgentPage(session.agent_name, binding, "check-ins"),
          onOpenSettings: () => openAgentPage(session.agent_name, binding),
        }),
    ...sideChatVerb(session, onOpen, openSession),
  };
  return allowedVerbs(menu, moving, sessionAgentMovedAway(session));
}
