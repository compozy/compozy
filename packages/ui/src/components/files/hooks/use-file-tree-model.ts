"use client";
import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";

import type { FileTree as PierreFileTreeModel } from "@pierre/trees";
import { useFileTree } from "@pierre/trees/react";
import { useReducedMotionConfig } from "motion/react";
import * as React from "react";

import {
  ancestorDirectories,
  buildRowDecoration,
  isDirectoryPath,
  parentDirectory,
  planPathSync,
  restoredDirectories,
  soleChildDirectories,
  toGitStatusEntries,
  TREE_SPRITE_SHEET,
  TREE_UNSAFE_CSS,
  type FileTreeDecorations,
} from "../file-tree-model";

const ITEM_HEIGHT = 26;

export interface UseFileTreeModelOptions {
  decorations?: FileTreeDecorations;
  filter?: string;
  initialExpandedPaths?: readonly string[];
  initialExpansion: "closed" | "open";
  loadingPaths?: readonly string[];
  onExpand?: (directoryPath: string) => void;
  onExpandedChange?: (directoryPaths: readonly string[]) => void;
  /** `clicks` is 2 for a double click and 0 for the keyboard. */
  onSelect?: (path: string, clicks: number) => void;
  paths: readonly string[];
  resetKey?: string | number;
  selectedPath?: string | null;
  revealKey?: string | number;
}

export interface FileTreeModelState {
  /** Collapses the given directories, or every directory, and reports the change once. */
  collapse: (directories?: readonly string[]) => void;
  filterMatches: boolean;
  handleClickCapture: (event: React.MouseEvent<HTMLElement>) => void;
  /** Tracks the row under the pointer for `hoverTitle`; wire to `onMouseMove`/`onMouseLeave`. */
  handleHover: (event: React.MouseEvent<HTMLElement>) => void;
  /** The full path of the hovered row (no trailing `/`), for the tree's native tooltip. */
  hoverTitle: string | undefined;
  model: PierreFileTreeModel;
}

function selectOnly(model: PierreFileTreeModel, path: string | null | undefined) {
  for (const selected of model.getSelectedPaths()) {
    if (selected !== path) model.getItem(selected)?.deselect();
  }
  if (!path) return;
  const item = model.getItem(path);
  if (item && !item.isSelected()) item.select();
}

function expandAncestors(model: PierreFileTreeModel, path: string) {
  for (const directory of ancestorDirectories(path)) {
    const item = model.getItem(directory);
    if (!item || !("expand" in item)) return;
    if (!item.isExpanded()) item.expand();
  }
}

/**
 * Expands `directory` when its parent is open. Pierre's own `expand` opens every ancestor too,
 * which would undo a collapse above it.
 */
function openUnderExpandedParent(model: PierreFileTreeModel, directory: string) {
  const parentPath = parentDirectory(directory);
  if (parentPath !== "") {
    const parent = model.getItem(parentPath);
    if (!parent || !("isExpanded" in parent) || !parent.isExpanded()) return;
  }
  const item = model.getItem(directory);
  if (item && "expand" in item && !item.isExpanded()) item.expand();
}

/** The row element an event came from, or null outside a row. */
export function fileTreeRow(event: Event): HTMLElement | null {
  for (const node of event.composedPath()) {
    if (!(node instanceof HTMLElement)) continue;
    if (node.dataset.type === "item" && node.dataset.itemPath) return node;
  }
  return null;
}

/**
 * The tree path of the row an event came from, or null outside a row. Rows live in Pierre's
 * shadow root, so a host that handles a bubbled event cannot read the row from `event.target`.
 */
export function fileTreeRowPath(event: Event): string | null {
  return fileTreeRow(event)?.dataset.itemPath ?? null;
}

function useLatest<T>(value: T): React.RefObject<T> {
  const ref = React.useRef(value);
  React.useLayoutEffect(() => {
    ref.current = value;
  });
  return ref;
}

/**
 * Owns the lazy bridge over Pierre's path-first model: it applies `paths`
 * incrementally (`batch`), replaces the model on `resetKey` (`resetPaths`),
 * and reports first expansion of a childless directory through `onExpand`.
 * Pierre consumes its options once, so every changing input is pushed through
 * model methods and callbacks are read through refs.
 */
