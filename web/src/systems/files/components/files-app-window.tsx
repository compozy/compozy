import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  CodeHighlightPoolProvider,
  Empty,
  SkeletonRegion,
  useTopbarSlot,
} from "@compozy/ui";
import { Archive, FolderTree, FolderX, Plus } from "@compozy/ui/icons";
import { createCodeHighlightWorker } from "@compozy/ui/lib/code-highlight-worker";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { ComputerChip, findComputerById, toComputerView, useComputers } from "@/systems/computers";

import { useFilesAppWindow } from "../hooks/use-files-app-window";
import { useFilesHistoryInput } from "../hooks/use-files-history-input";
import { FilesProjectSwitcher, FilesRootPicker } from "./files-app-pickers";
import { FilesExplorer } from "./files-explorer";
import { FilesHistoryButtons } from "./files-history-buttons";
import { FilesTreeSkeleton } from "./files-tree-skeleton";

export interface FilesAppWindowProps {
  /** The window's project; one Files window per project (US-002.AC-5). */
  workspaceId: string;
  /** Optional computer scope (defaults to ambient `ComputerScopeContext`). */
  computerId?: ComputerId;
  /** Re-roots this window at another project. */
  onSwitchProject: (workspaceId: string) => void;
}

const FILES_GLYPH = <FolderTree />;

/** `web/src/http.go` → `http.go`; a trailing separator never leaves an empty name. */
function fileBaseName(path: string): string {
  return path.split(/[\\/]/).filter(Boolean).at(-1) ?? path;
}

/** The Files OS app (`_uiux.md` S6): project and root pickers over the shared explorer. */
export function FilesAppWindow({
  workspaceId,
  computerId: explicitComputerId,
  onSwitchProject,
}: FilesAppWindowProps) {
  const locale = useLocale();

  const computerId = useCurrentComputerId(explicitComputerId);
  const isRemote = isRemoteComputerId(computerId);
  const computers = useComputers({ enabled: isRemote });
  const remoteComputer = isRemote ? findComputerById(computers.computers, computerId) : undefined;
  const { status, projects, workspaceName, rootOptions, place } = useFilesAppWindow(
    workspaceId,
    computerId
  );
  const { target } = place;
  const historyInput = useFilesHistoryInput(place);

  // The head keeps the app's identity ("Files"); only the tab names the open file, else the project.
  const named = status === "ready" || status === "archived";
  useTopbarSlot({
    glyph: FILES_GLYPH,
    tabLabel: named ? (target ? fileBaseName(target.path) : workspaceName) : undefined,
    status: remoteComputer ? (
      <ComputerChip computer={toComputerView(remoteComputer, undefined, locale)} />
    ) : undefined,
    // The project and root follow the app identity in the head row.
    context: named ? (
      <div className="flex min-w-0 items-center gap-0.5" data-testid="files-app-pickers">
        <FilesProjectSwitcher
          workspaceId={workspaceId}
          workspaceName={workspaceName}
          projects={projects}
          onSwitch={onSwitchProject}
        />
        {status === "ready" ? (
          <FilesRootPicker
            options={rootOptions}
            worktreeId={place.worktreeId}
            onSelect={place.selectRoot}
          />
        ) : null}
      </div>
    ) : undefined,
  });

  if (status === "loading") {
    return (
      <SkeletonRegion
        label={m.files_loading_files_2({}, { locale })}
        className="px-2"
        data-testid="files-app-loading"
      >
        <FilesTreeSkeleton />
      </SkeletonRegion>
    );
  }
  if (status === "archived") {
    return (
      <Empty
        icon={Archive}
        title={m.files_project_archived({}, { locale })}
        description={m.files_unarchive_it_to_browse_its_files_again({}, { locale })}
        data-testid="files-app-archived"
      />
    );
  }
  if (status === "missing") {
    return (
      <Empty
        icon={FolderX}
        title={m.files_project_not_found({}, { locale })}
        description={m.files_it_was_removed_from_compozyos({}, { locale })}
        data-testid="files-app-missing"
      />
    );
  }
  const root = {
    kind: "workspace" as const,
    workspaceId,
    ...(isRemote ? { computerId } : {}),
    ...(place.worktreeId ? { worktreeId: place.worktreeId } : {}),
  };
  return (
    <CodeHighlightPoolProvider workerFactory={createCodeHighlightWorker}>
      <div className="flex h-full min-h-0 flex-col" data-testid="files-app" {...historyInput}>
        <FilesExplorer
          key={place.worktreeId ?? ""}
          root={root}
          target={target}
          // Go to file and Search open at a line, and Search seeds Find in file.
          onOpenFile={(path, line, find) => place.openFile({ path, line, find })}
          tabs={{
            tabs: place.tabs,
            restoreTop: place.restoreTop,
            onSelect: place.selectTab,
            onKeep: place.keepTab,
            onOpenInNewTab: path => place.openFile({ path, keep: true }),
            onClose: place.closeTabs,
            onScrolled: place.recordScroll,
          }}
          history={<FilesHistoryButtons place={place} />}
          unavailableAction={
            <Button
              type="button"
              variant="outline"
              size="sm"
              data-testid="files-switch-to-project-root"
              onClick={() => place.selectRoot(null)}
            >
              {m.files_switch_to_project_root({}, { locale })}
            </Button>
          }
        />
      </div>
    </CodeHighlightPoolProvider>
  );
}

/** The Files window with no project to show (US-002.EC-1). */
export function FilesAppNoProjects({ onAddProject }: { onAddProject: () => void }) {
  const locale = useLocale();

  useTopbarSlot({ glyph: FILES_GLYPH });
  return (
    <Empty
      icon={FolderTree}
      title={m.files_no_projects_yet({}, { locale })}
      description={m.files_add_a_project_to_browse_its_files({}, { locale })}
      action={
        <Button type="button" size="sm" onClick={onAddProject} data-testid="files-add-project">
          <Plus aria-hidden />
          {m.files_add_project({}, { locale })}
        </Button>
      }
      data-testid="files-app-no-projects"
    />
  );
}
