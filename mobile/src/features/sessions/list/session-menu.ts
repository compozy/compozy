import * as list from "@compozy/i18n/messages/session_list";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import type { SessionSummary } from "@/data/sessions";

import { listParentId } from "./session-threads";

/**
 * Each verb of a session. To add one, extend this union and `sessionMenu`, then give it an icon in
 * `session-action-icons.ts` and a call in `use-session-actions.ts`.
 */
export type SessionAction =
  | "open"
  | "mark-seen"
  | "mark-family-seen"
  | "rename"
  | "labels"
  | "pin"
  | "unpin"
  | "fork"
  | "copy-title"
  | "copy-branch"
  | "share-pull-request"
  | "later"
  | "resume"
  | "archive"
  | "unarchive"
  | "stop"
  | "delete";

export interface SessionMenuItem {
  action: SessionAction;
  label: string;
  destructive?: boolean;
}

/** The session continues on another computer, so this copy only shows its history. */
function isSealed({ computer_move: move }: SessionSummary): boolean {
  return move?.role === "source" && (move.phase === "committed" || move.phase === "moved");
}

/** The verbs that change the session, by the rules of the desktop menu. */
function changesOf(session: SessionSummary): ReadonlySet<SessionAction> {
  // Lifecycle actions on the phone are confined to the default profile.
  if (session.profile_name && session.profile_name !== "default") return new Set();
  const { lineage, state } = session;
  const user = (session.type ?? "user") === "user";
  const subagent = lineage?.spawn_role === "subagent";
  const archived = Boolean(session.archived_at);
  const parked = session.later != null;
  const verbs = new Set<SessionAction>();
  const allow = (action: SessionAction, when: boolean) => {
    if (when) verbs.add(action);
  };

  if (isSealed(session)) return new Set(["rename", "fork", "delete"]);
  allow(
    "mark-seen",
    session.attention_dismissible === true || session.attention_acknowledgeable === true
  );
  allow(
    "mark-family-seen",
    // The computer refuses the mark of an archived family.
    !archived &&
      Boolean(
        session.children?.needs_you ||
        session.annotated?.needs_you ||
        session.subagent_summary?.unseen
      )
  );
  // Only a top-level session has labels.
  allow("labels", listParentId(session) === null);
  allow("pin", !subagent && !session.pinned_at && !archived && !parked);
  allow("unpin", !subagent && Boolean(session.pinned_at));
  // The agent owns the life of its always-on session.
  if (session.instance_summary) return verbs;

  allow("rename", user || subagent);
  allow("fork", user && !archived);
  // A subagent follows its parent. It leaves the list alone only after its work ends.
  allow("later", !subagent && !archived && !parked);
  allow("resume", !subagent && !archived && parked);
  allow("archive", !archived && (!subagent || (state !== "starting" && !session.turn_running)));
  allow("unarchive", archived);
  allow("stop", !archived && (state === "active" || state === "starting"));
  allow("delete", true);
  return verbs;
}

/**
 * The one menu of a session, in groups. The long press, the swipe actions, the screen reader
 * actions, the header of an open session, and its details read it. A verb that the session cannot
 * take now is absent. `live` is false while the computer does not answer.
 */
export function sessionMenu(
  session: SessionSummary,
  live: boolean,
  locale: Locale
): SessionMenuItem[][] {
  const changes = live ? changesOf(session) : new Set<SessionAction>();
  const change = (action: SessionAction, label: string, destructive?: boolean) =>
    changes.has(action) && { action, label, ...(destructive ? { destructive } : {}) };
  const groups: (SessionMenuItem | false)[][] = [
    [
      { action: "open", label: m.mobile_list_open_session({}, { locale }) },
      change("mark-seen", m.mobile_list_mark_as_seen({}, { locale })),
      change("mark-family-seen", list.session_list_mark_all_seen({}, { locale })),
    ],
    [
      change("rename", m.mobile_list_rename_session({}, { locale })),
      change("labels", m.mobile_list_labels({}, { locale })),
      change("pin", m.mobile_list_pin_to_top({}, { locale })),
      change("unpin", m.mobile_list_unpin({}, { locale })),
      change("fork", m.mobile_list_fork_session({}, { locale })),
    ],
    [
      { action: "copy-title", label: m.mobile_list_copy_title({}, { locale }) },
      Boolean(session.branch?.trim()) && {
        action: "copy-branch",
        label: m.mobile_list_copy_branch_name({}, { locale }),
      },
      Boolean(session.pull_request?.url) && {
        action: "share-pull-request",
        label: m.mobile_list_share_pull_request_link({}, { locale }),
      },
    ],
    [
      change("later", m.mobile_list_move_to_later_menu({}, { locale })),
      change("resume", m.mobile_list_back_from_later({}, { locale })),
      change(
        "archive",
        session.state === "stopped"
          ? m.mobile_list_archive_session({}, { locale })
          : m.mobile_list_stop_and_archive_session({}, { locale })
      ),
      change("unarchive", m.mobile_list_unarchive_session({}, { locale })),
    ],
    [
      change("stop", m.mobile_list_stop_session({}, { locale }), true),
      change("delete", m.mobile_list_delete_session({}, { locale }), true),
    ],
  ];
  return groups
    .map(group => group.filter(item => item !== false))
    .filter(group => group.length > 0);
}

export interface SessionSwipes {
  /** Swipe right. */
  leading: SessionMenuItem[];
  /** Swipe left. */
  trailing: SessionMenuItem[];
}

const LEADING: readonly SessionAction[] = ["mark-seen", "pin", "unpin"];
const TRAILING: readonly SessionAction[] = ["stop", "archive"];

/** The verbs that a swipe offers, when the menu has them. */
export function sessionSwipes(menu: readonly SessionMenuItem[][]): SessionSwipes {
  const items = menu.flat();
  const pick = (actions: readonly SessionAction[]) =>
    actions.flatMap(action => items.find(item => item.action === action) ?? []);
  return { leading: pick(LEADING), trailing: pick(TRAILING) };
}
