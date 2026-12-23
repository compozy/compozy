import { createStore } from "@xstate/store";
import { useSelector } from "@xstate/store-react";

import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import {
  activePath,
  canStep,
  closeTabs,
  filesPlaceOf,
  keepTab,
  openFile,
  openTabs,
  parseSavedPlace,
  recordScroll,
  requestPlace,
  restorePlace,
  selectRoot,
  selectTab,
  serializePlace,
  step,
  type FilesAppPlace,
  type FilesPlaceState,
  type FilesSavedPlace,
  type FilesTab,
  type OpenFileRequest,
} from "../lib/files-place";
import type { FileViewerTarget } from "../lib/file-viewer-target";

export type { FilesAppPlace } from "../lib/files-place";

function placeScopeKey(workspaceId: string, computerId?: ComputerId): string {
  return isRemoteComputerId(computerId)
    ? `${normalizeComputerId(computerId)}:${workspaceId}`
    : workspaceId;
}

export function filesAppPlaceStorageKey(workspaceId: string, computerId?: ComputerId): string {
  return `compozy:files:v1:${placeScopeKey(workspaceId, computerId)}`;
}

function readStored(workspaceId: string, computerId?: ComputerId): string | null {
  if (typeof window === "undefined") return null;
  try {
    return window.localStorage.getItem(filesAppPlaceStorageKey(workspaceId, computerId));
  } catch {
    return null;
  }
}

function writeStored(workspaceId: string, state: FilesPlaceState, computerId?: ComputerId): void {
  if (typeof window === "undefined") return;
  try {
    const previous = readStored(workspaceId, computerId);
    const next = serializePlace(state, previous);
    if (next === previous) return;
    window.localStorage.setItem(filesAppPlaceStorageKey(workspaceId, computerId), next);
  } catch {
    // Storage full or blocked: the place still holds for this app session.
  }
}

interface FilesAppPlaceContext {
  /** By `placeScopeKey`. A window that nobody touched yet has no entry. */
  byWorkspace: Record<string, FilesPlaceState>;
}

interface Scoped {
  workspaceId: string;
}

function change(
  context: FilesAppPlaceContext,
  { workspaceId }: Scoped,
  next: (state: FilesPlaceState) => FilesPlaceState
): FilesAppPlaceContext {
  const state = context.byWorkspace[workspaceId];
  if (!state) return context;
  const changed = next(state);
  if (changed === state) return context;
  return { byWorkspace: { ...context.byWorkspace, [workspaceId]: changed } };
}

export const filesAppPlaceStore = createStore({
  context: { byWorkspace: {} } as FilesAppPlaceContext,
  on: {
    /** Replaces a window's whole place with a saved one. Every other event needs a place. */
    placed: (context, event: Scoped & { place: FilesSavedPlace }) => ({
      byWorkspace: {
        ...context.byWorkspace,
        [event.workspaceId]: restorePlace(
          event.place,
          context.byWorkspace[event.workspaceId]?.nonce
        ),
      },
    }),
    requested: (context, event: Scoped & { place: FilesAppPlace; target?: FileViewerTarget }) =>
      change(context, event, state => requestPlace(state, event.place, event.target)),
    rootSelected: (context, event: Scoped & { worktreeId: string | null }) =>
      change(context, event, state => selectRoot(state, event.worktreeId)),
    fileOpened: (context, event: Scoped & { request: OpenFileRequest }) =>
      change(context, event, state => openFile(state, event.request)),
    tabKept: (context, event: Scoped & { path: string }) =>
      change(context, event, state => keepTab(state, event.path)),
    tabSelected: (context, event: Scoped & { path: string }) =>
      change(context, event, state => selectTab(state, event.path)),
    tabsClosed: (context, event: Scoped & { paths: readonly string[] }) =>
      change(context, event, state => closeTabs(state, event.paths)),
    stepped: (context, event: Scoped & { delta: -1 | 1 }) =>
      change(context, event, state => step(state, event.delta)),
    scrolled: (context, event: Scoped & { nonce: number; top: number }) =>
      change(context, event, state => recordScroll(state, event.nonce, event.top)),
  },
});

function currentState(workspaceId: string, computerId?: ComputerId): FilesPlaceState {
  return (
    filesAppPlaceStore.getSnapshot().context.byWorkspace[placeScopeKey(workspaceId, computerId)] ??
    restorePlace(parseSavedPlace(readStored(workspaceId, computerId)))
  );
}

