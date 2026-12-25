import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { hasMultipleLabelSections } from "../../lib/session-list-label-occurrence";
import { use } from "react";
import { cn, foldSearchText } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { useOptionalUpgradeSheetActions } from "@/systems/account";

import { SessionListGroupSelectionContext } from "../../contexts/session-list-group-selection-context-value";
import { type ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import {
  useSessionListFolderLayout,
  type SessionFolderDialogState,
} from "../../hooks/use-session-list-folder-layout";
import { usePublishSessionListGroupRows } from "../../hooks/use-session-list-group-rows";
import { useSessionListComputerView } from "../../hooks/use-session-list-computer-view";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionListViewModel } from "../../hooks/use-session-list-view";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import { sessionListGroupRank } from "../../lib/session-list-group-rows";
import { threadVisibleOrder } from "../../lib/session-list-threads";
import { useSessionListContextThreads } from "../../hooks/use-subagent-context-sessions";
import type { SessionThreadFoldSet, SessionSubagentFolds } from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, WorkspaceFolderPayload } from "../../types";
import { SessionFolderDialogs } from "./session-folder-dialogs";
import { SessionListSingleBody } from "./session-list-body";
import {
  SessionListComputerNote,
  SessionListComputerStateNotice,
} from "./session-list-computer-note";

export interface SessionListComputerBodyProps {
  source: ComputerSessionsSource;
  /** Controlled search string from the parent SessionList. */
  search: string;
  /** True when the window is scoped to this single computer (no section header). */
  scoped: boolean;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  onOpenComputerDetails?: (computerId: string) => void;
  /** External create-project-folder trigger from the section header's `+` menu (`F3`). */
  projectFolderDialog?: SessionFolderDialogState<WorkspaceFolderPayload>;
  onProjectFolderDialogChange?: (state: SessionFolderDialogState<WorkspaceFolderPayload>) => void;
  /** Position of this computer section within the window for cross-section selection order. */
  sectionRank?: number;
  /** Active worktree filter forwarded from the parent list view. */
  worktreeId?: string;
  /** Authoritative parent label sources (including per-profile facet denials) from `useSessionListComputers`. */
  labelSources?: SessionLabelSourcesModel;
}

function isEmptyOnlineComputer(input: {
  filtering: boolean;
  source: ComputerSessionsSource;
  view: SessionListViewModel;
  threadCount: number;
  folderCount: number;
}): boolean {
  const { filtering, source, view, threadCount, folderCount } = input;
  return (
    !filtering &&
    source.read === "ok" &&
    source.count === 0 &&
    !view.groupsLoading &&
    view.groups.length === 0 &&
    threadCount === 0 &&
    folderCount === 0
  );
}

/**
 * One computer's body inside either a Separate section (`F7`) or a Scoped window (`F8`).
 * Non-row states render their status notice without issuing catalog reads (`C7`).
 */
export function SessionListComputerBody(props: SessionListComputerBodyProps) {
  const { source, testIdPrefix, onOpenComputerDetails } = props;
  const upgradeSheet = useOptionalUpgradeSheetActions();

  if (source.read !== "ok" && source.read !== "offline") {
    return (
      <SessionListComputerStateNotice
        computerId={source.key}
        name={source.name}
        onOpenDetails={onOpenComputerDetails ? () => onOpenComputerDetails(source.key) : undefined}
        onRetry={source.retry}
        onUpgrade={upgradeSheet ? () => upgradeSheet.openUpgradeSheet() : undefined}
        read={source.read}
        testIdPrefix={testIdPrefix}
      />
    );
  }

  return <SessionListComputerLiveBody {...props} />;
}

/**
 * Mounted only for `ok` and `offline` computers so each open section owns one
 * `useSessionListView({ computerId })` hook cleanly without loops (`F5`, `F7`).
 */
