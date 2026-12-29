import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty, toast } from "@compozy/ui";
import { AlertCircle, FolderOpen, TerminalSquare } from "@compozy/ui/icons";

import type { ComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { remoteRejectionMessage } from "@/lib/remote-error-copy";
import { ComputerChip, toComputerView } from "@/systems/computers";
import { parsePositiveDurationMilliseconds } from "@/systems/settings";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";
import {
  TerminalApiError,
  TerminalJournalPanel,
  TerminalRecordingPlayer,
  TerminalRecordingSkeleton,
  TerminalStoreProvider,
  TerminalWindowApp,
  TerminalWindowSkeleton,
} from "@/systems/terminal";

import type { OsDesktopRuntimeStore, OsWindow } from "../../lib/os-types";
import { useDesktop } from "../../hooks/use-desktop";
import { useTerminalHostShortcut } from "../../hooks/use-terminal-host-shortcut";
import { useTerminalLauncherContext } from "../../hooks/use-terminal-launcher-sessions";
import { matchSessionInstance, matchTerminalInstance } from "../../lib/app-catalog";
import { sessionWindowRouteComputer } from "../../lib/session-window-identity";
import { runningTerminals } from "../../lib/terminal-launcher-model";
import { useTerminalWindowControllerState } from "./hooks/use-terminal-window-controller-state";
import { TerminalAggregateLocation } from "./terminal-aggregate-location";
import { useTerminalOwnerSession } from "./hooks/use-terminal-owner-session";
import { useTerminalWindowHostActions } from "./hooks/use-terminal-window-host-actions";
import {
  TerminalWindowControllerContext,
  useTerminalWindowControllerContext,
} from "./hooks/use-terminal-window-context";

function quoteSessionKey(window: OsWindow): string | null {
  if (window.app !== "session") return null;
  const sessionId = matchSessionInstance(window.route.pathname);
  return sessionId
    ? sessionRowKey({ sessionId, computerId: sessionWindowRouteComputer(window.route) })
    : null;
}

function mostRecentSessionKey(
  state: OsDesktopRuntimeStore,
  currentWindowId: string,
  computerId: ComputerId
) {
  for (const id of state.client?.focusOrder ?? []) {
    const candidate = state.windows[id];
    if (
      id === currentWindowId ||
      !candidate ||
      sessionWindowRouteComputer(candidate.route) !== computerId
    )
      continue;
    const sessionKey = quoteSessionKey(candidate);
    if (sessionKey) return sessionKey;
  }
  return null;
}

function sessionWindowId(state: OsDesktopRuntimeStore, sessionKey: string): string | null {
  for (const [id, window] of Object.entries(state.windows)) {
    if (quoteSessionKey(window) === sessionKey) return id;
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

/** The All projects launcher, with the questions and the sessions of the terminals it lists. */
function TerminalWindowLauncher({
  aggregate,
  windowId,
}: {
  aggregate: NonNullable<ReturnType<typeof useTerminalWindowControllerContext>["aggregate"]>;
  windowId: string;
}) {
  const { coordinator, pathname, profile, viewer, workspace } =
    useTerminalWindowControllerContext();
  const { requests, sessionTitles } = useTerminalLauncherContext({
    enabled: true,
    dataScope: { kind: "all" },
    terminals: runningTerminals(aggregate.catalog.data ?? []),
  });
  return (
    <TerminalAggregateLocation
      catalog={aggregate.catalog}
      coordinator={coordinator}
      profile={profile.destination}
      readOnly={profile.aggregate}
      rememberedWorkspaceId={workspace.rememberedWorkspace?.id}
      requestedId={matchTerminalInstance(pathname)}
      requests={requests}
      sessionTitles={sessionTitles}
      viewer={viewer}
      windowId={windowId}
      workspaces={workspace.workspaces}
      worktrees={aggregate.worktrees}
    />
  );
}

function TerminalWindowLoadBoundary({ windowId }: { windowId: string }) {
  const locale = useLocale();
  const { aggregate, catalog, inputRequests, workspaceId } = useTerminalWindowControllerContext();
  if (aggregate) return <TerminalWindowLauncher aggregate={aggregate} windowId={windowId} />;
  if (workspaceId === "") {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty
          className="max-w-md"
          icon={FolderOpen}
          title={m.shell_apps_choose_a_project_to_use_terminal({}, { locale })}
        />
      </div>
    );
  }
  if (catalog.isPending || inputRequests.isPending) {
    return <TerminalWindowSkeleton label={m.shell_apps_loading_terminals({}, { locale })} />;
  }
  const error = catalog.error ?? inputRequests.error;
  if (error) {
    const retry = catalog.error ? catalog.refetch : inputRequests.refetch;
    return (
      <TerminalWindowError
        error={error}
        retry={retry}
        title={m.shell_apps_couldnt_load_terminal({}, { locale })}
      />
    );
  }
  return <TerminalWindowLoaded windowId={windowId} />;
}

/** Wires a resolved window to process controls while preserving its data binding on retarget and new tabs. */
function TerminalWindowLoaded({ windowId }: { windowId: string }) {
  const locale = useLocale();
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
    recordingControl,
    wait,
    viewerId,
    viewerToken,
    viewerWorkspaceId,
    viewer,
    projectLabel,
    retargetSearch,
    workspaceId,
  } = useTerminalWindowControllerContext();
  const activeSessionKey = useDesktop(state => mostRecentSessionKey(state, windowId, computerId));
  const openTerminal = isRemote
    ? () => create.mutate(null)
    : viewer
      ? () => create.mutate(viewer)
      : undefined;
  const retargetTerminal = (terminalId: string) => {
    void coordinator.userRetarget(windowId, {
      app: "terminal",
      instanceKey: terminalId,
      route: { pathname: `/terminal/${encodeURIComponent(terminalId)}`, search: retargetSearch },
    });
  };
  const actions = useTerminalWindowHostActions({
    coordinator,
    getActiveSessionId: () => mostRecentSessionKey(manager.getState(), windowId, computerId),
    activateSession: sessionKey => {
      const target = sessionWindowId(manager.getState(), sessionKey);
      if (target) void coordinator.userActivateWindow(target);
    },
    hasActiveSession: activeSessionKey !== null,
    restartTerminal:
      openTerminal && !profile.aggregate && !create.isPending
        ? source =>
            create.restart(
              viewer,
              source,
              () => manager.getState().windows[windowId]?.instanceKey === source.terminalId
            )
        : undefined,
    openTerminal,
    openTerminalRefusal: create.refusal,
    retargetTerminal,
    // Another terminal beside this one, in the project root or a worktree New offers.
    newTab: {
      windowId,
      workspaceId,
      coordinator,
      retargetSearch,
      readsWorktrees: !isRemote,
      offersWorktrees: !profile.aggregate,
    },
    // The mutation's own onError still toasts the refusal; the window only needs the outcome.
    close: terminalId =>
      close.mutateAsync(terminalId).then(
        () => true,
        () => false
      ),
    closePending: close.isPending,
    stop: terminalId => stop.mutate(terminalId),
    wait: terminalId => wait.mutate(terminalId),
    computerId,
    recordingControl: (terminalId, action) => recordingControl.mutate({ terminalId, action }),
    recordingPending: recordingControl.isPending,
    answer: (request, value) => answer.mutate({ request, value }),
    reject: request => reject.mutate(request),
  });

  const isHostShortcut = useTerminalHostShortcut();
  const requestedId = matchTerminalInstance(pathname);
  const terminals = catalog.data ?? [];
  const owner = useTerminalOwnerSession(
    terminals.find(terminal => terminal.id === requestedId),
    computerId
  );
  const terminalSettings = settings.data?.config.terminal;

  if (requestedId === null && create.completedTerminal) {
    const terminal = create.completedTerminal;
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty
          action={
            <Button onClick={() => retargetTerminal(terminal.id)} type="button" variant="primary">
              {m.shell_apps_open_terminal({}, { locale })}
            </Button>
          }
          className="max-w-md"
          icon={TerminalSquare}
          title={m.shell_apps_terminal_ready({}, { locale })}
        />
      </div>
    );
  }

  return (
    <TerminalWindowApp
      hostChrome
      actions={actions}
      appearance={terminalSettings?.appearance}
      computerId={computerId}
      createIntent={createRequested}
      detachedTtl={terminalSettings?.detached_ttl}
      exitRetentionMs={parsePositiveDurationMilliseconds(terminalSettings?.exit_retention)}
      headerStatusExtra={
        remoteComputer ? (
          <ComputerChip computer={toComputerView(remoteComputer, undefined, locale)} />
        ) : undefined
      }
      inputRequestTitles={new Map(terminals.map(terminal => [terminal.id, terminal.title]))}
      inputRequests={inputRequests.data ?? []}
      isHostShortcut={isHostShortcut}
      resolvedInputRequests={resolvedInputRequests}
      journal={
        <TerminalWindowJournal openTerminal={openTerminal} retargetTerminal={retargetTerminal} />
      }
      limit={terminalSettings?.max_per_workspace}
      owner={owner}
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
  const locale = useLocale();
  const {
    catalog,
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
        title={m.shell_apps_couldnt_load_the_journal({}, { locale })}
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
              void navigator.clipboard
                .writeText(command)
                .catch(() => toast.error(m.shell_apps_copy_failed({}, { locale })))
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
      terminals={catalog.data}
    />
  );
}

function TerminalWindowReplay({ retentionDays }: { retentionDays?: number }) {
  const locale = useLocale();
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
        title={m.shell_apps_couldnt_load_the_recording({}, { locale })}
      />
    );
  }
  return (
    <TerminalRecordingPlayer
      isHostShortcut={isHostShortcut}
      onOpenJournal={() => setReplay(null)}
      recordingId={replay.id}
      retentionNote={
        retentionDays === undefined
          ? undefined
          : retentionDays === 1
            ? m.shell_apps_kept_for_1_day({}, { locale })
            : m.shell_apps_kept_for_days(
                { retentionDays: retentionDays.toLocaleString(locale) },
                { locale }
              )
      }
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
  const locale = useLocale();
  const description =
    error instanceof TerminalApiError
      ? remoteRejectionMessage(error.code, error.message, error.details, locale)
      : error instanceof Error
        ? error.message
        : undefined;
  return (
    <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
      <Empty
        action={
          <Button onClick={() => void retry()} size="sm" type="button" variant="secondary">
            {m.shell_apps_retry({}, { locale })}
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