/** Runs one event on a window's place, reads the saved place first, and saves the result. */
function dispatch(
  workspaceId: string,
  computerId: ComputerId | undefined,
  send: (scopeKey: string) => void
): void {
  const scopeKey = placeScopeKey(workspaceId, computerId);
  const known = () => filesAppPlaceStore.getSnapshot().context.byWorkspace[scopeKey];
  if (!known()) {
    filesAppPlaceStore.trigger.placed({
      workspaceId: scopeKey,
      place: parseSavedPlace(readStored(workspaceId, computerId)),
    });
  }
  const before = known();
  send(scopeKey);
  const after = known();
  if (after && after !== before) writeStored(workspaceId, after, computerId);
}

/** The root and the open file of one project's Files window. */
export function filesAppPlace(workspaceId: string, computerId?: ComputerId): FilesAppPlace {
  return filesPlaceOf(currentState(workspaceId, computerId));
}

/** What a project's Files window shows: a file with its line, a folder, or a path outside the root. */
export function filesAppRequestTarget(
  workspaceId: string,
  computerId?: ComputerId
): FileViewerTarget | null {
  return currentState(workspaceId, computerId).view;
}

/**
 * Points a project's Files window at `place` (a transcript path or a changed file, US-002.AC-6):
 * an open window re-roots and opens the path in its preview tab; a new one starts there. `target`
 * carries what the viewer shows beyond the path: its line, or a path outside the root as written.
 */
export function requestFilesAppPlace(
  workspaceId: string,
  place: FilesAppPlace,
  target?: FileViewerTarget,
  computerId?: ComputerId
): void {
  dispatch(workspaceId, computerId, scopeKey =>
    filesAppPlaceStore.trigger.requested({
      workspaceId: scopeKey,
      place,
      ...(target ? { target } : {}),
    })
  );
}

/**
 * Closes the file tab on screen, for the shell's Close window command. False when the window has
 * no tab strip or shows no file: then the command closes the window.
 */
export function closeActiveFilesTab(workspaceId: string, computerId?: ComputerId): boolean {
  const state = currentState(workspaceId, computerId);
  const path = activePath(state);
  if (path === null || openTabs(state).length < 2) return false;
  dispatch(workspaceId, computerId, scopeKey =>
    filesAppPlaceStore.trigger.tabsClosed({ workspaceId: scopeKey, paths: [path] })
  );
  return true;
}

export interface UseFilesAppPlaceResult extends FilesAppPlace {
  /** What the viewer shows. Its `nonce` changes on every open. */
  target: FileViewerTarget | null;
  /** The scroll offset that the target starts from. */
  restoreTop: number | undefined;
  tabs: readonly FilesTab[];
  canGoBack: boolean;
  canGoForward: boolean;
  /** A root switch keeps the open path; the viewer reports a path the new root lacks. */
  selectRoot: (worktreeId: string | null) => void;
  openFile: (request: OpenFileRequest) => void;
  keepTab: (path: string) => void;
  selectTab: (path: string) => void;
  closeTabs: (paths: readonly string[]) => void;
  goBack: () => void;
  goForward: () => void;
  recordScroll: (nonce: number, top: number) => void;
}

/** The root, tabs and history of one project's Files window (saved in `compozy:files:v1:<id>`). */
export function useFilesAppPlace(
  workspaceId: string,
  computerId?: ComputerId
): UseFilesAppPlaceResult {
  const scopeKey = placeScopeKey(workspaceId, computerId);
  const known = useSelector(
    filesAppPlaceStore,
    snapshot => snapshot.context.byWorkspace[scopeKey] ?? null
  );
  const state = known ?? currentState(workspaceId, computerId);
  const send = (event: (scopeKey: string) => void) => dispatch(workspaceId, computerId, event);
  const { trigger } = filesAppPlaceStore;
  return {
    ...filesPlaceOf(state),
    target: state.view,
    restoreTop: state.restoreTop,
    tabs: openTabs(state),
    canGoBack: canStep(state, -1),
    canGoForward: canStep(state, 1),
    selectRoot: worktreeId => send(key => trigger.rootSelected({ workspaceId: key, worktreeId })),
    openFile: request => send(key => trigger.fileOpened({ workspaceId: key, request })),
    keepTab: path => send(key => trigger.tabKept({ workspaceId: key, path })),
    selectTab: path => send(key => trigger.tabSelected({ workspaceId: key, path })),
    closeTabs: paths => send(key => trigger.tabsClosed({ workspaceId: key, paths })),
    goBack: () => send(key => trigger.stepped({ workspaceId: key, delta: -1 })),
    goForward: () => send(key => trigger.stepped({ workspaceId: key, delta: 1 })),
    recordScroll: (nonce, top) => send(key => trigger.scrolled({ workspaceId: key, nonce, top })),
  };
}