export function useFileTreeModel({
  decorations,
  filter,
  initialExpandedPaths,
  initialExpansion,
  loadingPaths,
  onExpand,
  onExpandedChange,
  onSelect,
  paths,
  resetKey,
  selectedPath,
  revealKey,
}: UseFileTreeModelOptions): FileTreeModelState {
  const locale = useLocale();
  const localeRef = useLatest(locale);
  const decorationsRef = useLatest(decorations);
  const loadingRef = useLatest(new Set(loadingPaths));
  const onExpandRef = useLatest(onExpand);
  const onExpandedChangeRef = useLatest(onExpandedChange);
  // Under UIProvider's motion config: reduced motion shows a still loading arc.
  const reducedMotionRef = useLatest(useReducedMotionConfig() === true);
  const onSelectRef = useLatest(onSelect);
  const initialExpandedRef = useLatest(initialExpandedPaths);
  const activatedRef = React.useRef<string | null>(null);

  const { model } = useFileTree({
    paths: [],
    initialExpansion,
    // Single-child directory chains render as one `a / b / c` row, so deep trees keep room
    // for names.
    flattenEmptyDirectories: true,
    density: "compact",
    itemHeight: ITEM_HEIGHT,
    search: false,
    fileTreeSearchMode: "hide-non-matches",
    // `complete` is the only built-in set that Pierre colours by file type.
    icons: { set: "complete", colored: true, spriteSheet: TREE_SPRITE_SHEET },
    composition: { contextMenu: { triggerMode: "right-click" } },
    unsafeCSS: TREE_UNSAFE_CSS,
    renderRowDecoration: ({ item }) =>
      buildRowDecoration(
        decorationsRef.current?.[item.path],
        loadingRef.current.has(item.path),
        reducedMotionRef.current,
        localeRef.current
      ),
  });

  const collapse = useLazyExpansion(
    model,
    paths,
    resetKey,
    initialExpandedRef,
    onExpandRef,
    onExpandedChangeRef
  );
  useDecorations(model, decorations, loadingPaths, decorationsRef, locale);
  useControlledSelection(model, selectedPath, revealKey, paths, activatedRef);
  const filterMatches = useFilter(model, filter, paths);

  const handleClickCapture = (event: React.MouseEvent<HTMLElement>) => {
    const path = fileTreeRowPath(event.nativeEvent);
    if (!path) return;
    if (isDirectoryPath(path)) {
      if (model.isSearchOpen()) onExpandRef.current?.(path);
      return;
    }
    activatedRef.current = path;
    onSelectRef.current?.(path, event.detail);
    // The host answers in this event. When it opens nothing new (a double click on the open file),
    // the mark must not stay and cancel a later "Reveal in tree".
    setTimeout(() => {
      activatedRef.current = null;
    });
  };

  // A row shows a truncated name, so the tree's tooltip carries the full path. Rows live in
  // Pierre's shadow root; a `title` on the light-DOM wrapper covers them. `mousemove`, because a
  // `mouseover` between two rows of one shadow root never reaches the light DOM.
  const [hoverPath, setHoverPath] = React.useState<string | null>(null);
  const handleHover = (event: React.MouseEvent<HTMLElement>) => {
    setHoverPath(event.type === "mouseleave" ? null : fileTreeRowPath(event.nativeEvent));
  };
  const hoverTitle = hoverPath ? hoverPath.replace(/\/$/, "") : undefined;

  return { collapse, filterMatches, handleClickCapture, handleHover, hoverTitle, model };
}

