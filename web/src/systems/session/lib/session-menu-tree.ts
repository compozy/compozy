import type { SessionAgentLabelOf } from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
/**
 * One session's menu as one pure tree. A list row and a Kanban card render it on right-click and
 * behind `…`, so the four entry points cannot drift: a host changes only the facts and handlers it
 * passes. Frequent verbs stay at the top level, related verbs sit behind Copy ▸, New from this ▸,
 * the linked work submenu and Move ▸; lifecycle verbs follow, and Clear conversation and Delete
 * close the menu. A verb the session or host cannot take is absent, never disabled.
 */
import { ArrowRight, Clipboard, CopyPlus, FolderInput, GitBranch, Link2 } from "@compozy/ui/icons";

import { tidyMenuTree, type MenuTreeNode } from "@compozy/ui";

import type { SessionFolderPayload, SessionPayload } from "../types";
import { isAlwaysOnSession } from "./always-on-session-view";
import {
  alwaysOnSessionMenuTree,
  sessionMenuFolderNodes,
  sessionMenuOrderNodes,
  type SessionMenuAlwaysOn,
} from "./session-menu-always-on";
import type { SessionCopyKind } from "./session-copy";
import { getSessionDisplayTitle } from "./session-display-title";
import {
  isSettledSubagentSession,
  isSubagentSession,
  sessionTreeParentId,
} from "./session-hierarchy";
import { sessionIsInLater } from "./session-later";
import {
  sessionBatchAction,
  sessionRowAction,
  type SessionMenuActionId,
} from "./session-menu-actions";
import {
  linkedPullRequestUrls,
  sessionLinkedWorkNode,
  type SessionMenuLinkedWork,
} from "./session-menu-linked-work";
import { sessionCanMoveToComputer } from "./session-move-state";
import { isSessionLabelOwner } from "./session-labels-model";
import { sessionCanTakeOver } from "./session-reparent";
import { sessionRowBusy, type SessionRowBusyState } from "./session-row-busy";
import { isUserControllableSession } from "./session-running";

/** Folder and manual-order verbs a root session adds under Move ▸. */
export interface SessionRowLayoutMenu {
  folders: readonly SessionFolderPayload[];
  /** The folder holding the session, or null in the workspace root. */
  folderId: string | null;
  onMove: (folderId: string | null) => void;
  /** Present only under the list's Manual sort, where the row can move that way. */
  onMoveUp?: () => void;
  onMoveDown?: () => void;
}

type SessionVerb = (session: SessionPayload) => void;

/**
 * The session verbs the tree reads. The lifecycle hooks' handlers (`SessionLifecycleActionHandlers`)
 * satisfy it; an optional verb a host lacks is left out of the menu. Work in progress on the row or
 * the complete host disables every verb but Copy.
 */
export interface SessionMenuActions extends SessionRowBusyState {
  onRename: SessionVerb;
  onStop: SessionVerb;
  onArchive: SessionVerb;
  onUnarchive: SessionVerb;
  onDelete: SessionVerb;
  onMarkSeen?: SessionVerb;
  onMoveToLater?: SessionVerb;
  onBackFromLater?: SessionVerb;
  /** Make top-level and Take over both detach the session from its parent. */
  onMakeTopLevel?: SessionVerb;
  /** Pin to top and Unpin; absent where the host shows no Pinned section. */
  onPin?: SessionVerb;
  onUnpin?: SessionVerb;
}

export interface SessionMenuProfileTarget {
  id: string;
  name: string;
}

/** What the host knows beyond the session, and the handlers it can act with. */
export interface SessionMenuInput {
  session: SessionPayload;
  actions: SessionMenuActions;
  /** `session-row` behind `…`, `session-row-menu` on right-click; ids read `<prefix>-<verb>-<id>`. */
  testIdPrefix: string;
  onContinue?: (session: SessionPayload) => void;
  onFork?: (session: SessionPayload) => void;
  /** New session with same setup: an empty session with this session's setup, no conversation. */
  onSameSetup?: (session: SessionPayload) => void;
  /** Other active profiles; Move to profile opens its dialog. */
  profileTargets?: readonly SessionMenuProfileTarget[];
  onMoveToProfile?: (session: SessionPayload, target: SessionMenuProfileTarget) => void;
  /**
   * Opens Continue on another computer. The host routes it to the Pro or link prompt or to the
   * dialog (`sessionMoveEntry`), so the item shows for every session `sessionCanMoveToComputer`
   * accepts. A browser on a hosted route passes no handler: moves start only on the controller.
   */
  onMoveToComputer?: (session: SessionPayload) => void;
  /** Opens the Move under… parent picker; absent where the host cannot move lineage. */
  onMoveUnder?: (session: SessionPayload) => void;
  /** Opens the root session Labels picker; rendered only when `isSessionLabelOwner(session)` is true. */
  onLabels?: (session: SessionPayload) => void;
  /** Clear conversation, offered by the window that has this session open. */
  clear?: { canClear: boolean; request: () => void } | null;
  layout?: SessionRowLayoutMenu;
  linkedWork?: SessionMenuLinkedWork | null;
  onCopy: (text: string, kind: SessionCopyKind) => void;
  /** The agent catalog's display labels, so Copy title matches the row's title. */
  agentLabelOf?: SessionAgentLabelOf;
  /** The session's listed parent is archived: an archived subagent session waits for it. */
  parentArchived?: boolean;
  /** The session moved to another computer: this copy is read-only (US-005). */
  moved?: SessionMenuMoved | null;
  /** Always-on instance verbs when the session is an always-on agent main session (`US-001`). */
  alwaysOn?: SessionMenuAlwaysOn | null;
}

