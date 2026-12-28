"use client";

import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/ui_content";
import type {
  CodeViewHandle,
  CodeViewItem,
  FileDiffLoadedFiles,
  FileDiffMetadata,
} from "@pierre/diffs/react";
import * as React from "react";

import { useResolvedCodeTheme } from "../../custom/hooks/use-code-block";
import {
  codeViewVersion,
  failedEntry,
  itemStatus,
  parseItemPatch,
  placeholderDiff,
  readyEntry,
  versionKey,
  type DiffViewerItem,
  type DiffViewerItemStatus,
  type DiffViewerPatchEntry,
  withoutContextExpansion,
} from "../diff-viewer-items";
import { PIERRE_CODE_THEMES } from "../pierre-theme";
import { usePierreLocale } from "./use-pierre-locale";

export interface DiffViewerContents {
  /** `null` when the old side does not exist (pure rename loads only the new side). */
  oldText: string | null;
  newText: string;
}

export interface UseDiffViewerOptions {
  collapsed: boolean;
  items: readonly DiffViewerItem[];
  loadContents?: (item: DiffViewerItem) => Promise<DiffViewerContents>;
  loadPatch: (item: DiffViewerItem) => Promise<string | null>;
  mode: "split" | "unified";
  onVisibleItemsChange?: (ids: string[]) => void;
}

type Handle = CodeViewHandle<undefined, undefined>;

const SEARCH_OPTIONS = { disableShortcuts: true };
type CodeViewInstance = NonNullable<ReturnType<Handle["getInstance"]>>;

function sameIds(left: readonly string[], right: readonly string[]): boolean {
  return left.length === right.length && left.every((id, index) => id === right[index]);
}

function usePatchEntries(
  items: readonly DiffViewerItem[],
  loadPatch: UseDiffViewerOptions["loadPatch"]
) {
  const [entries, setEntries] = React.useState<ReadonlyMap<string, DiffViewerPatchEntry>>(
    () => new Map()
  );
  // Items by id, rebuilt once per render so `load` and its settles look items up in O(1).
  const itemsByIdRef = React.useRef<ReadonlyMap<string, DiffViewerItem>>(new Map());
  const loadPatchRef = React.useRef(loadPatch);
  const inflightRef = React.useRef(new Map<string, string>());
  React.useLayoutEffect(() => {
    itemsByIdRef.current = new Map(items.map(item => [item.id, item]));
    loadPatchRef.current = loadPatch;
  });

  const load = React.useCallback(
    (ids: readonly string[], current: ReadonlyMap<string, DiffViewerPatchEntry>) => {
      for (const id of ids) {
        const item = itemsByIdRef.current.get(id);
        if (!item || item.loadable === false) continue;
        const version = versionKey(item);
        const entry = current.get(id);
        if (entry?.version === version && entry.status !== "pending") continue;
        if (inflightRef.current.get(id) === version) continue;
        inflightRef.current.set(id, version);
        const settle = (next: (last: DiffViewerPatchEntry | undefined) => DiffViewerPatchEntry) => {
          if (inflightRef.current.get(id) === version) inflightRef.current.delete(id);
          const latest = itemsByIdRef.current.get(id);
          // A newer revision superseded this request; its own load wins.
          if (!latest || versionKey(latest) !== version) return;
          setEntries(known => new Map(known).set(id, next(known.get(id))));
        };
        loadPatchRef.current(item).then(
          patch => {
            if (patch === null) return settle(() => ({ status: "unavailable", version }));
            const fileDiff = parseItemPatch(item, patch);
            settle(last =>
              fileDiff ? readyEntry(version, fileDiff, last) : failedEntry(version, last)
            );
          },
          () => settle(last => failedEntry(version, last))
        );
      }
    },
    []
  );

  const reload = React.useCallback(
    (id: string) => {
      setEntries(current => {
        const entry = current.get(id);
        return entry ? new Map(current).set(id, { ...entry, status: "pending" }) : current;
      });
      load([id], new Map());
    },
    [load]
  );

  return { entries, load, reload };
}

