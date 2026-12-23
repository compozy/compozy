import type { FileViewerTarget, ViewerFindSeed } from "./file-viewer-target";

/** Open file tabs kept for one root. The oldest one leaves when another file opens. */
export const FILES_TAB_LIMIT = 20;
/** Steps that Back can take in one root. */
const FILES_HISTORY_STEPS = 50;
/** Roots that keep their tabs. The root that was used least recently is forgotten first. */
const FILES_ROOT_LIMIT = 20;

/** Where a project's Files window left off: its root and the open file. */
export interface FilesAppPlace {
  /** `null` is the project checkout. */
  worktreeId: string | null;
  path: string | null;
}

/** A file, and where in the file the operator was. */
export interface FilesLocation {
  path: string;
  line?: number;
  column?: number;
  scrollTop?: number;
}

export interface FilesTab extends FilesLocation {
  /** False for the one preview tab, which the next opened file replaces. */
  kept: boolean;
}

/** One step of the history. `nonce` names the view that showed it, so a late scroll finds it. */
interface FilesVisit extends FilesLocation {
  nonce: number;
  /** The view of this same place that this one took over. Its last scroll can arrive later. */
  replaced?: number;
}

export interface FilesRootTabs {
  tabs: readonly FilesTab[];
  /** Lives in memory only. */
  history: readonly FilesVisit[];
  index: number;
}

/** The whole state of one Files window: its root, what the viewer shows, and each root's tabs. */
export interface FilesPlaceState {
  worktreeId: string | null;
  view: FileViewerTarget | null;
  /** The scroll offset that `view` starts from. */
  restoreTop?: number;
  /** Grows with each view, so a view is never mistaken for an older one of the same path. */
  nonce: number;
  /** By worktree id, and `""` for the project checkout. The root used last is the last key. */
  roots: Readonly<Record<string, FilesRootTabs>>;
}

/**
 * What storage holds. The first releases wrote `worktreeId` and `path` alone, and both keep their
 * meaning, so an older client still finds its place in a newer record.
 */
export interface FilesSavedPlace extends FilesAppPlace {
  roots?: Record<string, { tabs: readonly FilesTab[] }>;
}

export interface OpenFileRequest {
  path: string;
  line?: number;
  column?: number;
  find?: ViewerFindSeed;
  /** Opens a tab that stays, instead of the preview tab. */
  keep?: boolean;
}

const NO_TABS: FilesRootTabs = { tabs: [], history: [], index: -1 };

function rootTabs(state: FilesPlaceState): FilesRootTabs {
  const key = state.worktreeId ?? "";
  // A stored id can be the name of an inherited property, such as `constructor`.
  return (Object.hasOwn(state.roots, key) ? state.roots[key] : undefined) ?? NO_TABS;
}

/** Copies only the fields that have a value, so equal locations stay equal. */
function location({ path, line, column, scrollTop }: FilesLocation): FilesLocation {
  return {
    path,
    ...(line !== undefined ? { line } : {}),
    ...(column !== undefined ? { column } : {}),
    ...(scrollTop !== undefined ? { scrollTop } : {}),
  };
}

function withRoot(state: FilesPlaceState, root: FilesRootTabs): FilesPlaceState {
  const key = state.worktreeId ?? "";
  const { [key]: _previous, ...others } = state.roots;
  const entries = Object.entries(others).slice(-(FILES_ROOT_LIMIT - 1));
  return { ...state, roots: { ...Object.fromEntries(entries), [key]: root } };
}

/** The tab of the file on screen. A folder or a path outside the root belongs to no tab. */
export function activePath(state: FilesPlaceState): string | null {
  return state.view?.kind === "file" ? state.view.path : null;
}

export function openTabs(state: FilesPlaceState): readonly FilesTab[] {
  return rootTabs(state).tabs;
}

export function filesPlaceOf(state: FilesPlaceState): FilesAppPlace {
  return { worktreeId: state.worktreeId, path: activePath(state) };
}

/**
 * Puts `tab` in the strip: over its own older copy, else over the preview tab, else after the
 * active tab. Past the limit the leftmost tab leaves, but never the active or the new one.
 */
