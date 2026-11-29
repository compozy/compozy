import { Button, Empty, toast } from "@compozy/ui";
import { AlertCircle, FolderOpen, TerminalSquare } from "@compozy/ui/icons";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { remoteRejectionMessage } from "@/lib/remote-error-copy";
import { ComputerChip, toComputerView } from "@/systems/computers";
import { parsePositiveDurationMilliseconds } from "@/systems/settings";
import {
  TerminalApiError,
  TerminalJournalPanel,
  TerminalRecordingPlayer,
  TerminalRecordingSkeleton,
  TerminalStoreProvider,
  TerminalWindowApp,
  TerminalWindowSkeleton,
} from "@/systems/terminal";

import type { OsDesktopRuntimeStore } from "../../lib/os-types";
import { useDesktop } from "../../hooks/use-desktop";
import { useTerminalHostShortcut } from "../../hooks/use-terminal-host-shortcut";
import { useTerminalProjectDestinations } from "../../hooks/use-terminal-launcher";
import { matchTerminalInstance } from "../../lib/app-catalog";
import { useTerminalWindowControllerState } from "./hooks/use-terminal-window-controller-state";
import { TerminalAggregateLocation } from "./terminal-aggregate-location";
import { useTerminalWindowHostActions } from "./hooks/use-terminal-window-host-actions";
import {
  TerminalWindowControllerContext,
  useTerminalWindowControllerContext,
} from "./hooks/use-terminal-window-context";

function mostRecentSession(state: OsDesktopRuntimeStore, currentWindowId: string) {
  for (const id of state.client?.focusOrder ?? []) {
    const candidate = state.windows[id];
    if (id !== currentWindowId && candidate?.app === "session" && candidate.instanceKey) {
      return { id, sessionId: candidate.instanceKey };
    }
  }
  return null;
}

function sessionWindowId(state: OsDesktopRuntimeStore, sessionId: string): string | null {
  for (const [id, window] of Object.entries(state.windows)) {
    if (window.app === "session" && window.instanceKey === sessionId) return id;
  }
  return null;
}

export function TerminalWindow({ windowId }: { windowId: string }) {
  return (
    <TerminalStoreProvider>
      <TerminalWindowController windowId={windowId} />
    </TerminalStoreProvider>
  );
}

function TerminalWindowController({ windowId }: { windowId: string }) {
  const controller = useTerminalWindowControllerState(windowId);
  return (
    <ComputerScopeContext value={controller.computerId}>
      <TerminalWindowControllerContext value={controller}>
        <TerminalWindowLoadBoundary windowId={windowId} />
      </TerminalWindowControllerContext>
    </ComputerScopeContext>
  );
}

function TerminalWindowLoadBoundary({ windowId }: { windowId: string }) {
  const {
    aggregate,
    catalog,
    coordinator,
    inputRequests,
    pathname,
    profile,
    viewer,
    workspace,
    workspaceId,
  } = useTerminalWindowControllerContext();
  if (aggregate) {
    return (
      <TerminalAggregateLocation
        catalog={aggregate.catalog}
        coordinator={coordinator}
        profile={profile.destination}
        readOnly={profile.aggregate}
        rememberedWorkspaceId={workspace.rememberedWorkspace?.id}
        requestedId={matchTerminalInstance(pathname)}
        viewer={viewer}
        windowId={windowId}
        workspaces={workspace.workspaces}
        worktrees={aggregate.worktrees}
      />
    );
  }
  if (workspaceId === "") {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty className="max-w-md" icon={FolderOpen} title="Choose a project to use Terminal" />
      </div>
    );
  }
  if (catalog.isPending || inputRequests.isPending) {
    return <TerminalWindowSkeleton label="Loading terminals" />;
  }
  const error = catalog.error ?? inputRequests.error;
  if (error) {
    const retry = catalog.error ? catalog.refetch : inputRequests.refetch;
    return <TerminalWindowError error={error} retry={retry} title="Couldn't load Terminal" />;
  }
  return <TerminalWindowLoaded windowId={windowId} />;
}

