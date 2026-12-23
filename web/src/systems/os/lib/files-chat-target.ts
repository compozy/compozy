import type { ComputerId } from "@/lib/computer-scope";
import { USER_SCOPE_SELECTOR, windowDataScope } from "@/systems/workspace";

import type { OsDesktopRuntimeStore } from "./os-types";
import { recentSessionWindows, sessionWindowsBeside, type SessionWindow } from "./session-windows";

export interface FilesChatTarget {
  sessionId: string;
  /** The session's own scope: a project id, or `@user`. */
  workspaceId: string;
}

/** The Files window that asks, its project, and the session that opened it. */
export interface FilesChatSource {
  windowId: string;
  workspaceId: string;
  computerId: ComputerId;
  openerSessionId: string | null;
}

/**
 * The sessions that Add to chat can go to, best first: a session in the same desktop tab, the
 * session that opened the Files window, then the project's session windows by last use.
 */
export function filesChatTargets(
  state: Pick<OsDesktopRuntimeStore, "windows" | "client" | "snapshot">,
  { windowId, workspaceId, computerId, openerSessionId }: FilesChatSource
): FilesChatTarget[] {
  const targets = new Map<string, FilesChatTarget>();
  const offer = (target: FilesChatTarget) => {
    if (!targets.has(target.sessionId)) targets.set(target.sessionId, target);
  };
  const owner = ({ window }: SessionWindow): string | null => {
    const scope = windowDataScope(state.snapshot?.workspaceId, window.route.search.workspace);
    if (scope?.kind === "user") return USER_SCOPE_SELECTOR;
    return scope?.kind === "project" ? scope.workspaceId : null;
  };
  for (const beside of sessionWindowsBeside(state, windowId, computerId)) {
    const project = owner(beside);
    if (project !== null) offer({ sessionId: beside.sessionId, workspaceId: project });
  }
  if (openerSessionId !== null) offer({ sessionId: openerSessionId, workspaceId });
  for (const recent of recentSessionWindows(state, computerId)) {
    if (owner(recent) === workspaceId) offer({ sessionId: recent.sessionId, workspaceId });
  }
  return [...targets.values()];
}
