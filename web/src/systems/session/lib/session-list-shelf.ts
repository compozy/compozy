import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import { createStore } from "@xstate/store";

import type { SessionListFilters } from "../types";

/**
 * What a session list shows right now: the active catalog, the archive, the
 * sessions parked in Later, or only the pinned sessions. One value, so the views
 * are mutually exclusive by construction.
 */
export type SessionListShelf = "active" | "archive" | "later" | "pinned";

/**
 * The catalog population a shelf reads; the daemon hides parked and archived rows by default.
 * Always-on main sessions participate inline in Active, Pinned, and Archive; the daemon rejects
 * parking active always-on mains in Later (`US-001` / `US-002`).
 * `showAutomation` is the window's "Show automation runs" (#1355).
 */
export function sessionListShelfFilters(
  shelf: SessionListShelf,
  showAutomation = false
): Pick<SessionListFilters, "archive" | "exclude_automation" | "exclude_instance_main" | "later"> {
  if (shelf === "archive") return { archive: "only" };
  if (shelf === "later") return { later: "only" };
  // The Pinned shelf reads the active population: an archived or parked pin is not listed (#2136).
  // Automation runs live in their Automations run view and in search unless the window asks.
  return showAutomation ? {} : { exclude_automation: true };
}

/**
 * What a text adds to the shelf's population. The active list then also finds archived sessions
 * and sessions in Later, in their own groups. A search on a shelf stays on that shelf.
 */
export function sessionListSearchPopulation(
  shelf: SessionListShelf,
  search: string | undefined
): Pick<SessionListFilters, "archive" | "later"> {
  return shelf === "active" && search?.trim() ? { archive: "include", later: "include" } : {};
}

/** The window's worktree narrows the list only while no text searches the whole scope. */
export function sessionListWorktree(
  worktreeId: string | undefined,
  search: string | undefined
): string | undefined {
  return search?.trim() ? undefined : worktreeId;
}

/** A search on the Archived or the Later shelf can go on to every session. */
export function sessionListSearchesShelf(shelf: SessionListShelf, search: string): boolean {
  return (shelf === "archive" || shelf === "later") && search.trim() !== "";
}

/** The Pinned shelf shows the Pinned read alone: the groups and rows below it are not read (#2136). */
export function sessionListShelfReadsRows(enabled: boolean, shelf: SessionListShelf): boolean {
  return enabled && shelf !== "pinned";
}

/** The noun an empty shelf names: "No sessions in Later yet." */
export function sessionListShelfNoun(shelf: SessionListShelf, locale: Locale): string {
  if (shelf === "archive") return m.session_list_archived_sessions({}, { locale });
  if (shelf === "later") return m.session_list_sessions_in_later({}, { locale });
  if (shelf === "pinned") return m.session_list_pinned_sessions({}, { locale });
  return m.session_list_sessions({}, { locale });
}

/** What a search with no result says: it names the text, and the shelf when the search stays on it. */
export function sessionListNoMatchMessage(
  shelf: SessionListShelf,
  search: string,
  locale: Locale
): string {
  const query = search.trim();
  if (shelf === "archive") return m.session_list_no_archived_sessions_match({ query }, { locale });
  if (shelf === "later") return m.session_list_no_later_sessions_match({ query }, { locale });
  return m.session_list_no_sessions_match({ query }, { locale });
}

/**
 * Each window's shelf, keyed by window scope. Selecting a session remounts the window's content,
 * so a shelf held in component state fell back to the active list on every open (#1706). It lives
 * here, apart from the persisted rail state: the archive and Later stay ways of looking at the list
 * right now, so a reload, and a window that never chose, start from the active list.
 */
export const sessionListShelfStore = createStore({
  context: { byScope: {} as Record<string, SessionListShelf> },
  on: {
    shelfChanged: (context, event: { scopeId: string; shelf: SessionListShelf }) => {
      if ((context.byScope[event.scopeId] ?? "active") === event.shelf) return context;
      return { byScope: { ...context.byScope, [event.scopeId]: event.shelf } };
    },
    /** Closed windows, as `pruneSessionSidebarScopes` resolves them for one partition. */
    scopesReleased: (context, event: { scopeIds: readonly string[] }) => {
      if (!event.scopeIds.some(scopeId => Object.hasOwn(context.byScope, scopeId))) return context;
      const byScope = { ...context.byScope };
      for (const scopeId of event.scopeIds) delete byScope[scopeId];
      return { byScope };
    },
  },
});
