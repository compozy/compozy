import { useLocale } from "@compozy/i18n/react";
import type { MenuTreeNode } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { use } from "react";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import { SessionClearContext } from "../contexts/session-clear-context-value";
import { SessionDeriveContext } from "../contexts/session-derive-context-value";
import { SessionForkContext } from "../contexts/session-fork-context-value";
import { SessionMenuOpenContext } from "../contexts/session-menu-open-context-value";
import type { SessionMenuSourceData } from "../contexts/session-menu-source-context-value";
import { SessionSameSetupContext } from "../contexts/session-same-setup-context-value";
import { SessionMoveToComputerContext } from "../contexts/session-move-to-computer-context-value";
import { SessionLabelPickerContext } from "../contexts/session-label-picker-context-value";
import { SessionProfileMoveContext } from "../contexts/session-profile-move-context-value";
import { isSessionUnavailable } from "../adapters/session-api-errors";
import { sessionDetailOptions } from "../lib/query-options";
import { copySessionText } from "../lib/session-copy";
import { isSubagentSession } from "../lib/session-hierarchy";
import type { SessionMenuLinkedWork } from "../lib/session-menu-linked-work";
import {
  sessionMenuTree,
  type SessionMenuInput,
  type SessionRowLayoutMenu,
} from "../lib/session-menu-tree";
import { sessionComputerOf } from "../lib/session-row-ref";
import type { SessionListTarget, SessionPayload } from "../types";
import type { SessionLifecycleActionHandlers } from "./session-lifecycle-types";
import { useAlwaysOnSessionMenu } from "./use-always-on-session-menu";
import { useSessionAgentLabelOf } from "./use-session-display-title";
import { requestSessionLinkDialog } from "./use-session-link-dialog";
import { requestSessionParentPicker } from "./use-session-parent-picker";

export interface SessionRowMenuOptions {
  /** `session-row` behind `…`, `session-row-menu` on right-click. */
  testIdPrefix: string;
  /** Folder moves and manual order; a list root row or a card's read layout. */
  layout?: SessionRowLayoutMenu;
  /** The full linked work once read; absent, the catalog summary's lead stands in. */
  linkedWork?: SessionMenuSourceData["linkedWork"];
  /** Opens this session: Link another… and Show all need its window. */
  onOpen?: () => void;
  /** The session's listed parent is archived; omitted, the menu reads the parent itself. */
  parentArchived?: boolean;
}

/**
 * Whether an archived subagent session's parent is archived too, so Unarchive stays out (the
 * daemon refuses it). A host that lists the parent says so; otherwise the menu, mounted only while
 * open, reads the parent once. Until that read shows an active or deleted parent, Unarchive
 * stays out.
 */
function useParentArchived(session: SessionPayload, listed: boolean | undefined): boolean {
  const workspaceId = session.workspace_id ?? "";
  const parentId =
    listed === undefined && workspaceId && session.archived_at && isSubagentSession(session)
      ? (session.lineage?.parent_session_id ?? "")
      : "";
  const computerId = sessionComputerOf(session);
  // The detail options read only with both ids, so a session with no parent to read reads nothing.
  const parent = useQuery(
    sessionDetailOptions(
      workspaceId,
      parentId,
      isRemoteComputerId(computerId) ? computerId : undefined
    )
  );
  if (listed !== undefined) return listed;
  if (parentId === "") return false;
  if (parent.data) return Boolean(parent.data.archived_at);
  // A deleted parent holds nothing back. A read still pending or failed leaves the parent unknown.
  return !isSessionUnavailable(parent.error);
}

/** The catalog row's own linked work: its summary's lead, before the full list is read. */
function summaryLinkedWork(session: SessionPayload): SessionMenuSourceData["linkedWork"] {
  const summary = session.linked_work;
  return summary?.lead ? { items: [summary.lead], total: summary.total, refreshing: false } : null;
}

