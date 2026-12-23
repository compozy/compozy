import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import {
  FileTree,
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
  SkeletonRows,
} from "@compozy/ui";

import type { FilesRootRef } from "../adapters/files-api";
import { useFilesExplorer, type FilesExplorerModel } from "../hooks/use-files-explorer";
import type { FilesTreeView } from "../hooks/use-files-tree-view";
import type { FileViewerTarget, ViewerFindSeed } from "../lib/file-viewer-target";
import { folderGlob } from "../lib/search-globs";
import { ExplorerHead } from "./explorer-head";
import { FilesSearchPane } from "./files-search-pane";
import { GoToFileBox } from "./go-to-file-box";
import { FileTreeUnavailableState, FileViewerMessageState } from "./file-viewer-states";
import { FileTreeNotes } from "./file-tree-notes";
import { FileViewerPane } from "./file-viewer-pane";
import { FilesTreeRowMenu } from "./files-tree-row-menu";

export interface FilesExplorerProps {
  root: FilesRootRef;
  /** What the viewer shows; a file target is also the tree's selection. */
  target: FileViewerTarget | null;
  /**
   * The operator opened a file: from the tree, Go to file (`line` from `name:42`), or a
   * Search match (`line` plus the Find in file seed).
   */
  onOpenFile: (path: string, line?: number, find?: ViewerFindSeed) => void;
  /** The way out of a root that is gone (the Files app's "Switch to project root"). */
  unavailableAction?: React.ReactNode;
}

function TreeMessage({ children }: { children: React.ReactNode }) {
  return <p className="px-3 py-2 text-xs text-muted-foreground">{children}</p>;
}

/** What an unmatched filter knows: the other folders answer after the listed ones. */
function filterEmptyText(view: FilesTreeView, locale: Locale): string {
  if (view.search === "searching") return m.files_searching_other_folders({}, { locale });
  if (view.search === "done") return m.files_no_files_match({}, { locale });
  return m.files_no_loaded_files_match({}, { locale });
}

function TreeBody({
  root,
  explorer,
  onOpenFile,
}: {
  root: FilesRootRef;
  explorer: FilesExplorerModel;
  onOpenFile: (path: string) => void;
}) {
  const locale = useLocale();

  const { bridge, view } = explorer;
  switch (bridge.root.status) {
    case "loading":
      return (
        <div className="p-2" data-testid="files-tree-loading" aria-busy>
          <SkeletonRows count={8} />
        </div>
      );
    case "unavailable":
      return <FileTreeUnavailableState />;
    case "error":
      return (
        <FileViewerMessageState
          testId="files-tree-error"
          title={m.files_couldnt_list_files({}, { locale })}
          description={bridge.root.message}
          onRetry={bridge.root.retry}
        />
      );
    case "ready":
      return (
        <>
          <FileTree
            treeRef={explorer.treeRef}
            aria-label={m.files_project_files({}, { locale })}
            className="min-h-0 flex-1"
            data-testid="files-tree"
            surface="sunken"
            paths={view.paths}
            initialExpandedPaths={bridge.expanded}
            loadingPaths={bridge.loadingPaths}
            decorations={view.decorations}
            selectedPath={explorer.selectedPath}
            revealKey={explorer.revealKey}
            onSelect={onOpenFile}
            onExpand={bridge.expand}
            onExpandedChange={explorer.expandedChanged}
            filter={explorer.filter}
            filterEmpty={<TreeMessage>{filterEmptyText(view, locale)}</TreeMessage>}
            empty={
              <TreeMessage>
                {explorer.changedOnly
                  ? m.files_no_changed_files({}, { locale })
                  : m.files_this_folder_is_empty({}, { locale })}
              </TreeMessage>
            }
            resetKey={explorer.showIgnored ? "all" : "visible"}
            rowMenu={item => (
              <FilesTreeRowMenu
                root={root}
                item={item}
                onOpenFile={onOpenFile}
                onCollapseFolder={
                  bridge.expanded.includes(item.path) ? explorer.collapseFolder : undefined
                }
                onSearchInFolder={
                  folderGlob(item.path) === null ? undefined : explorer.searchInFolder
                }
              />
            )}
          />
          <FileTreeNotes bridge={bridge} view={view} />
        </>
      );
  }
}

/**
 * The project files explorer (`_uiux.md` S3): a lazy tree on the left and the viewer on the
 * right, over a project checkout or worktree root (the Files app).
 */
export function FilesExplorer({ root, target, onOpenFile, unavailableAction }: FilesExplorerProps) {
  const locale = useLocale();

  const explorer = useFilesExplorer(root, target);
  const { bridge, pane } = explorer;
  if (bridge.root.status === "unavailable") {
    return <FileTreeUnavailableState action={unavailableAction} />;
  }
  return (
    <div className="relative flex min-h-0 flex-1 flex-col" onKeyDown={explorer.onKeyDown}>
      <ResizablePanelGroup
        orientation="horizontal"
        className="min-h-0 flex-1"
        data-testid="files-explorer"
      >
        <ResizablePanel
          defaultSize={280}
          minSize={180}
          maxSize="60%"
          style={{ overflow: "hidden" }}
        >
          <div className="flex h-full min-h-0 flex-col bg-sunken">
            <ExplorerHead root={root} explorer={explorer} />
            {/* Both panes stay mounted, so switching keeps the tree and the last search. */}
            <div className={pane === "files" ? "flex min-h-0 flex-1 flex-col" : "hidden"}>
              <TreeBody root={root} explorer={explorer} onOpenFile={path => onOpenFile(path)} />
            </div>
            <div className={pane === "search" ? "flex min-h-0 flex-1 flex-col" : "hidden"}>
              <FilesSearchPane
                root={root}
                focusToken={explorer.searchFocus}
                onOpenMatch={onOpenFile}
              />
            </div>
          </div>
        </ResizablePanel>
        <ResizableHandle aria-label={m.files_resize_file_tree({}, { locale })} />
        <ResizablePanel minSize={240} style={{ overflow: "hidden" }}>
          <div className="flex h-full min-h-0 flex-col" data-testid="file-viewer">
            <FileViewerPane
              root={root}
              target={target}
              onRevealInTree={explorer.revealSelection}
              onRevealFolder={explorer.revealFolder}
              onRefreshTree={bridge.refresh}
              onOpenFile={path => onOpenFile(path)}
            />
          </div>
        </ResizablePanel>
      </ResizablePanelGroup>
      {explorer.goToFileOpen ? (
        <GoToFileBox
          root={root}
          recent={explorer.recent}
          onClose={explorer.closeGoToFile}
          onOpenFile={(path, line) => {
            explorer.showFiles();
            onOpenFile(path, line);
          }}
          onRevealFolder={explorer.revealFolder}
        />
      ) : null}
    </div>
  );
}