export function useDiffViewer({
  collapsed,
  items,
  loadContents,
  loadPatch,
  mode,
  onVisibleItemsChange,
}: UseDiffViewerOptions) {
  const locale = useLocale();

  usePierreLocale();
  const handleRef = React.useRef<Handle>(null);
  const themeType = useResolvedCodeTheme("auto");
  const { entries, load, reload } = usePatchEntries(items, loadPatch);

  // Placeholders must keep their identity across renders: Pierre's
  // virtualized renderers compare file objects by reference.
  // The caches are memoization only, so they live in state rather than refs.
  const [placeholderCache] = React.useState(() => new Map<string, FileDiffMetadata>());
  const [itemByDiff] = React.useState(() => new WeakMap<FileDiffMetadata, DiffViewerItem>());
  const [lockedDiffs] = React.useState(() => new WeakMap<FileDiffMetadata, FileDiffMetadata>());
  const lockedDiff = React.useCallback(
    (fileDiff: FileDiffMetadata) => {
      let locked = lockedDiffs.get(fileDiff);
      if (!locked) {
        locked = withoutContextExpansion(fileDiff);
        lockedDiffs.set(fileDiff, locked);
      }
      return locked;
    },
    [lockedDiffs]
  );

  const codeViewItems = React.useMemo<CodeViewItem<undefined>[]>(() => {
    const placeholders = new Map<string, FileDiffMetadata>();
    const result = items.map(item => {
      const entry = item.loadable === false ? undefined : entries.get(item.id);
      const last = entry?.fileDiff;
      const loaded = last && item.expandable === false ? lockedDiff(last) : last;
      const key = `${item.id}:${versionKey(item)}`;
      const fileDiff = loaded ?? placeholderCache.get(key) ?? placeholderDiff(item);
      if (!loaded) placeholders.set(key, fileDiff);
      // Only a diff of the item's own version may load its files to expand context.
      if (itemStatus(item, entry) === "ready") itemByDiff.set(fileDiff, item);
      else itemByDiff.delete(fileDiff);
      const itemCollapsed = item.collapsed ?? collapsed;
      return {
        id: item.id,
        type: "diff" as const,
        fileDiff,
        collapsed: itemCollapsed,
        version: codeViewVersion(item, entry, itemCollapsed),
      };
    });
    for (const key of placeholderCache.keys()) {
      if (!placeholders.has(key)) placeholderCache.delete(key);
    }
    for (const [key, fileDiff] of placeholders) placeholderCache.set(key, fileDiff);
    return result;
  }, [items, entries, collapsed, placeholderCache, itemByDiff, lockedDiff]);

  const statusOf = React.useCallback(
    (item: DiffViewerItem): DiffViewerItemStatus => itemStatus(item, entries.get(item.id)),
    [entries]
  );

  const visibleRef = React.useRef<string[]>([]);
  const onVisibleRef = React.useRef(onVisibleItemsChange);
  const entriesRef = React.useRef(entries);
  React.useLayoutEffect(() => {
    onVisibleRef.current = onVisibleItemsChange;
    entriesRef.current = entries;
  });

  const syncVisible = React.useCallback(
    (viewer: CodeViewInstance | undefined) => {
      if (!viewer) return;
      const ids = viewer.getRenderedItems().map(rendered => rendered.id);
      load(ids, entriesRef.current);
      if (sameIds(ids, visibleRef.current)) return;
      visibleRef.current = ids;
      onVisibleRef.current?.(ids);
    },
    [load]
  );

  // CodeView renders its window asynchronously, so visibility is read after
  // each item render (coalesced to one frame) as well as on scroll.
  const frameRef = React.useRef<number | null>(null);
  const scheduleSync = React.useCallback(() => {
    if (frameRef.current !== null) return;
    frameRef.current = requestAnimationFrame(() => {
      frameRef.current = null;
      syncVisible(handleRef.current?.getInstance());
    });
  }, [syncVisible]);
  React.useEffect(() => {
    scheduleSync();
  }, [codeViewItems, scheduleSync]);
  React.useEffect(
    () => () => {
      if (frameRef.current !== null) cancelAnimationFrame(frameRef.current);
    },
    []
  );

  const loadContentsRef = React.useRef(loadContents);
  React.useLayoutEffect(() => {
    loadContentsRef.current = loadContents;
  });
  const hasContents = loadContents !== undefined;
  const options = React.useMemo(
    () => ({
      theme: PIERRE_CODE_THEMES,
      themeType,
      diffStyle: mode,
      stickyHeaders: true,
      hunkSeparators: "line-info" as const,
      lineDiffType: "word-alt" as const,
      // Pierre's own Cmd/Ctrl+F panel stays off: the app keeps the browser's find and its own
      // Find in file, and the root would otherwise stop the shortcut before them.
      searchOptions: SEARCH_OPTIONS,
      onPostRender: scheduleSync,
      ...(hasContents
        ? {
            loadDiffFiles: async (fileDiff: FileDiffMetadata): Promise<FileDiffLoadedFiles> => {
              const item = itemByDiff.get(fileDiff);
              const loader = loadContentsRef.current;
              if (!item || !loader || item.expandable === false) {
                throw new Error(m.ui_content_diff_contents_are_unavailable({}, { locale }));
              }
              const { oldText, newText } = await loader(item);
              const cacheKey = `${item.id}:${versionKey(item)}`;
              const newFile = { name: item.path, contents: newText, cacheKey: `${cacheKey}:new` };
              if (oldText === null) return { oldFile: null, newFile };
              const oldName = item.prevPath ?? item.path;
              return {
                oldFile: { name: oldName, contents: oldText, cacheKey: `${cacheKey}:old` },
                newFile,
              };
            },
          }
        : {}),
    }),
    [themeType, mode, hasContents, itemByDiff, scheduleSync, locale]
  );

  const scrollToItem = React.useCallback((id: string) => {
    handleRef.current?.scrollTo({ type: "item", id, align: "start" });
  }, []);

  return { codeViewItems, handleRef, options, reload, scrollToItem, statusOf, syncVisible };
}