function linkedWorkMenu(
  session: SessionPayload,
  options: SessionRowMenuOptions,
  openSession: ((target: SessionListTarget) => void) | null,
  computerId: ComputerId
): SessionMenuLinkedWork | null {
  const work = options.linkedWork ?? summaryLinkedWork(session);
  if (!work) return null;
  const { onOpen } = options;
  const remote = isRemoteComputerId(computerId);
  return {
    ...work,
    ...(onOpen
      ? {
          // The link dialog lives in the session's window: open it, then ask for the dialog.
          onLink: () => {
            onOpen();
            requestSessionLinkDialog(session.id, computerId);
          },
          onShowAll: onOpen,
        }
      : {}),
    // A rolled-up item's child shares the session's project; its agent resolves on open.
    ...(openSession
      ? {
          onOpenSession: (id: string) =>
            openSession({
              id,
              agent_name: "",
              workspace_id: session.workspace_id,
              ...(remote ? { computerId } : {}),
            }),
        }
      : {}),
  };
}

function openParentPicker(source: SessionPayload) {
  requestSessionParentPicker(source.id);
}

function useLocalRowMenuActions(
  sessionId: string,
  actions: SessionLifecycleActionHandlers,
  remote: boolean
): Pick<
  SessionMenuInput,
  "onFork" | "onSameSetup" | "profileTargets" | "onMoveToProfile" | "clear" | "onMoveUnder"
> {
  const requestFork = use(SessionForkContext);
  const requestSameSetup = use(SessionSameSetupContext);
  const clear = use(SessionClearContext);
  const profileMove = use(SessionProfileMoveContext);
  if (remote) return { clear: null };
  return {
    onFork: requestFork ?? undefined,
    onSameSetup: requestSameSetup ?? undefined,
    profileTargets: profileMove?.targets,
    onMoveToProfile: profileMove?.request,
    clear: clear?.sessionId === sessionId ? clear : null,
    onMoveUnder: actions.onAdopt ? openParentPicker : undefined,
  };
}

/**
 * One session's menu tree for its row or card, `…` or right-click: the session's verbs, plus the
 * Continue, Fork, New session with same setup, Move to profile and Clear conversation entries the surrounding host provides,
 * and Move under… where the host can move lineage.
 */
export function useSessionRowMenuTree(
  session: SessionPayload,
  actions: SessionLifecycleActionHandlers,
  options: SessionRowMenuOptions
): MenuTreeNode[] {
  const locale = useLocale();

  const requestContinue = use(SessionDeriveContext);
  const parentArchived = useParentArchived(session, options.parentArchived);
  const moveToComputer = use(SessionMoveToComputerContext);
  const openLabelPicker = use(SessionLabelPickerContext);
  const openSession = use(SessionMenuOpenContext);
  const computerId = sessionComputerOf(session);
  const remote = isRemoteComputerId(computerId);
  const localActions = useLocalRowMenuActions(session.id, actions, remote);
  const alwaysOn = useAlwaysOnSessionMenu(session, options.onOpen, openSession);
  const agentLabelOf = useSessionAgentLabelOf({
    workspace: remote ? (session.workspace_id ?? null) : session.workspace_id,
    profile: session.profile_name,
    ...(remote ? { computerId } : {}),
  });
  return sessionMenuTree(
    {
      session,
      agentLabelOf,
      actions,
      testIdPrefix: options.testIdPrefix,
      alwaysOn,
      ...localActions,
      ...(moveToComputer ? { onMoveToComputer: moveToComputer } : {}),
      ...(openLabelPicker
        ? {
            onLabels: (target: SessionPayload) =>
              openLabelPicker({
                targets: [target],
                computerId: sessionComputerOf(target),
                profileName: target.profile_name,
                anchorElement: () =>
                  document.querySelector<HTMLElement>(
                    `[data-testid="session-row-actions-${target.id}"]`
                  ),
                fallbackAnchorElement: () =>
                  document.querySelector<HTMLElement>(
                    `[data-testid="session-row-actions-${target.id}"]`
                  ),
              }),
          }
        : {}),
      onContinue: requestContinue ?? undefined,
      layout: options.layout,
      parentArchived,
      linkedWork: linkedWorkMenu(session, options, openSession, computerId),
      onCopy: (text, kind) => void copySessionText(text, kind),
    },
    locale
  );
}