/** Wires a resolved window to process controls while preserving its data binding on retarget and new tabs. */
function TerminalWindowLoaded({ windowId }: { windowId: string }) {
  const activeSessionWindowId = useDesktop(state => mostRecentSession(state, windowId)?.id ?? null);
  const activeSessionId = useDesktop(
    state => mostRecentSession(state, windowId)?.sessionId ?? null
  );
  const {
    answer,
    catalog,
    close,
    computerId,
    coordinator,
    create,
    createRequested,
    isRemote,
    remoteComputer,
    windowedTerminalIds,
    inputRequests,
    resolvedInputRequests,
    manager,
    pathname,
    profile,
    recordings,
    reject,
    unlockJournal,
    settings,
    stop,
    stopRecording,
    wait,
    viewerId,
    viewerToken,
    viewerWorkspaceId,
    viewer,
    projectLabel,
    retargetSearch,
    workspaceId,
  } = useTerminalWindowControllerContext();
  const openTerminal = isRemote
    ? () => create.mutate(null)
    : viewer
      ? () => create.mutate(viewer)
      : undefined;
  // New offers the project's ready worktrees; a remote computer or an all-profiles read has none.
  const newTerminalWorktrees = useTerminalProjectDestinations(isRemote ? null : workspaceId, {
    enabled: !profile.aggregate,
  }).flatMap(destination =>
    destination.worktreeId === null
      ? []
      : [{ id: destination.worktreeId, label: destination.label }]
  );
  // Another terminal beside this one: a fresh window opens as the tab right after this one.
  // `new` marks deliberate creation, so the resolver there opens a fresh terminal instead of
  // adopting a windowless running one. `worktree` names where that terminal starts.
  const openTerminalTabIn = (worktreeId: string | null) => {
    void coordinator.userOpen({
      app: "terminal",
      forceNewInstance: true,
      afterWindowId: windowId,
      route: {
        pathname: "/terminal",
        search: {
          ...retargetSearch,
          new: "1",
          ...(worktreeId === null ? {} : { worktree: worktreeId }),
        },
      },
    });
  };
  const retargetTerminal = (terminalId: string) => {
    void coordinator.userRetarget(windowId, {
      app: "terminal",
      instanceKey: terminalId,
      route: { pathname: `/terminal/${encodeURIComponent(terminalId)}`, search: retargetSearch },
    });
  };
  const actions = useTerminalWindowHostActions({
    coordinator,
    getActiveSessionId: () => mostRecentSession(manager.getState(), windowId)?.sessionId ?? null,
    activateSession: sessionId => {
      const target = sessionWindowId(manager.getState(), sessionId);
      if (target) void coordinator.userActivateWindow(target);
    },
    hasActiveSession: activeSessionWindowId !== null && activeSessionId !== null,
    openTerminal,
    openTerminalRefusal: create.refusal,
    retargetTerminal,
    openTerminalTab: () => openTerminalTabIn(null),
    openTerminalTabIn,
    newTerminalWorktrees,
    // The mutation's own onError still toasts the refusal; the window only needs the outcome.
    close: terminalId =>
      close.mutateAsync(terminalId).then(
        () => true,
        () => false
      ),
    closePending: close.isPending,
    stop: terminalId => stop.mutate(terminalId),
    wait: terminalId => wait.mutate(terminalId),
    stopRecording: terminalId => stopRecording.mutate(terminalId),
    answer: (request, value) => answer.mutate({ request, value }),
    reject: request => reject.mutate(request),
  });

  const isHostShortcut = useTerminalHostShortcut();
  const requestedId = matchTerminalInstance(pathname);
  const terminals = catalog.data ?? [];
  const terminalSettings = settings.data?.config.terminal;

  if (requestedId === null && create.completedTerminal) {
    const terminal = create.completedTerminal;
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty
          action={
            <Button onClick={() => retargetTerminal(terminal.id)} type="button" variant="primary">
              Open terminal
            </Button>
          }
          className="max-w-md"
          icon={TerminalSquare}
          title="Terminal ready"
        />
      </div>
    );
  }

  return (
    <TerminalWindowApp
      hostChrome
      actions={actions}
      computerId={computerId}
      createIntent={createRequested}
      detachedTtl={terminalSettings?.detached_ttl}
      exitRetentionMs={parsePositiveDurationMilliseconds(terminalSettings?.exit_retention)}
      headerStatusExtra={
        remoteComputer ? <ComputerChip computer={toComputerView(remoteComputer)} /> : undefined
      }
      inputRequestTitles={new Map(terminals.map(terminal => [terminal.id, terminal.title]))}
      inputRequests={inputRequests.data ?? []}
      isHostShortcut={isHostShortcut}
      resolvedInputRequests={resolvedInputRequests}
      journal={
        <TerminalWindowJournal openTerminal={openTerminal} retargetTerminal={retargetTerminal} />
      }
      limit={terminalSettings?.max_per_workspace}
      recordings={recordings}
      onViewJournal={unlockJournal}
      profile={profile.destination}
      projectLabel={projectLabel}
      readOnly={profile.aggregate}
      requestedTerminalId={requestedId}
      resolveReady={catalog.isFetchedAfterMount}
      terminals={terminals}
      viewerId={viewerId}
      viewerToken={viewerToken}
      viewerWorkspaceId={viewerWorkspaceId}
      windowedTerminalIds={windowedTerminalIds}
      workspaceId={workspaceId}
    />
  );
}