export type { SessionMenuAlwaysOn };

export interface SessionMenuMoved {
  targetName: string;
  /** Opens the session where it runs now; absent when that computer is not reachable. */
  onOpen?: () => void;
}

type ItemNode = Extract<MenuTreeNode, { kind: "item" }>;

const separator = (id: string): MenuTreeNode => ({ kind: "separator", id });

function verbNode(
  input: SessionMenuInput,
  id: SessionMenuActionId,
  onSelect: () => void,
  extra: Partial<ItemNode> = {},
  locale: Locale
): ItemNode {
  const action = sessionRowAction(id, input.session, locale);
  return {
    kind: "item",
    id,
    label: action.label,
    icon: action.icon,
    testId: testIdOf(input, id),
    disabled: sessionRowBusy(input.actions, input.session),
    onSelect,
    ...extra,
  };
}

function testIdOf(input: SessionMenuInput, id: string): string {
  return `${input.testIdPrefix}-${id}-${input.session.id}`;
}

function isTopLevel(session: SessionPayload): boolean {
  return !isSubagentSession(session) && sessionTreeParentId(session) === "";
}

/** Copy ▸ — every text the session can hand out. Copying never waits on a pending action. */
function copyNode(input: SessionMenuInput, locale: Locale): MenuTreeNode {
  const { session, onCopy } = input;
  const branch = session.branch;
  const urls = linkedPullRequestUrls(input.linkedWork?.items ?? []);
  const copy = (id: SessionMenuActionId, text: string, kind: SessionCopyKind) =>
    verbNode(input, id, () => onCopy(text, kind), { disabled: false }, locale);
  return {
    kind: "sub",
    id: "copy",
    label: m.session_list_copy({}, { locale }),
    icon: Clipboard,
    testId: testIdOf(input, "copy"),
    children: [
      copy("copy-id", session.id, "Session ID"),
      copy("copy-title", getSessionDisplayTitle(session, input.agentLabelOf, locale), "Title"),
      separator("copy-work"),
      ...(branch
        ? [
            {
              kind: "item",
              id: "copy-branch",
              label: m.session_list_copy_branch_name({}, { locale }),
              icon: GitBranch,
              testId: testIdOf(input, "copy-branch"),
              onSelect: () => onCopy(branch, "Branch name"),
            } as const,
          ]
        : []),
      ...(urls.length > 0
        ? [
            {
              kind: "item",
              id: "copy-pr",
              label:
                urls.length === 1
                  ? m.session_list_copy_pull_request_link({}, { locale })
                  : m.session_list_copy_pull_request_links({}, { locale }),
              icon: Link2,
              ...(urls.length > 1 ? { hint: String(urls.length) } : {}),
              testId: testIdOf(input, "copy-pr"),
              onSelect: () =>
                onCopy(
                  urls.join("\n"),
                  urls.length === 1 ? "Pull request link" : "Pull request links"
                ),
            } as const,
          ]
        : []),
    ],
  };
}

/**
 * New from this ▸ — Continue, Fork and New session with same setup, on live user sessions whose
 * host can derive them. Same setup copies only the setup, so it sits apart from the two that carry
 * the conversation.
 */
function deriveNode(input: SessionMenuInput, locale: Locale): MenuTreeNode {
  const { session, onContinue, onFork, onSameSetup } = input;
  const offered = isUserControllableSession(session) && session.archived_at === null;
  return {
    kind: "sub",
    id: "derive",
    label: m.session_list_new_from_this({}, { locale }),
    icon: CopyPlus,
    disabled: sessionRowBusy(input.actions, session),
    testId: testIdOf(input, "derive"),
    children: offered
      ? [
          ...(onContinue
            ? [verbNode(input, "continue", () => onContinue(session), undefined, locale)]
            : []),
          ...(onFork ? [verbNode(input, "fork", () => onFork(session), undefined, locale)] : []),
          ...(onSameSetup
            ? [
                separator("derive-setup"),
                verbNode(input, "same-setup", () => onSameSetup(session), undefined, locale),
              ]
            : []),
        ]
      : [],
  };
}