function placeTab(tabs: readonly FilesTab[], tab: FilesTab, active: string | null): FilesTab[] {
  const own = tabs.findIndex(item => item.path === tab.path);
  const replaced = own >= 0 || tab.kept ? own : tabs.findIndex(item => !item.kept);
  const next = [...tabs];
  if (replaced >= 0) next[replaced] = tab;
  else {
    const at = tabs.findIndex(item => item.path === active);
    next.splice(at < 0 ? next.length : at + 1, 0, tab);
  }
  while (next.length > FILES_TAB_LIMIT) {
    next.splice(
      next.findIndex(item => item.path !== tab.path && item.path !== active),
      1
    );
  }
  return next;
}

/** Shows `place` from its tab. `step` moves in the history; without it the visit is a new step. */
function visit(
  state: FilesPlaceState,
  tabs: readonly FilesTab[],
  place: FilesLocation,
  options: { step?: number; find?: ViewerFindSeed } = {}
): FilesPlaceState {
  const root = rootTabs(state);
  const nonce = state.nonce + 1;
  const current = root.history[root.index];
  const same =
    current?.path === place.path && current.line === place.line && current.column === place.column;
  let index = options.step ?? (same ? root.index : undefined);
  const replaced = same && index === root.index ? { replaced: current.nonce } : {};
  const entry: FilesVisit = { ...location(place), nonce, ...replaced };
  let history: readonly FilesVisit[];
  if (index === undefined) {
    history = [...root.history.slice(0, root.index + 1), entry].slice(-FILES_HISTORY_STEPS);
    index = history.length - 1;
  } else {
    history = root.history.map((item, at) => (at === index ? entry : item));
  }
  const { path, line, column, scrollTop } = entry;
  const { restoreTop: _previous, ...rest } = withRoot(state, { tabs, history, index });
  return {
    ...rest,
    nonce,
    view: {
      kind: "file",
      path,
      ...(line !== undefined ? { line } : {}),
      ...(options.find ? { find: options.find } : {}),
      ...(column !== undefined ? { column } : {}),
      nonce,
    },
    ...(scrollTop !== undefined ? { restoreTop: scrollTop } : {}),
  };
}

/** Shows something that is not a file of the root, or nothing. The tabs stay. */
function showOther(state: FilesPlaceState, view: FileViewerTarget | null): FilesPlaceState {
  const { restoreTop: _previous, ...rest } = state;
  if (view === null) return { ...rest, view };
  const nonce = state.nonce + 1;
  return { ...rest, nonce, view: { ...view, nonce } };
}

/**
 * Opens a file. With a line the viewer goes there. Without one, a file that has a tab comes back
 * where the operator left it, as a fresh view: a sensitive file is hidden again.
 */
export function openFile(state: FilesPlaceState, request: OpenFileRequest): FilesPlaceState {
  const { tabs } = rootTabs(state);
  const known = tabs.find(tab => tab.path === request.path);
  const place = location(
    request.line === undefined ? { path: request.path, scrollTop: known?.scrollTop } : request
  );
  const tab: FilesTab = { ...place, kept: request.keep === true || known?.kept === true };
  return visit(state, placeTab(tabs, tab, activePath(state)), place, { find: request.find });
}

/** Turns the preview tab into one that stays. */
export function keepTab(state: FilesPlaceState, path: string): FilesPlaceState {
  const root = rootTabs(state);
  if (!root.tabs.some(tab => tab.path === path && !tab.kept)) return state;
  const tabs = root.tabs.map(tab => (tab.path === path ? { ...tab, kept: true } : tab));
  return withRoot(state, { ...root, tabs });
}

export function selectTab(state: FilesPlaceState, path: string): FilesPlaceState {
  const { tabs } = rootTabs(state);
  const tab = tabs.find(item => item.path === path);
  return tab && activePath(state) !== path ? visit(state, tabs, tab) : state;
}

/** Closes tabs. The tab at the right of a closed active tab shows next, else the one at its left. */
export function closeTabs(state: FilesPlaceState, paths: readonly string[]): FilesPlaceState {
  const root = rootTabs(state);
  const closing = new Set(paths);
  const tabs = root.tabs.filter(tab => !closing.has(tab.path));
  if (tabs.length === root.tabs.length) return state;
  const active = activePath(state);
  if (active === null || !closing.has(active)) return withRoot(state, { ...root, tabs });
  const at = root.tabs.findIndex(tab => tab.path === active);
  const heir =
    root.tabs.slice(at + 1).find(tab => !closing.has(tab.path)) ??
    root.tabs
      .slice(0, Math.max(at, 0))
      .filter(tab => !closing.has(tab.path))
      .at(-1);
  return heir ? visit(state, tabs, heir) : showOther(withRoot(state, { ...root, tabs }), null);
}

