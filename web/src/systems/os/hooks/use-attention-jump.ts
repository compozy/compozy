import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import {
  requestSessionFind,
  sessionDetailOptions,
  SessionNotFoundError,
  type SessionFindTarget,
} from "@/systems/session";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import type { OsOpenTarget } from "../lib/os-types";
import { sessionWindowInstanceKey } from "../lib/session-window-identity";
import { useOpenTarget } from "./use-open-target";

export interface AttentionJumpTarget {
  sessionId: string;
  computerId?: ComputerId;
  agentName?: string;
  /** The session's own `workspace_id`; empty for a User session. */
  workspaceId: string;
  /**
   * Where the session opens when it has no window yet. Omitted follows the
   * new-window policy (a tab in the focused window); a surface that promises
   * to keep the current window visible asks for `split`.
   */
  placement?: OsOpenTarget["placement"];
  /**
   * The desktop the session opens on when it has no window yet. Omitted uses
   * the active desktop; a launcher that started on a specific desktop names it
   * so a desktop switch while the session is created cannot move it.
   */
  desktopId?: string;
  /**
   * The session lands in an existing Session window when one qualifies instead of opening
   * another: a session this launcher just created (#825) and a notification jump (#1927).
   * A session that already has a window is focused there either way.
   */
  reuseSessionWindow?: boolean;
  replaceSessionId?: string;
  /** Opens the session at a message of a search, with Find on its words. */
  find?: SessionFindTarget;
}

export type AttentionJump = (target: AttentionJumpTarget) => void;

function sessionRoute(agentName: string, sessionId: string, computerId: ComputerId) {
  return {
    pathname: `/agents/${encodeURIComponent(agentName)}/sessions/${encodeURIComponent(sessionId)}`,
    search: isRemoteComputerId(computerId) ? { computer: computerId } : {},
  };
}

/**
 * One land-on-session behaviour for every attention surface, through
 * `openTarget`: under All projects the session opens in place in the `global`
 * desktop, bound to its scope; with a project or User focused, a foreign
 * session focuses its destination first. Agent notifications may arrive
 * before their session is in an attention list, so the canonical session
 * detail supplies the missing agent route.
 */
export function useAttentionJump(): AttentionJump {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const open = useOpenTarget();
  const activationRef = useRef(0);

  return target => {
    const sessionId = target.sessionId.trim();
    const computerId = normalizeComputerId(target.computerId);
    const binding = ownerDataScope(target.workspaceId);
    const activation = ++activationRef.current;
    if (sessionId === "") {
      notifyUser({
        message: m.shell_commands_couldnt_open_this_session_try_again({}, { locale }),
        tone: "error",
      });
      return;
    }
    const land = (agentName: string) => {
      // In memory only: a window route is saved, and the text of a search is not.
      if (target.find) requestSessionFind({ computerId, sessionId }, target.find);
      open(
        {
          app: "session",
          instanceKey: sessionWindowInstanceKey(sessionId, computerId),
          binding,
          route: sessionRoute(agentName, sessionId, computerId),
          ...(target.placement ? { placement: target.placement } : {}),
          ...(target.desktopId?.trim() ? { desktopId: target.desktopId.trim() } : {}),
          ...(target.replaceSessionId
            ? {
                replaceSessionInstanceKey: sessionWindowInstanceKey(
                  target.replaceSessionId,
                  computerId
                ),
              }
            : {}),
          ...(target.reuseSessionWindow ? { reuseSessionWindow: true } : {}),
        },
        m.shell_commands_couldnt_open_this_session_try_again({}, { locale })
      );
    };
    const agentName = target.agentName?.trim();
    if (agentName) {
      land(agentName);
      return;
    }

    void queryClient
      .ensureQueryData(
        sessionDetailOptions(workspaceSelectorForScope(binding), sessionId, computerId)
      )
      .then(session => {
        if (activation !== activationRef.current) return;
        const resolvedAgentName = session.agent_name.trim();
        if (resolvedAgentName === "") {
          notifyUser({
            message: m.shell_commands_couldnt_open_this_session_try_again({}, { locale }),
            tone: "error",
          });
          return;
        }
        land(resolvedAgentName);
      })
      .catch(error => {
        if (activation !== activationRef.current) return;
        notifyUser({
          message:
            error instanceof SessionNotFoundError
              ? m.shell_commands_session_not_found({}, { locale })
              : m.shell_commands_couldnt_open_this_session_try_again({}, { locale }),
          tone: "error",
        });
      });
  };
}
