import { useQueryClient } from "@tanstack/react-query";
import type { KeyboardEvent } from "react";
import { useEffect, useRef, useState } from "react";

import { fileTreeRowPath, type FileTreeHandle } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { primaryShortcutModifier } from "@/systems/os";

import type { FilesRootRef } from "../adapters/files-api";
import { copyAbsoluteFilePath, copyFilePath } from "../lib/copy-file-path";
import type { FileViewerTarget } from "../lib/file-viewer-target";
import {
  isCopyAbsolutePathChord,
  isCopyRelativePathChord,
  isGoToFileChord,
  isSearchChord,
} from "../lib/files-shortcuts";
import { absolutePath, loadRootPaths } from "../lib/root-path";
import { folderGlob } from "../lib/search-globs";
import { useFileTreeBridge } from "./use-file-tree-bridge";
import { useFilesAutoRefresh } from "./use-files-auto-refresh";
import { filesRootKey, recordRecentFile, useFilesSearchPrefs } from "./use-files-search-prefs";
import { useFilesTreePrefs } from "./use-files-tree-prefs";
import { useFilesTreeView } from "./use-files-tree-view";

export type ExplorerPane = "files" | "search";

/**
 * The explorer's interaction state: tree filter and view options, the Files ↔ Search pane,
 * Go to file, a revealed folder, the recent-files record, and the explorer-scoped shortcuts
 * (Cmd/Ctrl+P, Cmd/Ctrl+Shift+F, and the copy path pair) that fire only while focus is inside
 * the explorer. Expanded folders and Show ignored are saved for each root.
 */
