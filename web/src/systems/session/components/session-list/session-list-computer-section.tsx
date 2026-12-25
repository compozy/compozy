import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Ban, RefreshCw, WifiOff } from "@compozy/ui/icons";
import { QueryClientContext } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";
import { useContext, useState } from "react";

import { Button, Spinner, cn, toast } from "@compozy/ui";

import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { ComputerPlatformIcon, computerRegistryKeys, patchComputer } from "@/systems/computers";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import { useComputerSectionSearch } from "../../hooks/use-computer-section-search";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { getSessionDropCrossComputerReason } from "../../hooks/use-session-list-dnd";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionFolderDialogState } from "../../hooks/use-session-list-folder-layout";
import { useSessionSidebarState } from "../../hooks/use-session-sidebar-state";
import type { SessionCreateOpenOptions } from "../../lib/session-create-target";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import type { SessionListGroupBy } from "../../lib/session-list-preferences";
import type { SessionListShelf } from "../../lib/session-list-shelf";
import { sessionDragComputerStore } from "../../lib/session-row-ref";
import {
  computerFoldKey,
  resolveComputerSectionFold,
  type SessionSubagentFolds,
  type SessionThreadFoldSet,
} from "../../lib/session-sidebar-scope";
import type { SessionThreadBranchChange } from "../../lib/session-thread-branch";
import type { SessionListTarget, WorkspaceFolderPayload } from "../../types";
import { SessionListComputerBody } from "./session-list-computer-body";
import { SessionListComputerNote } from "./session-list-computer-note";
import { SessionListCreateMenu } from "./session-list-create-menu";
import { SessionListGroupToggle } from "./session-list-group-toggle";
import type { SessionListFilters } from "../../types";

export interface SessionListComputerSectionProps {
  source: ComputerSessionsSource;
  groupBy: SessionListGroupBy;
  search: string;
  scope?: DataScope | null;
  localLens?: ProfileScopeParams;
  shelf?: SessionListShelf;
  showAutomation?: boolean;
  /** The Filter's value facets, as `sessionListFacetParams` maps them. */
  filterParams?: SessionListFilters;
  collapsedThreads: SessionThreadFoldSet;
  subagentThreads: SessionSubagentFolds;
  currentSessionId?: string;
  onThreadBranchChange: SessionThreadBranchChange;
  onSelectSession: (session: SessionListTarget) => void;
  onNewSession: (options?: SessionCreateOpenOptions) => void;
  sessionActions: SessionLifecycleActionHandlers;
  testIdPrefix: string;
  onOpenComputerDetails?: (computerId: string) => void;
  sectionRank?: number;
  worktreeId?: string;
  /** Authoritative parent label sources (including per-profile facet denials) from `useSessionListComputers`. */
  labelSources?: SessionLabelSourcesModel;
  /** Active label filter/sort view for translating section search counts and probes (`#669`). */
  labelView?: SessionLabelViewState;
}

function defaultComputerFolded(source: ComputerSessionsSource): boolean {
  if (source.read === "offline" || source.read === "offline_empty") return true;
  if (source.read === "ok" && source.count === 0) return true;
  return false;
}

function computerDetail(source: ComputerSessionsSource) {
  if (!source.detail || source.detail === source.name) return null;
  const offline = source.read === "offline" || source.read === "offline_empty";
  const quiet = offline || source.read === "needs_pro";
  return (
    <>
      {offline ? (
        <WifiOff
          aria-hidden="true"
          className="size-3.5 shrink-0 text-subtle @[224px]/computer:hidden"
        />
      ) : null}
      <bdi
        className={cn(
          "min-w-0 flex-1 truncate text-eyebrow",
          (offline || source.read === "ok") && "@max-[224px]/computer:sr-only",
          source.read === "incompatible" || source.read === "denied"
            ? "text-warning"
            : quiet
              ? "text-faint"
              : "text-subtle"
        )}
      >
        {source.detail}
      </bdi>
    </>
  );
}

