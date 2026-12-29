import {
  sessionTerminalTitle,
  terminalFolderName,
  terminalSessionOwner,
  type SessionTerminal,
  type SessionTerminalState,
  type TerminalInfo,
} from "@/systems/terminal";
import type { Locale } from "@compozy/i18n";

import type { OsWindow } from "./os-types";
import { sessionWindowLookupKey } from "./session-window-identity";
import { terminalLauncherAttachValue } from "./terminal-launcher-model";

/** The part of the launcher that lists a terminal. An exited one has none. */
export type TerminalLauncherPlace = Exclude<SessionTerminalState, "exited">;

/** The place of each terminal, in list order. */
export type TerminalLauncherPlaces = ReadonlyMap<string, TerminalLauncherPlace>;

/** The cmdk value of the row that unfolds the idle terminals. */
export const TERMINAL_LAUNCHER_IDLE_VALUE = "idle";

export interface TerminalLauncherSessionGroup {
  /** The topmost session that owns the terminals. Null for terminals without a session. */
  sessionId: string | null;
  /** The project of the first terminal. Empty for User. */
  workspaceId: string;
  rows: SessionTerminal[];
}

export interface TerminalLauncherSections {
  input: SessionTerminal[];
  running: TerminalLauncherSessionGroup[];
  idle: SessionTerminal[];
}

/**
 * Where each live terminal is listed. `held` keeps the places that the pointer found, so a row
 * does not move under it: new terminals follow the held ones. `selected` is the row that the
 * operator chose while the idle terminals are folded: it stays in the list when its program ends.
 */
export function terminalLauncherPlaces(
  rows: readonly SessionTerminal[],
  held: TerminalLauncherPlaces | null,
  selected: string | null
): TerminalLauncherPlaces {
  const live = new Map<string, TerminalLauncherPlace>();
  for (const { terminal, state } of rows) {
    if (state === "exited") continue;
    const kept = state === "idle" && terminalLauncherAttachValue(terminal.id) === selected;
    live.set(terminal.id, kept ? "running" : state);
  }
  if (held === null) return live;
  const places = new Map<string, TerminalLauncherPlace>();
  for (const [id, place] of held) {
    if (live.has(id)) places.set(id, place);
  }
  for (const [id, place] of live) {
    if (!places.has(id)) places.set(id, place);
  }
  return places;
}

/** The rows of each part. Sessions keep the order of their first row, and "No session" is last. */
export function terminalLauncherSections(
  rows: readonly SessionTerminal[],
  places: TerminalLauncherPlaces,
  matches: (row: SessionTerminal) => boolean
): TerminalLauncherSections {
  const byId = new Map(rows.map(row => [row.terminal.id, row]));
  const input: SessionTerminal[] = [];
  const idle: SessionTerminal[] = [];
  const sessions = new Map<string, TerminalLauncherSessionGroup>();
  const unowned: SessionTerminal[] = [];
  for (const [id, place] of places) {
    const row = byId.get(id);
    if (!row || !matches(row)) continue;
    switch (place) {
      case "input":
        input.push(row);
        break;
      case "running": {
        const sessionId = terminalSessionOwner(row.terminal)?.home_session_id;
        if (!sessionId) {
          unowned.push(row);
          break;
        }
        const group = sessions.get(sessionId);
        if (group) group.rows.push(row);
        else
          sessions.set(sessionId, {
            sessionId,
            workspaceId: row.terminal.workspace_id,
            rows: [row],
          });
        break;
      }
      case "idle":
        idle.push(row);
        break;
    }
  }
  const running = [...sessions.values()];
  if (unowned.length > 0) running.push({ sessionId: null, workspaceId: "", rows: unowned });
  return { input, running, idle };
}

/** What a search reads in a terminal, beyond its session, project and owner. */
export function terminalLauncherSearchNames(terminal: TerminalInfo, locale: Locale): string[] {
  const folder = terminalFolderName(terminal);
  return [
    sessionTerminalTitle(terminal, locale),
    terminal.title,
    ...(folder === undefined ? [] : [folder]),
  ];
}

/** The window on screen that shows the session of a terminal: its own session, else the topmost. */
export function terminalSessionWindow(
  terminal: TerminalInfo,
  {
    windows,
    activeDesktopId,
  }: { windows: Readonly<Record<string, OsWindow>>; activeDesktopId: string | null }
): OsWindow | undefined {
  const owner = terminalSessionOwner(terminal);
  if (!owner) return undefined;
  const sessions = Object.values(windows).filter(
    window => window.app === "session" && window.shown && window.desktopId === activeDesktopId
  );
  return (
    sessions.find(window => sessionWindowLookupKey(window) === owner.session_id) ??
    sessions.find(window => sessionWindowLookupKey(window) === owner.home_session_id)
  );
}