/** The history step that Back (-1) or Forward (1) shows, or -1 when there is none. */
function stepIndex(state: FilesPlaceState, delta: -1 | 1): number {
  const { history, index } = rootTabs(state);
  // With no file on screen, Back returns to the file that was there last.
  const target = activePath(state) === null && delta < 0 ? index : index + delta;
  return history[target] ? target : -1;
}

export function canStep(state: FilesPlaceState, delta: -1 | 1): boolean {
  return stepIndex(state, delta) >= 0;
}

/** Back or Forward. A step whose tab was closed returns in the preview tab. */
export function step(state: FilesPlaceState, delta: -1 | 1): FilesPlaceState {
  const root = rootTabs(state);
  const at = stepIndex(state, delta);
  const place = root.history[at];
  if (!place) return state;
  const kept = root.tabs.some(tab => tab.path === place.path && tab.kept);
  const tabs = placeTab(root.tabs, { ...location(place), kept }, activePath(state));
  return visit(state, tabs, place, { step: at });
}

/**
 * Moves the window to another root of the project. The open file comes along, and the viewer
 * reports a path that the new root lacks. With no open file, the new root shows its own last one.
 */
export function selectRoot(state: FilesPlaceState, worktreeId: string | null): FilesPlaceState {
  if (worktreeId === state.worktreeId) return state;
  const next: FilesPlaceState = { ...state, worktreeId };
  const { view } = state;
  if (view === null) {
    const { history, index } = rootTabs(next);
    return selectTab(next, history[index]?.path ?? "");
  }
  if (view.kind !== "file") return next;
  const { tabs } = rootTabs(next);
  const place = location({
    path: view.path,
    line: view.line,
    column: view.column,
    scrollTop: openTabs(state).find(tab => tab.path === view.path)?.scrollTop,
  });
  const kept = tabs.some(tab => tab.path === view.path && tab.kept);
  return visit(next, placeTab(tabs, { ...place, kept }, null), place);
}

/** Another surface asked for a place: a file with its line, a folder, or a path outside the root. */
export function requestPlace(
  state: FilesPlaceState,
  place: FilesAppPlace,
  target?: FileViewerTarget
): FilesPlaceState {
  const next: FilesPlaceState = { ...state, worktreeId: place.worktreeId };
  if (target && target.kind !== "file") return showOther(next, target);
  const request = target ?? (place.path === null ? null : { path: place.path });
  return request ? openFile(next, request) : showOther(next, null);
}

/**
 * Records how far the view `nonce` is scrolled, also after another view took its place. A newer view
 * of the same place then starts from there, unless it goes to a line.
 */
export function recordScroll(
  state: FilesPlaceState,
  nonce: number,
  scrollTop: number
): FilesPlaceState {
  for (const [key, root] of Object.entries(state.roots)) {
    const seen = root.history.find(item => item.nonce === nonce || item.replaced === nonce);
    if (!seen) continue;
    const takenOver = seen.nonce !== nonce;
    if (seen.scrollTop === scrollTop || (takenOver && seen.line !== undefined)) return state;
    // A later view of the same file owns the position of the tab.
    const latest = !root.history.some(item => item.path === seen.path && item.nonce > seen.nonce);
    const next: FilesRootTabs = {
      ...root,
      history: root.history.map(item => (item === seen ? { ...item, scrollTop } : item)),
      tabs: latest
        ? root.tabs.map(tab => (tab.path === seen.path ? { ...tab, scrollTop } : tab))
        : root.tabs,
    };
    const onScreen = takenOver && state.view?.nonce === seen.nonce;
    return {
      ...state,
      ...(onScreen ? { restoreTop: scrollTop } : {}),
      roots: { ...state.roots, [key]: next },
    };
  }
  return state;
}