/** Move ▸ — where the session lives: folder, thread, profile and manual order. */
function moveNode(input: SessionMenuInput, locale: Locale): MenuTreeNode {
  const { session, actions, layout } = input;
  const busy = sessionRowBusy(actions, session);
  const { onMakeTopLevel } = actions;
  const { onMoveUnder } = input;
  const live = isUserControllableSession(session) && session.archived_at === null;
  const targets = (input.profileTargets ?? []).filter(target => target.id !== session.profile_id);
  const { onMoveToProfile, onMoveToComputer } = input;
  const profile = sessionRowAction("move-to-profile", session, locale);
  return {
    kind: "sub",
    id: "move",
    label: m.session_list_move({}, { locale }),
    icon: FolderInput,
    disabled: busy,
    testId: testIdOf(input, "move"),
    children: [
      // The host hands a layout only to a row that owns its placement (a list root, a card's
      // own read), so its presence is the gate: a row whose parent is off the page still files.
      ...(layout ? sessionMenuFolderNodes(input, layout, locale) : []),
      separator("move-thread"),
      // The picker says why a continued, forked or nested session cannot move, and offers Make
      // top-level where that applies, so the menu does not filter the session's parents.
      ...(onMoveUnder && live && !isSubagentSession(session)
        ? [verbNode(input, "move-under", () => onMoveUnder(session), undefined, locale)]
        : []),
      ...(onMakeTopLevel &&
      sessionBatchAction("make-top-level", undefined, locale).eligible(session)
        ? [verbNode(input, "make-top-level", () => onMakeTopLevel(session), undefined, locale)]
        : []),
      ...(onMakeTopLevel && sessionCanTakeOver(session)
        ? [verbNode(input, "take-over", () => onMakeTopLevel(session), undefined, locale)]
        : []),
      separator("move-profile"),
      ...(onMoveToProfile && live && isTopLevel(session) && targets.length > 0
        ? [
            {
              kind: "sub",
              id: "move-to-profile",
              label: profile.label,
              icon: profile.icon,
              testId: testIdOf(input, "move-to-profile"),
              children: targets.map<MenuTreeNode>(target => ({
                kind: "item",
                id: `profile-${target.id}`,
                label: target.name,
                testId: `${testIdOf(input, "move-to-profile")}-${target.id}`,
                onSelect: () => onMoveToProfile(session, target),
              })),
            } as const,
          ]
        : []),
      ...(onMoveToComputer && sessionCanMoveToComputer(session)
        ? [verbNode(input, "move-to-computer", () => onMoveToComputer(session), undefined, locale)]
        : []),
      separator("move-order"),
      ...(layout ? sessionMenuOrderNodes(input, layout, locale) : []),
    ],
  };
}

/** Stop, Move to Later or Back from Later, and Archive or Unarchive, gated on the session's state. */
function lifecycleNodes(input: SessionMenuInput, locale: Locale): MenuTreeNode[] {
  const { session, actions } = input;
  const archived = session.archived_at !== null;
  const subagent = isSubagentSession(session);
  const live = session.state === "active" || session.state === "starting";
  const { onMoveToLater, onBackFromLater } = actions;
  const nodes: MenuTreeNode[] = [];
  if (!archived && live)
    nodes.push(verbNode(input, "stop", () => actions.onStop(session), undefined, locale));
  // A subagent follows its parent and an archived session has left the flow: no Later verb.
  if (!subagent && !archived) {
    if (sessionIsInLater(session)) {
      if (onBackFromLater) {
        nodes.push(
          verbNode(input, "back-from-later", () => onBackFromLater(session), undefined, locale)
        );
      }
    } else if (onMoveToLater) {
      nodes.push(verbNode(input, "later", () => onMoveToLater(session), undefined, locale));
    }
  }
  // A subagent session archives on its own once settled; a working one archives with its parent.
  // Its archived parent must unarchive first, so the subagent session does not offer it.
  if (archived) {
    if (!subagent || !input.parentArchived)
      nodes.push(
        verbNode(input, "unarchive", () => actions.onUnarchive(session), undefined, locale)
      );
  } else if (!subagent || isSettledSubagentSession(session))
    nodes.push(verbNode(input, "archive", () => actions.onArchive(session), undefined, locale));
  return nodes;
}