export function useFilesExplorer(root: FilesRootRef, target: FileViewerTarget | null) {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId(root.computerId);
  const [filter, setFilter] = useState("");
  const [changedOnly, setChangedOnly] = useState(false);
  const [pane, setPane] = useState<ExplorerPane>("files");
  const [goToFileOpen, setGoToFileOpen] = useState(false);
  const [searchFocus, setSearchFocus] = useState(0);
  // "Reveal in tree" and a Go to file folder choice ask the tree to reveal the selection again,
  // even after a collapse.
  const [revealCount, setRevealCount] = useState(0);
  // A folder chosen in Go to file stays revealed until the next open request.
  const [folder, setFolder] = useState<{ path: string; nonce: number | null } | null>(null);
  const treeRef = useRef<FileTreeHandle>(null);
  const searchPrefs = useFilesSearchPrefs(root);
  const treePrefs = useFilesTreePrefs(root);
  const targetPath = target?.kind === "file" ? target.path : null;
  const directory = target?.kind === "directory" && target.path ? `${target.path}/` : null;
  const targetNonce = target?.nonce ?? null;
  // A reveal must be visible even if Files was displaying a filtered tree or Search.
  const showWholeTree = () => {
    setPane("files");
    setFilter("");
    setChangedOnly(false);
  };
  const [seenDirectory, setSeenDirectory] = useState(targetNonce);
  if (target?.kind === "directory" && target.nonce !== seenDirectory) {
    setSeenDirectory(target.nonce);
    showWholeTree();
    setGoToFileOpen(false);
  }
  const revealedFolder = folder && folder.nonce === targetNonce ? `${folder.path}/` : null;
  const selectedPath = revealedFolder ?? directory ?? targetPath;
  const { showIgnored } = treePrefs;
  // The expansion without what the filter opened. The filter also opens folders the tree has not
  // listed, which the tree can no longer report as closed once the filter clears.
  const unfilteredRef = useRef<readonly string[]>(treePrefs.expanded);
  const bridge = useFileTreeBridge(root, {
    showIgnored,
    revealPath: selectedPath,
    initialExpanded: treePrefs.expanded,
  });
  const view = useFilesTreeView(root, bridge, { filter, changedOnly });
  useFilesAutoRefresh(root, bridge.refresh);

  const rootKey = filesRootKey(root);
  // Every open request (a new nonce) moves the file to the top of the recent list.
  useEffect(() => {
    if (targetPath) recordRecentFile(rootKey, targetPath);
  }, [rootKey, targetPath, targetNonce]);

  const filtering = filter.trim() !== "";
  const openSearch = () => {
    setPane("search");
    setSearchFocus(token => token + 1);
  };
  const copyAbsolute = (path: string) =>
    copyAbsoluteFilePath(async () => {
      const { base } = await loadRootPaths(queryClient, { ...root, computerId });
      return absolutePath(base, path);
    });
  const onKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (isGoToFileChord(event)) {
      event.preventDefault();
      setGoToFileOpen(true);
    } else if (isSearchChord(event)) {
      event.preventDefault();
      openSearch();
    } else if (isCopyAbsolutePathChord(event) || isCopyRelativePathChord(event)) {
      // An open menu is a portal: its events arrive here without the row they belong to.
      if (!(event.target instanceof Node) || !event.currentTarget.contains(event.target)) return;
      const path = fileTreeRowPath(event.nativeEvent) ?? targetPath ?? selectedPath;
      if (!path) return;
      event.preventDefault();
      const clean = path.replace(/\/$/, "");
      if (isCopyRelativePathChord(event)) copyFilePath(clean);
      else copyAbsolute(clean);
    }
  };
  const platform = typeof navigator === "undefined" ? "" : navigator.platform;

  return {
    bridge,
    view,
    treeRef,
    filter,
    setFilter,
    showIgnored,
    setShowIgnored: (next: boolean) => {
      treePrefs.setShowIgnored(next);
      setPane("files");
    },
    changedOnly,
    setChangedOnly: (next: boolean) => {
      setChangedOnly(next);
      setPane("files");
    },
    /** The filter opens folders by itself, so only an unfiltered tree has a state to save. */
    expandedChanged: (directories: readonly string[]) => {
      if (filtering) {
        bridge.expandedChanged(directories, view.paths);
        return;
      }
      const expanded = bridge.expandedChanged(directories, view.paths, unfilteredRef.current);
      unfilteredRef.current = expanded;
      treePrefs.setExpanded(expanded);
    },
    canCollapseAll: pane === "files" && !filtering && bridge.expanded.length > 0,
    collapseAll: () => {
      treeRef.current?.collapse();
      // The tree reports only the rows it holds; a hidden or unlisted folder closes here.
      unfilteredRef.current = bridge.expandedChanged([], [], []);
      treePrefs.setExpanded([]);
    },
    collapseFolder: (path: string) => treeRef.current?.collapse([path]),
    searchInFolder: (path: string) => {
      const include = folderGlob(path);
      if (include === null) return;
      searchPrefs.setOptions({ include, showGlobs: true });
      openSearch();
    },
    pane,
    setPane: (next: ExplorerPane) => (next === "search" ? openSearch() : setPane(next)),
    searchFocus,
    selectedPath,
    // A new open request (nonce) or "Reveal in tree" reveals the selection; nothing else does.
    revealKey: `${targetNonce ?? ""}:${revealCount}`,
    revealSelection: () => {
      showWholeTree();
      setRevealCount(count => count + 1);
    },
    recent: searchPrefs.recent,
    goToFileOpen,
    openGoToFile: () => setGoToFileOpen(true),
    closeGoToFile: () => setGoToFileOpen(false),
    // Every folder choice is a fresh reveal, even of the same folder after a collapse; a file
    // choice needs none of this, since each open request carries a new target nonce.
    revealFolder: (path: string) => {
      showWholeTree();
      setFolder({ path, nonce: targetNonce });
      setRevealCount(count => count + 1);
    },
    showFiles: () => setPane("files"),
    onKeyDown,
    primaryKey: primaryShortcutModifier(platform) === "meta" ? "⌘" : "Ctrl+",
  };
}

export type FilesExplorerModel = ReturnType<typeof useFilesExplorer>;