function TerminalWindowJournal({
  openTerminal,
  retargetTerminal,
}: {
  openTerminal?: () => void;
  retargetTerminal: (terminalId: string) => void;
}) {
  const {
    journal,
    journalUnlocked,
    journalChips,
    profile,
    replay,
    selectedCommandId,
    setJournalChips,
    setReplay,
    setSelectedCommandId,
    settings,
  } = useTerminalWindowControllerContext();
  // The host keeps this panel mounted while it is hidden, and nobody has opened a journal that is
  // still locked: it reads nothing and has nothing to show yet.
  if (!journalUnlocked) return null;
  if (journal.error && replay === null) {
    return (
      <TerminalWindowError
        error={journal.error}
        retry={journal.refetch}
        title="Couldn't load the journal"
      />
    );
  }
  const canCopyCommand =
    typeof navigator !== "undefined" &&
    navigator.clipboard !== undefined &&
    typeof navigator.clipboard.writeText === "function";
  return (
    <TerminalJournalPanel
      chips={journalChips}
      entries={journal.data?.pages.flatMap(page => page.entries) ?? []}
      hasMore={journal.hasNextPage}
      isLoadingMore={journal.isFetchingNextPage}
      loading={journal.isPending}
      onCopyCommand={
        canCopyCommand
          ? command =>
              void navigator.clipboard.writeText(command).catch(() => toast.error("Copy failed"))
          : undefined
      }
      onFiltersChange={setJournalChips}
      onLoadMore={() => void journal.fetchNextPage()}
      onOpenNewTerminal={openTerminal}
      onOpenTerminal={retargetTerminal}
      onReplay={(_recordingId, entry) => {
        if (!entry.recording) return;
        setSelectedCommandId(entry.command_id);
        setReplay({ id: entry.recording, profile: entry.profile_name, title: entry.command });
      }}
      onSelectedCommandIdChange={setSelectedCommandId}
      replay={
        replay === null ? undefined : (
          <TerminalWindowReplay
            retentionDays={settings.data?.config.terminal.recording_retention_days}
          />
        )
      }
      selectedCommandId={selectedCommandId}
      showOwner={profile.aggregate}
    />
  );
}

function TerminalWindowReplay({ retentionDays }: { retentionDays?: number }) {
  const { recording, replay, setReplay } = useTerminalWindowControllerContext();
  const isHostShortcut = useTerminalHostShortcut();
  if (replay === null) return null;
  if (recording.isPending) {
    return <TerminalRecordingSkeleton />;
  }
  if (recording.error) {
    return (
      <TerminalWindowError
        error={recording.error}
        retry={recording.refetch}
        title="Couldn't load the recording"
      />
    );
  }
  return (
    <TerminalRecordingPlayer
      isHostShortcut={isHostShortcut}
      onOpenJournal={() => setReplay(null)}
      recordingId={replay.id}
      retentionNote={retentionDays === undefined ? undefined : `Kept for ${retentionDays} days`}
      source={recording.data ?? ""}
      title={replay.title}
    />
  );
}

function TerminalWindowError({
  error,
  retry,
  title,
}: {
  error: unknown;
  retry: () => Promise<unknown>;
  title: string;
}) {
  const description =
    error instanceof TerminalApiError
      ? remoteRejectionMessage(error.code, error.message, error.details)
      : error instanceof Error
        ? error.message
        : undefined;
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
      <Empty
        action={
          <Button onClick={() => void retry()} size="sm" type="button" variant="secondary">
            Retry
          </Button>
        }
        className="max-w-md"
        description={description}
        icon={AlertCircle}
        title={title}
      />
    </div>
  );
}