function useLazyExpansion(
  model: PierreFileTreeModel,
  paths: readonly string[],
  resetKey: string | number | undefined,
  initialExpandedRef: React.RefObject<readonly string[] | undefined>,
  onExpandRef: React.RefObject<((directoryPath: string) => void) | undefined>,
  onExpandedChangeRef: React.RefObject<((directoryPaths: readonly string[]) => void) | undefined>
): (directories?: readonly string[]) => void {
  // What the model holds, which directories already have children, and which
  // expanded, still childless directories were already handed to `onExpand`.
  const knownRef = React.useRef(new Set<string>());
  const parentsRef = React.useRef(new Set<string>());
  const requestedRef = React.useRef(new Set<string>());
  const resetKeyRef = React.useRef(resetKey);
  const expandedKeyRef = React.useRef("");
  // A multi-step change (a path sync, Collapse all) reports only its result.
  const pausedRef = React.useRef(false);

  const notifyExpanded = React.useCallback(() => {
    if (pausedRef.current) return;
    // The filter opens every folder it matches. Asking for each one's children would list whole
    // subtrees, so a filtered tree asks only for the folder the user activates.
    const filtering = model.isSearchOpen();
    const open: string[] = [];
    for (const path of knownRef.current) {
      if (!isDirectoryPath(path)) continue;
      const item = model.getItem(path);
      const expanded = Boolean(item && "isExpanded" in item && item.isExpanded());
      if (expanded) open.push(path);
      if (parentsRef.current.has(path)) continue;
      // A folder that got no children (its listing failed, or is still on the way) may ask
      // again: collapsing it re-arms `onExpand` for the next expansion.
      if (!expanded) {
        requestedRef.current.delete(path);
        continue;
      }
      if (filtering || requestedRef.current.has(path)) continue;
      requestedRef.current.add(path);
      onExpandRef.current?.(path);
    }
    // The expanded set, reported only when it changes: the bridge keeps collapsed folders idle.
    const key = open.sort().join("\n");
    if (key !== expandedKeyRef.current) {
      expandedKeyRef.current = key;
      onExpandedChangeRef.current?.(open);
    }
  }, [model, onExpandRef, onExpandedChangeRef]);

  React.useLayoutEffect(() => {
    pausedRef.current = true;
    const known = knownRef.current;
    let added: readonly string[];
    if (resetKeyRef.current !== resetKey) {
      resetKeyRef.current = resetKey;
      model.resetPaths(paths);
      requestedRef.current = new Set();
      added = paths;
    } else {
      const operations = planPathSync(known, paths);
      if (operations.length > 0) model.batch(operations);
      added = paths.filter(path => !known.has(path));
      for (const directory of soleChildDirectories(added, paths)) {
        openUnderExpandedParent(model, directory);
      }
    }
    for (const directory of restoredDirectories(added, initialExpandedRef.current)) {
      openUnderExpandedParent(model, directory);
    }
    knownRef.current = new Set(paths);
    parentsRef.current = new Set(paths.map(parentDirectory));
    pausedRef.current = false;
    notifyExpanded();
  }, [model, paths, resetKey, initialExpandedRef, notifyExpanded]);

  React.useEffect(() => model.subscribe(notifyExpanded), [model, notifyExpanded]);

  return React.useCallback(
    (directories?: readonly string[]) => {
      pausedRef.current = true;
      for (const path of directories ?? knownRef.current) {
        const item = isDirectoryPath(path) ? model.getItem(path) : null;
        if (item && "collapse" in item && item.isExpanded()) item.collapse();
      }
      pausedRef.current = false;
      notifyExpanded();
    },
    [model, notifyExpanded]
  );
}

function useDecorations(
  model: PierreFileTreeModel,
  decorations: FileTreeDecorations | undefined,
  loadingPaths: readonly string[] | undefined,
  decorationsRef: React.RefObject<FileTreeDecorations | undefined>,
  locale: Locale
) {
  const loadingKey = loadingPaths?.join("\n") ?? "";
  React.useLayoutEffect(() => {
    // The decoration lane reads refs; re-applying the status set is the public
    // way to make the view re-run `renderRowDecoration` for loading changes.
    model.setGitStatus(toGitStatusEntries(decorationsRef.current));
  }, [model, decorations, loadingKey, decorationsRef, locale]);
}

/**
 * Selects `selectedPath` and reveals it when the reveal request changes (a new path or a new
 * `revealKey`). A lazy reveal keeps expanding ancestors as their listings arrive, then stops
 * once the row exists, so later path changes never undo a user's collapse. A request that the
 * user made by activating a row in this tree only selects it: the row is already in view, and
 * scrolling it would move the tree under the pointer.
 */
function useControlledSelection(
  model: PierreFileTreeModel,
  selectedPath: string | null | undefined,
  revealKey: string | number | undefined,
  paths: readonly string[],
  activatedRef: React.RefObject<string | null>
) {
  const request = `${selectedPath ?? ""}\u0000${revealKey ?? ""}`;
  const pendingRef = React.useRef<string | null>(null);
  const seenRequestRef = React.useRef<string | null>(null);
  React.useLayoutEffect(() => {
    if (seenRequestRef.current !== request) {
      seenRequestRef.current = request;
      const activatedHere = activatedRef.current === selectedPath;
      activatedRef.current = null;
      pendingRef.current = selectedPath && !activatedHere ? request : null;
    }
    if (selectedPath && pendingRef.current === request) {
      expandAncestors(model, selectedPath);
      // A selected directory (`dir/`) is revealed open, so its children show.
      if (selectedPath.endsWith("/")) {
        const directory = model.getItem(selectedPath);
        if (directory && "expand" in directory && !directory.isExpanded()) directory.expand();
      }
      if (model.getItem(selectedPath)) {
        model.scrollToPath(selectedPath, { offset: "nearest" });
        pendingRef.current = null;
      }
    }
    selectOnly(model, selectedPath);
  }, [model, selectedPath, request, paths, activatedRef]);
}

function useFilter(
  model: PierreFileTreeModel,
  filter: string | undefined,
  paths: readonly string[]
): boolean {
  const query = filter?.trim() ?? "";
  React.useLayoutEffect(() => {
    model.setSearch(query === "" ? null : query);
  }, [model, query, paths]);
  const subscribe = React.useCallback((listener: () => void) => model.subscribe(listener), [model]);
  return React.useSyncExternalStore(
    subscribe,
    () => query === "" || model.getSearchMatchingPaths().length > 0,
    () => true
  );
}