function ComputerSectionAction({
  source,
  groupBy,
  onNewSession,
  onNewProjectFolder,
  testId,
}: {
  source: ComputerSessionsSource;
  groupBy: SessionListGroupBy;
  onNewSession: () => void;
  onNewProjectFolder?: () => void;
  testId: string;
}) {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const [reconnecting, setReconnecting] = useState(false);

  if (source.read === "connecting") {
    return <Spinner className="ms-auto me-1.5 size-3 text-faint" />;
  }
  if (source.read === "offline" || source.read === "offline_empty") {
    return (
      <Button
        className="size-6 shrink-0 p-0 @[320px]/computer:w-auto @[320px]/computer:px-2"
        aria-label={m.session_sidebar_reconnect({}, { locale })}
        title={m.session_sidebar_reconnect({}, { locale })}
        disabled={reconnecting}
        onClick={() => {
          if (!isRemoteComputerId(source.key)) return;
          setReconnecting(true);
          void patchComputer(source.key, { enabled: true })
            .then(() => queryClient?.invalidateQueries({ queryKey: computerRegistryKeys.all }))
            .catch(err => {
              toast.error(
                err instanceof Error
                  ? err.message
                  : m.session_sidebar_failed_to_reconnect_computer({}, { locale })
              );
            })
            .finally(() => setReconnecting(false));
        }}
        size="xs"
        type="button"
        variant="secondary"
      >
        <RefreshCw
          aria-hidden="true"
          className={cn("size-3", reconnecting && "app-motion-safe:animate-spin")}
        />
        <span className="hidden @[320px]/computer:inline">
          {m.session_sidebar_reconnect({}, { locale })}
        </span>
      </Button>
    );
  }
  if (source.read !== "ok" || !source.canCreate) return null;
  const canCreateProjectFolder = groupBy === "project" && onNewProjectFolder !== undefined;
  return (
    <SessionListCreateMenu
      className="size-6 text-subtle"
      folderLabel={m.session_sidebar_new_project_folder({}, { locale })}
      label={{
        session: m.session_sidebar_new_session_on_name({ name: source.name }, { locale }),
        menu: m.session_sidebar_new_session_or_project_folder_on_name(
          { name: source.name },
          { locale }
        ),
      }}
      newFolderUnavailable={
        canCreateProjectFolder
          ? null
          : m.session_sidebar_group_by_project_to_add_folders({}, { locale })
      }
      onNewFolder={canCreateProjectFolder ? onNewProjectFolder : undefined}
      onNewSession={onNewSession}
      size="icon-xs"
      testId={testId}
      variant="quiet"
    />
  );
}

/**
 * One computer section in Separate mode (`F7`, `N10`, `C6`–`C9`, `S1`–`S6`).
 * Folded sections never mount `SessionListComputerBody`, so they cost at most one facets read (`C7`).
 */