function SessionListComputerLiveBody({
  source,
  search,
  scoped,
  collapsedThreads,
  subagentThreads,
  currentSessionId,
  onThreadBranchChange,
  onSelectSession,
  onNewSession,
  sessionActions,
  testIdPrefix,
  projectFolderDialog: externalProjectDialog,
  onProjectFolderDialogChange,
  sectionRank = 0,
  worktreeId,
  labelSources,
}: SessionListComputerBodyProps) {
  const locale = useLocale();

  const { offline, readOnly, computerView, bodyView, listedSessions, dialogState } =
    useSessionListComputerView({ source, search, scoped, worktreeId, labelSources });
  const parentGroupSelection = use(SessionListGroupSelectionContext);
  const filtering = search.trim() !== "";
  const projectFolderDialog = externalProjectDialog ?? dialogState.projectFolderDialog;
  const setProjectFolderDialog = onProjectFolderDialogChange ?? dialogState.setProjectFolderDialog;

  const { listed, threads } = useSessionListContextThreads(listedSessions, {
    search,
    shelf: computerView.shelf,
    filtering: computerView.filtering,
  });
  const folders = useSessionListFolderLayout(computerView, threads, filtering);
  // Groups and label sections publish their own rows; a flat computer publishes its catalog.
  const grouped = computerView.groupBy !== "none" || hasMultipleLabelSections(bodyView);
  usePublishSessionListGroupRows(
    !grouped && !readOnly ? parentGroupSelection?.rows : undefined,
    `computer:${source.key}`,
    {
      rank: sessionListGroupRank([sectionRank]),
      computerId: source.key,
      sessions: listed,
      visibleOrder: threadVisibleOrder(folders.visibleThreads, collapsedThreads),
      pair: computerView.pair ?? null,
    }
  );

  const handleSelectSession = (session: SessionListTarget) => {
    onSelectSession(
      isRemoteComputerId(source.key) ? { ...session, computerId: source.key } : session
    );
  };
  const handleNewSession = (options?: SessionCreateOpenOptions) => {
    onNewSession({
      ...options,
      computerId: options?.computerId ?? source.key,
      fixedComputer: options?.fixedComputer ?? true,
    });
  };

  const empty = isEmptyOnlineComputer({
    filtering,
    source,
    view: computerView,
    threadCount: threads.length,
    folderCount: folders.sections?.folders.length ?? 0,
  });

  return (
    <div
      className={cn("flex flex-col gap-1", offline && "opacity-70")}
      data-testid={`${testIdPrefix}-computer-${source.key}-body`}
    >
      {empty ? (
        <SessionListComputerNote testId={`${testIdPrefix}-computer-${source.key}-empty`}>
          {m.session_sidebar_no_sessions_on({}, { locale })} {source.name}{" "}
          {m.session_sidebar_yet({}, { locale })}
        </SessionListComputerNote>
      ) : (
        <SessionListSingleBody
          collapsedThreads={collapsedThreads}
          currentSessionId={currentSessionId}
          embedded
          filtering={filtering}
          folders={folders}
          normalizedFilter={foldSearchText(search.trim())}
          onNewSession={handleNewSession}
          onProjectFolderDialog={setProjectFolderDialog}
          onSelectSession={handleSelectSession}
          onThreadBranchChange={onThreadBranchChange}
          pinnedSection={null}
          rankPrefix={[sectionRank]}
          readOnly={readOnly}
          selection={readOnly ? undefined : parentGroupSelection?.selection}
          selectionDrag={readOnly ? undefined : parentGroupSelection?.drag}
          sessionActions={sessionActions}
          subagentThreads={subagentThreads}
          testIdPrefix={`${testIdPrefix}-${source.key}`}
          threads={threads}
          view={bodyView}
        />
      )}
      <SessionListComputerDialogs
        folders={folders}
        projectLayout={computerView.projectFolders?.layout}
        projectFolderDialog={projectFolderDialog}
        setProjectFolderDialog={setProjectFolderDialog}
      />
    </div>
  );
}

function SessionListComputerDialogs({
  folders,
  projectLayout,
  projectFolderDialog,
  setProjectFolderDialog,
}: {
  folders: ReturnType<typeof useSessionListFolderLayout>;
  projectLayout?: NonNullable<SessionListViewModel["projectFolders"]>["layout"];
  projectFolderDialog: SessionFolderDialogState<WorkspaceFolderPayload>;
  setProjectFolderDialog: (state: SessionFolderDialogState<WorkspaceFolderPayload>) => void;
}) {
  const layout = folders.layout;
  return (
    <>
      {layout ? (
        <SessionFolderDialogs
          onClose={() => folders.setDialog(null)}
          onCreate={layout.createFolder}
          onDelete={layout.deleteFolder}
          onRename={layout.renameFolder}
          state={folders.dialog}
        />
      ) : null}
      {projectLayout ? (
        <SessionFolderDialogs
          holds="projects"
          onClose={() => setProjectFolderDialog(null)}
          onCreate={projectLayout.createFolder}
          onDelete={projectLayout.deleteFolder}
          onRename={projectLayout.renameFolder}
          state={projectFolderDialog}
        />
      ) : null}
    </>
  );
}
