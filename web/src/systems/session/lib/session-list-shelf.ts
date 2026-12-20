import { type Locale, getLocale } from "@compozy/i18n";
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

/** The Pinned shelf shows the Pinned read alone: the groups and rows below it are not read (#2136). */
export function sessionListShelfReadsRows(enabled: boolean, shelf: SessionListShelf): boolean {
  return enabled && shelf !== "pinned";
}

/** The noun an empty shelf names: "No sessions in Later yet." */
export function sessionListShelfNoun(
  shelf: SessionListShelf,
  locale: Locale = getLocale()
): string {
  if (shelf === "archive") return m.session_list_archived_sessions({}, { locale });
  if (shelf === "later") return m.session_list_sessions_in_later({}, { locale });
  if (shelf === "pinned") return m.session_list_pinned_sessions({}, { locale });
  return m.session_list_sessions({}, { locale });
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