export function SessionListComputerSection({
  source: rawSource,
  groupBy,
  search,
  scope = null,
  localLens,
  shelf = "active",
  showAutomation = false,
  filterParams,
  collapsedThreads,
  subagentThreads,
  currentSessionId,
  onThreadBranchChange,
  onSelectSession,
  onNewSession,
  sessionActions,
  testIdPrefix,
  onOpenComputerDetails,
  sectionRank = 0,
  worktreeId,
  labelSources,
  labelView,
}: SessionListComputerSectionProps) {
  const locale = useLocale();

  const sidebar = useSessionSidebarState();
  const dragComputer = useSelector(
    sessionDragComputerStore,
    snapshot => snapshot.context.sourceComputerId
  );
  const [hoverRefused, setHoverRefused] = useState(false);
  const [projectFolderDialog, setProjectFolderDialog] =
    useState<SessionFolderDialogState<WorkspaceFolderPayload>>(null);

  const filtering = search.trim() !== "";
  const searchState = useComputerSectionSearch({
    source: rawSource,
    scope,
    localLens,
    search,
    shelf,
    showAutomation,
    filterParams,
    worktreeId,
    labelView,
    labelSources,
  });
  const source = searchState.source;
  if (searchState.hidden) return null;

  const foldKey = computerFoldKey(source.key);
  const defaultFolded = defaultComputerFolded(source);
  const collapsed = resolveComputerSectionFold({
    flag: sidebar.groupFlag(foldKey),
    foldAll: sidebar.foldAll,
    defaultFolded,
    filtering,
  });

  const toggle = () => {
    if (!filtering) sidebar.toggleGroup(foldKey, defaultFolded);
  };

  const draggingFromOtherComputer =
    dragComputer !== null && normalizeComputerId(dragComputer) !== normalizeComputerId(source.key);
  const refused = hoverRefused && draggingFromOtherComputer;
  const testId = `${testIdPrefix}-computer-${source.key}`;

  return (
    <section
      className={cn(
        "@container/computer flex min-w-0 shrink-0 flex-col",
        refused && "cursor-not-allowed bg-surface-2/60"
      )}
      data-collapsed={collapsed ? "true" : undefined}
      data-computer-section={source.key}
      data-testid={testId}
      onDragLeave={event => {
        if (!event.currentTarget.contains(event.relatedTarget as Node | null)) {
          setHoverRefused(false);
        }
      }}
      onDragOver={event => {
        if (!draggingFromOtherComputer) return;
        event.preventDefault();
        event.dataTransfer.dropEffect = "none";
        if (!hoverRefused) setHoverRefused(true);
      }}
      onDrop={() => setHoverRefused(false)}
    >
      <div className="sticky top-0 z-10 grid min-w-0 grid-cols-[minmax(0,1fr)_minmax(1.5rem,auto)] items-center gap-1 bg-sunken py-1 pe-1">
        <SessionListGroupToggle
          collapsed={collapsed}
          count={searchState.headerCount}
          sectionIcon={
            <ComputerPlatformIcon
              iconKind={source.computer.iconKind}
              platform={source.computer.platform}
            />
          }
          identity={
            <bdi className="min-w-0 truncate text-item-title font-semibold text-fg">
              {source.name}
            </bdi>
          }
          title={
            source.detail && source.detail !== source.name
              ? [source.name, source.detail].join(" · ")
              : source.name
          }
          detail={computerDetail(source)}
          leading={{ needsYou: source.needsYou, working: source.working, slot: "session-group" }}
          onToggle={toggle}
          testId={`${testId}-toggle`}
        />
        <ComputerSectionAction
          groupBy={groupBy}
          onNewProjectFolder={
            source.canOperate && groupBy === "project"
              ? () => {
                  if (collapsed) sidebar.toggleGroup(foldKey, defaultFolded);
                  setProjectFolderDialog({ kind: "create" });
                }
              : undefined
          }
          onNewSession={() => onNewSession({ computerId: source.key, fixedComputer: true })}
          source={source}
          testId={testId}
        />
      </div>
      {refused ? (
        <SessionListComputerNote icon={Ban} testId={`${testId}-drop-refused`}>
          {getSessionDropCrossComputerReason({}, { locale })}
        </SessionListComputerNote>
      ) : null}
      {filtering && source.read === "offline" ? (
        <SessionListComputerNote icon={WifiOff} testId={`${testId}-offline-search-note`}>
          {m.session_sidebar_matches_from_the_rows_seen_before_it_went({}, { locale })}
        </SessionListComputerNote>
      ) : null}
      {collapsed ? null : (
        <div className="min-w-0 pb-2">
          <SessionListComputerBody
            collapsedThreads={collapsedThreads}
            currentSessionId={currentSessionId}
            onNewSession={onNewSession}
            onOpenComputerDetails={onOpenComputerDetails}
            onProjectFolderDialogChange={setProjectFolderDialog}
            onSelectSession={onSelectSession}
            onThreadBranchChange={onThreadBranchChange}
            projectFolderDialog={projectFolderDialog}
            scoped={false}
            search={search}
            sectionRank={sectionRank}
            sessionActions={sessionActions}
            source={source}
            subagentThreads={subagentThreads}
            testIdPrefix={testIdPrefix}
            worktreeId={worktreeId}
            labelSources={labelSources}
          />
        </div>
      )}
    </section>
  );
}
