import type { OsAppId, OsWindow } from "./os-types";

/**
 * Window IDs are opaque and generated (ADR-010): nothing derives identity from
 * them any more. Launch surfaces resolve windows semantically by
 * `(app, instanceKey)` instead, ordered by the client's own focus history.
 */
export interface WindowInstanceQuery {
  app: OsAppId;
  /** Session windows dedup on their session id; plain apps pass nothing. */
  instanceKey?: string | null;
  /** The instance to prefer to the most recent one, while it matches the query. */
  windowId?: string;
}

/** Matches the daemon's `w-<26 hex>` generator so client and agent opens are indistinguishable. */
export function randomOsWindowId(): string {
  const bytes = new Uint8Array(13);
  globalThis.crypto.getRandomValues(bytes);
  return `w-${Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("")}`;
}

function matchesQuery(win: OsWindow, query: WindowInstanceQuery): boolean {
  if (win.app !== query.app) return false;
  // A query without an instance key means "any instance of this app" — the
  // dock/palette launch semantics. With one it is an exact identity match.
  const wanted = query.instanceKey ?? null;
  return wanted === null || win.instanceKey === wanted;
}

/**
 * Every live instance of the query, in a stable order. Window IDs arrive sorted
 * from the daemon's map serialization, so this order survives focus changes —
 * which is what a repeatable "cycle through instances" gesture needs.
 */
function windowInstancesFor(
  windows: Readonly<Record<string, OsWindow>>,
  query: WindowInstanceQuery
): OsWindow[] {
  return Object.values(windows)
    .filter(win => matchesQuery(win, query))
    .sort((left, right) => left.id.localeCompare(right.id));
}

/**
 * Most-recently-focused instance first. `focusOrder` is newest-first, so its
 * index doubles as recency; unvisited windows keep the stable tail order.
 */
export function mruWindowInstance(
  windows: Readonly<Record<string, OsWindow>>,
  focusOrder: readonly string[],
  query: WindowInstanceQuery
): OsWindow | null {
  const preferred = query.windowId === undefined ? undefined : windows[query.windowId];
  if (preferred && matchesQuery(preferred, query)) return preferred;
  for (const id of focusOrder) {
    const win = windows[id];
    if (win && matchesQuery(win, query)) return win;
  }
  // Unvisited instances follow the same ID order as cycling, even with stale focus entries.
  let first: OsWindow | null = null;
  for (const win of Object.values(windows)) {
    if (matchesQuery(win, query) && (!first || win.id.localeCompare(first.id) < 0)) first = win;
  }
  return first;
}

/**
 * Launch-surface activation target: the MRU instance the first time, then the
 * next one in stable order on every repeat while that instance stays focused
 * (ADR-002 dock cycling).
 */
export function activationTarget(
  windows: Readonly<Record<string, OsWindow>>,
  focusOrder: readonly string[],
  focusedId: string | null,
  query: WindowInstanceQuery
): OsWindow | null {
  const focused = focusedId === null ? undefined : windows[focusedId];
  if (!focused || !matchesQuery(focused, query))
    return mruWindowInstance(windows, focusOrder, query);
  const instances = windowInstancesFor(windows, query);
  const focusedIndex = instances.indexOf(focused);
  return instances[(focusedIndex + 1) % instances.length] ?? null;
}

/** Dock aggregation (ADR-010 §3): an app lights while any instance is live. */
export type OsAppRunState = "closed" | "open" | "focused";

// The dock and its menus read the same immutable window projection. Focus
// can change independently, so only membership belongs to the projection.
const openApps = new WeakMap<Readonly<Record<string, OsWindow>>, ReadonlySet<OsAppId>>();

export function hasWindowForApp(
  windows: Readonly<Record<string, OsWindow>>,
  app: OsAppId
): boolean {
  let apps = openApps.get(windows);
  if (!apps) {
    apps = new Set(Object.values(windows).map(win => win.app));
    openApps.set(windows, apps);
  }
  return apps.has(app);
}

export function appRunState(
  windows: Readonly<Record<string, OsWindow>>,
  focusedId: string | null,
  app: OsAppId
): OsAppRunState {
  if (focusedId !== null && windows[focusedId]?.app === app) return "focused";
  return hasWindowForApp(windows, app) ? "open" : "closed";
}
