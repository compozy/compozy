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

import { isRemoteComputerId } from "@/lib/computer-scope";
import {
  GLOBAL_SCOPE,
  agentInstanceBinding,
  agentInstanceDefinitionGone,
  agentInstanceMoving,
  agentInstanceResumeBlocked,
  useAgentInstanceActions,
  useAgentInstances,
} from "@/systems/agent";

import type { SessionMenuAlwaysOn } from "../lib/session-menu-always-on";
import { sessionAgentMovedAway } from "../lib/agent-move-place";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { sessionComputerOf } from "../lib/session-row-ref";
import { requestSessionNewSideChat } from "../lib/session-side-toggle-request";
import type { SessionListTarget, SessionPayload } from "../types";
import { requestAlwaysOnArchiveDialog } from "./use-always-on-archive-dialog";
import { useSessionDisplayTitle } from "./use-session-display-title";

function withoutWork(menu: SessionMenuAlwaysOn): SessionMenuAlwaysOn {
  return {
    ...menu,
    onCheckNow: undefined,
    onPreviewRead: undefined,
    onNewSideChat: undefined,
    onArchiveAgent: undefined,
  };
}

/**
 * Instance-safe handlers for an always-on main session's context/`…` menu and Archive Restore.
 * Uses `useRouter({ warn: false })` so router-less unit tests never throw.
 */
export function useAlwaysOnSessionMenu(
  session: SessionPayload,
  onOpen?: () => void,
  openSession?: ((target: SessionListTarget) => void) | null
): SessionMenuAlwaysOn | null {
  const locale = useLocale();

  const isAlwaysOn = isAlwaysOnSession(session);
  const computerId = sessionComputerOf(session);
  const remote = isRemoteComputerId(computerId);
  const queryClient = useQueryClient();
  const router = useRouter({ warn: false });
  const title = useSessionDisplayTitle(session);
  const instanceActions = useAgentInstanceActions(remote ? computerId : undefined);
  const instances = useAgentInstances(remote ? computerId : undefined, isAlwaysOn);

  if (!isAlwaysOn) return null;

  const ref = alwaysOnInstanceRef(session);
  const liveInstance = ref ? instances.find(item => item.id === ref.id) : undefined;
  const archived = isArchivedAlwaysOnSession(session);
  const paused = (liveInstance?.state ?? session.instance_summary.state) === "paused";
  const moving = liveInstance ? agentInstanceMoving(liveInstance) : false;
  const resumeBlocked = liveInstance ? agentInstanceResumeBlocked(liveInstance) : false;
  const definitionGone = liveInstance ? agentInstanceDefinitionGone(liveInstance) : false;
  const binding = liveInstance
    ? agentInstanceBinding(liveInstance)
    : {
        workspace: session.workspace_id || GLOBAL_SCOPE,
        profile: session.profile_name,
      };
  const invalidate = () =>
    invalidateSessionMutationQueries(
      queryClient,
      session.workspace_id ?? "",
      session.id,
      remote ? computerId : undefined
    );

  const openAgentRoute = (page?: "check-ins") => {
    if (!router || remote || definitionGone) return;
    if (page) {
      void router.navigate({
        to: "/agents/$name/$page",
        params: { name: session.agent_name, page },
        search: binding,
      });
      return;
    }
    void router.navigate({
      to: "/agents/$name",
      params: { name: session.agent_name },
      search: binding,
    });
  };

  const menu: SessionMenuAlwaysOn = {
    paused,
    archived,
    resumeBlocked,
    ...(ref
      ? {
          onCheckNow: () => {
            void instanceActions
              .checkNowAsync(ref)
              .then(async () => {
                toast.message(m.session_actions_checking_title({ title }, { locale }));
                await invalidate();
              })
              .catch(() => undefined);
          },
          onTogglePause: () => {
            const run = paused ? instanceActions.resumeAsync : instanceActions.pauseAsync;
            void run(ref)
              .then(async () => {
                await invalidate();
              })
              .catch(() => undefined);
          },
          onArchiveAgent: () =>
            requestAlwaysOnArchiveDialog({
              session,
              title,
              ...(remote ? { computerId } : {}),
            }),
          onRestoreAgent: () => {
            void instanceActions
              .unarchiveAsync(ref)
              .then(async () => {
                toast.message(m.session_actions_restored_title({ title }, { locale }));
                await invalidate();
              })
              .catch(() => undefined);
          },
        }
      : {}),
    ...(!remote && !definitionGone
      ? {
          onPreviewRead: () => openAgentRoute("check-ins"),
          onOpenSettings: () => openAgentRoute(),
        }
      : {}),
    ...(onOpen || openSession
      ? {
          onNewSideChat: () => {
            if (onOpen) onOpen();
            else openSession?.(session);
            requestSessionNewSideChat(session.id);
          },
        }
      : {}),
  };
  // A move holds the agent, so nothing starts work here or archives it.
  if (moving) return withoutWork(menu);
  // The agent works on another computer, so only the row in its window can restore it here.
  return sessionAgentMovedAway(session) ? { ...menu, onRestoreAgent: undefined } : menu;
}
