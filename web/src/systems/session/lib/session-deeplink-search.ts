import type { SearchSchemaInput } from "@tanstack/react-router";

export const SESSION_WORKSPACE_SWITCH_STATES = ["confirm", "declined"] as const;
export type SessionWorkspaceSwitchState = (typeof SESSION_WORKSPACE_SWITCH_STATES)[number];

/**
 * The window route's search key that opens its session in the board drawer (#1052). Only a
 * window on its Kanban view reads it; List shows the same session full size either way.
 */
export const SESSION_BOARD_DRAWER_SEARCH_KEY = "drawer";
export const SESSION_BOARD_DRAWER_OPEN = "open";

/** Whether a session route asks its board to show the session in the drawer. */
export function sessionBoardDrawerOpen(search: Record<string, unknown> | undefined): boolean {
  return search?.[SESSION_BOARD_DRAWER_SEARCH_KEY] === SESSION_BOARD_DRAWER_OPEN;
}

/** The one-time route keys: the words to find in the session, and the message to open at. */
interface SessionFindSearch {
  find?: unknown;
  at?: unknown;
  turn?: unknown;
}

/** Where a search result opens its session: Find gets the words, the conversation the message. */
export interface SessionFindTarget {
  readonly text: string;
  readonly turnId?: string;
  /** Start sequence of the message. `null` opens Find and leaves the reader in place. */
  readonly sequence: number | null;
}

function routeText(value: unknown): string {
  // The router reads a search of digits as a number.
  return typeof value === "string" || typeof value === "number" ? String(value).trim() : "";
}

function routeSequence(value: unknown): number | null {
  const text = routeText(value);
  const sequence = /^\d+$/.test(text) ? Number(text) : 0;
  return Number.isSafeInteger(sequence) && sequence > 0 ? sequence : null;
}

/**
 * Takes the one-time keys out of a route search. `null` when the search has none of them. The
 * caller navigates to `rest`, so a reload, a shared URL or a saved window never searches again.
 */
export function takeSessionFindTarget<T extends object>(
  search: T | undefined
): { target: SessionFindTarget | null; rest: Omit<T, keyof SessionFindSearch> } | null;
export function takeSessionFindTarget(
  search: object | undefined
): { target: SessionFindTarget | null; rest: object } | null {
  if (search === undefined) return null;
  const { find, at, turn, ...rest }: SessionFindSearch = search;
  if (find === undefined && at === undefined && turn === undefined) return null;
  const turnId = routeText(turn);
  if (turnId) return { target: { text: "", sequence: null, turnId }, rest };
  const text = routeText(find);
  return { target: text === "" ? null : { text, sequence: routeSequence(at) }, rest };
}

/**
 * Routed state for the cross-workspace deep-link confirmation: the URL owns whether the
 * confirmation is open (`confirm`) or was declined (`declined`), and nothing else. The owning
 * workspace id and name are never read from the URL — they come from the owner projection the
 * loader resolved — so a hand-written search value cannot manufacture a confirmation payload.
 */
export interface SessionDeepLinkSearch {
  workspaceSwitch?: SessionWorkspaceSwitchState;
  /**
   * The window's data binding (`"<id>"` or `"@user"`), set by open-in-place under
   * All projects. It only says which scope the window reads; ownership is still
   * proven by the loader, never taken from the URL.
   */
  workspace?: string;
  /** Remote computer id when the session lives on a linked remote computer (Remote Computers S7). */
  computer?: string;
  /** `open`: the window's board shows this session in its drawer. */
  drawer?: typeof SESSION_BOARD_DRAWER_OPEN;
  /** The words to find, read one time (`takeSessionFindTarget`). */
  find?: string;
  /** The message to open at, read one time with `find`. */
  at?: number;
  /** Resolve the original operator message after the workspace access check. */
  turn?: string;
}

export function validateSessionDeepLinkSearch(
  search: Record<string, unknown>
): SessionDeepLinkSearch;
export function validateSessionDeepLinkSearch(
  search: SessionDeepLinkSearch & SearchSchemaInput
): SessionDeepLinkSearch;
export function validateSessionDeepLinkSearch(
  search: Record<string, unknown> | SessionDeepLinkSearch
): SessionDeepLinkSearch {
  const workspaceSwitch = search.workspaceSwitch;
  const workspace = typeof search.workspace === "string" ? search.workspace.trim() : "";
  const computer = typeof search.computer === "string" ? search.computer.trim() : "";
  const find = routeText(search.find);
  const at = routeSequence(search.at);
  const turn = routeText(search.turn);
  return {
    ...(typeof workspaceSwitch === "string" &&
    (SESSION_WORKSPACE_SWITCH_STATES as readonly string[]).includes(workspaceSwitch)
      ? { workspaceSwitch: workspaceSwitch as SessionWorkspaceSwitchState }
      : {}),
    ...(workspace !== "" ? { workspace } : {}),
    ...(computer !== "" && computer !== "local" ? { computer } : {}),
    ...(sessionBoardDrawerOpen(search as Record<string, unknown>)
      ? { drawer: SESSION_BOARD_DRAWER_OPEN }
      : {}),
    ...(find !== "" ? { find } : {}),
    ...(turn ? { turn } : {}),
    ...(at !== null ? { at } : {}),
  };
}