/**
 * Pin to top or Unpin. A subagent follows its parent and is never its own row, so it has neither;
 * Unpin stays on an archived or parked session, whose pin waits for its return.
 */
function pinNodes(input: SessionMenuInput, locale: Locale): MenuTreeNode[] {
  const { session, actions } = input;
  const { onPin, onUnpin } = actions;
  if (isSubagentSession(session)) return [];
  if (session.pinned_at)
    return onUnpin ? [verbNode(input, "unpin", () => onUnpin(session), undefined, locale)] : [];
  return onPin && session.archived_at === null && !sessionIsInLater(session)
    ? [verbNode(input, "pin", () => onPin(session), undefined, locale)]
    : [];
}

/**
 * A moved copy keeps its read verbs, Open on target, Fork and Delete.
 * Verbs the moved copy cannot take (Continue, Move, Unarchive) stay absent, never disabled.
 */
function movedMenuTree(
  input: SessionMenuInput,
  moved: SessionMenuMoved,
  locale: Locale
): MenuTreeNode[] {
  const { session, actions, onFork } = input;
  const reason = m.session_list_this_session_moved_to_target_name(
    {
      target_name: moved.targetName,
    },
    { locale }
  );
  return tidyMenuTree([
    {
      kind: "item",
      id: "moved-reason",
      label: reason,
      icon: ArrowRight,
      disabled: true,
      closeOnClick: false,
      testId: testIdOf(input, "moved-reason"),
    },
    ...(moved.onOpen
      ? [
          {
            kind: "item",
            id: "moved-open",
            label: m.session_list_open_on_target_name(
              { target_name: moved.targetName },
              { locale }
            ),
            testId: testIdOf(input, "moved-open"),
            onSelect: moved.onOpen,
          } as const,
        ]
      : []),
    separator("moved-read"),
    verbNode(input, "rename", () => actions.onRename(session), undefined, locale),
    copyNode(input, locale),
    ...(onFork ? [verbNode(input, "fork", () => onFork(session), undefined, locale)] : []),
    separator("danger"),
    verbNode(input, "delete", () => actions.onDelete(session), { destructive: true }, locale),
  ]);
}

/** One session's menu: the same tree on a list row and a board card, `…` or right-click. */
export function sessionMenuTree(
  input: SessionMenuInput,
  locale: Locale = getLocale()
): MenuTreeNode[] {
  if (input.moved) return movedMenuTree(input, input.moved, locale);
  if (isAlwaysOnSession(input.session) || input.alwaysOn) {
    return alwaysOnSessionMenuTree(
      input,
      {
        testIdOf: id => testIdOf(input, id),
        labelsNode: () =>
          input.onLabels
            ? [verbNode(input, "labels", () => input.onLabels!(input.session), undefined, locale)]
            : [],
        pinNodes: () => pinNodes(input, locale),
        clearNode: () =>
          input.clear
            ? [
                verbNode(
                  input,
                  "clear",
                  input.clear.request,
                  {
                    disabled: sessionRowBusy(input.actions, input.session) || !input.clear.canClear,
                  },
                  locale
                ),
              ]
            : [],
      },
      locale
    );
  }
  const { session, actions, clear, linkedWork } = input;
  const user = isUserControllableSession(session);
  const { onMarkSeen } = actions;
  const linked = linkedWork
    ? sessionLinkedWorkNode(
        linkedWork,
        {
          disabled: sessionRowBusy(actions, session),
          onCopy: input.onCopy,
          testId: id => testIdOf(input, id),
        },
        locale
      )
    : null;
  return tidyMenuTree([
    // A subagent renames too: its roster title follows the child session's name.
    ...(user || isSubagentSession(session)
      ? [verbNode(input, "rename", () => actions.onRename(session), undefined, locale)]
      : []),
    copyNode(input, locale),
    deriveNode(input, locale),
    ...(linked ? [linked] : []),
    separator("organize"),
    ...(input.onLabels && isSessionLabelOwner(session)
      ? [verbNode(input, "labels", () => input.onLabels!(session), undefined, locale)]
      : []),
    ...pinNodes(input, locale),
    moveNode(input, locale),
    ...(onMarkSeen && sessionBatchAction("mark-seen", undefined, locale).eligible(session)
      ? [verbNode(input, "mark-seen", () => onMarkSeen(session), undefined, locale)]
      : []),
    separator("lifecycle"),
    ...lifecycleNodes(input, locale),
    separator("danger"),
    ...(user && clear
      ? [
          verbNode(
            input,
            "clear",
            clear.request,
            {
              disabled: sessionRowBusy(actions, session) || !clear.canClear,
            },
            locale
          ),
        ]
      : []),
    verbNode(input, "delete", () => actions.onDelete(session), { destructive: true }, locale),
  ]);
}