/** Builds the window's state from a saved place. `nonce` continues from the state it replaces. */
export function restorePlace(saved: FilesSavedPlace, nonce = 0): FilesPlaceState {
  const roots: Record<string, FilesRootTabs> = Object.fromEntries(
    Object.entries(saved.roots ?? {}).map(([key, root]) => [key, { ...NO_TABS, tabs: root.tabs }])
  );
  const state: FilesPlaceState = { worktreeId: saved.worktreeId, view: null, nonce, roots };
  if (saved.path === null) return state;
  const tab = openTabs(state).find(item => item.path === saved.path);
  return tab ? visit(state, openTabs(state), tab) : openFile(state, { path: saved.path });
}

function savedPlace(state: FilesPlaceState): FilesSavedPlace {
  const roots = Object.entries(state.roots).flatMap(([key, root]) =>
    root.tabs.length > 0 ? [[key, { tabs: root.tabs }] as const] : []
  );
  return {
    ...filesPlaceOf(state),
    ...(roots.length > 0 ? { roots: Object.fromEntries(roots) } : {}),
  };
}

function record(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function text(value: unknown): string | null {
  return typeof value === "string" && value.trim() !== "" ? value : null;
}

/** The stored record, or null when the text is not one. */
function parseRecord(raw: string | null): Record<string, unknown> | null {
  if (raw === null) return null;
  try {
    return record(JSON.parse(raw));
  } catch {
    return null;
  }
}

function amount(value: unknown, least: number): number | undefined {
  return typeof value === "number" && Number.isFinite(value) && value >= least ? value : undefined;
}

function parseTabs(value: unknown): FilesTab[] {
  const tabs: FilesTab[] = [];
  for (const item of Array.isArray(value) ? value : []) {
    const entry = record(item);
    const path = text(entry?.path);
    if (!entry || path === null || tabs.some(tab => tab.path === path)) continue;
    const place = location({
      path,
      line: amount(entry.line, 1),
      column: amount(entry.column, 1),
      scrollTop: amount(entry.scrollTop, 0),
    });
    // Only one tab can be the preview, so a second one stays.
    tabs.push({ ...place, kept: entry.kept === true || tabs.some(tab => !tab.kept) });
  }
  return tabs.slice(0, FILES_TAB_LIMIT);
}

/** Reads a stored record of any release. Anything that is not a place reads as an empty one. */
export function parseSavedPlace(raw: string | null): FilesSavedPlace {
  const stored = parseRecord(raw);
  const roots = Object.entries(record(stored?.roots) ?? {})
    .slice(-FILES_ROOT_LIMIT)
    .flatMap(([key, value]) => {
      const tabs = parseTabs(record(value)?.tabs);
      return tabs.length > 0 ? [[key, { tabs }] as const] : [];
    });
  return {
    worktreeId: text(stored?.worktreeId),
    path: text(stored?.path),
    ...(roots.length > 0 ? { roots: Object.fromEntries(roots) } : {}),
  };
}

/** The record to store. Fields that this release does not know stay as they were. */
export function serializePlace(state: FilesPlaceState, previous: string | null): string {
  const {
    worktreeId: _worktree,
    path: _path,
    roots: _roots,
    ...unknown
  } = parseRecord(previous) ?? {};
  return JSON.stringify({ ...unknown, ...savedPlace(state) });
}

/**
 * The folder that tells two open files with one name apart, by path: `lib` for `lib/index.ts`
 * beside `hooks/index.ts`. It grows until it is unique. A name that is open once has none.
 */
export function tabFolders(paths: readonly string[]): ReadonlyMap<string, string> {
  const split = paths.map(path => {
    const parts = path.split("/");
    return { path, name: parts.at(-1), parents: parts.slice(0, -1) };
  });
  const tail = (parents: readonly string[], depth: number) => parents.slice(-depth).join("/");
  const folders = new Map<string, string>();
  for (const { path, name, parents } of split) {
    const twins = split.filter(other => other.name === name && other.path !== path);
    if (twins.length === 0 || parents.length === 0) continue;
    let depth = 1;
    while (
      depth < parents.length &&
      twins.some(twin => tail(twin.parents, depth) === tail(parents, depth))
    ) {
      depth += 1;
    }
    folders.set(path, tail(parents, depth));
  }
  return folders;
}
