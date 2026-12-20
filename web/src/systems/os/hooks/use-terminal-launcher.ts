import * as m from "@compozy/i18n/messages/shell_commands";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import { toast } from "@compozy/ui";
import { useProfileReadScope } from "@/systems/profiles";
import {
  createTerminal,
  terminalAggregateQuery,
  terminalAggregateScope,
  terminalKeys,
  terminalScope,
  useTerminalAggregateStream,
  type TerminalInfo,
  type TerminalViewerIdentity,
} from "@/systems/terminal";
import {
  ownerDataScope,
  useActiveWorkspace,
  useWorktreeAggregate,
  useWorktrees,
} from "@/systems/workspace";

import {
  defaultTerminalLauncherDestination,
  runningTerminals,
  terminalLauncherCreateInput,
  terminalLauncherDestinations,
  terminalLauncherProjectDestinations,
  terminalWorktreeCheckouts,
  type TerminalLauncherDestination,
} from "../lib/terminal-launcher-model";
import { useDesktop } from "./use-desktop";
import { useOpenTarget } from "./use-open-target";

function terminalOpenTarget(terminal: TerminalInfo) {
  return {
    app: "terminal" as const,
    instanceKey: terminal.id,
    binding: ownerDataScope(terminal.workspace_id),
    route: { pathname: `/terminal/${encodeURIComponent(terminal.id)}`, search: {} },
  };
}

/**
 * One project's new-terminal destinations: its root, then its ready worktrees
 * owned by the acting profile. Empty while disabled, without a project, or
 * when the project is not in the live catalog. `loading` holds while the first
 * worktree read is in flight, so a caller can tell it from a project without any.
 */
export function useTerminalProjectDestinations(
  projectId: string | null,
  { enabled = true }: { enabled?: boolean } = {}
): {
  destinations: TerminalLauncherDestination[];
  checkouts: ReturnType<typeof terminalWorktreeCheckouts>;
  loading: boolean;
} {
  const locale = useLocale();

  const workspace = useActiveWorkspace();
  const profile = useProfileReadScope();
  const reads = enabled && projectId !== null;
  // The project's own listing: the cache the Files root picker reads, kept fresh by the catalog stream.
  const worktrees = useWorktrees(projectId, { enabled: reads });
  const project = reads ? workspace.workspaces.find(item => item.id === projectId) : undefined;
  if (!project) return { destinations: [], checkouts: [], loading: false };
  return {
    destinations: terminalLauncherProjectDestinations(
      project,
      worktrees.data?.worktrees,
      profile.destination,
      locale
    ),
    checkouts: terminalWorktreeCheckouts(project.id, worktrees.data?.worktrees),
    loading: worktrees.isLoading === true,
  };
}

/**
 * The Terminal launcher: every place a new terminal can start, the running
 * terminals to go back to, and the opens that land each one in its own window
 * bound to its scope. Under All projects that is every project and User. In a
 * single project it is that project, its worktrees, and its running terminals.
 */
export function useTerminalLauncher({
  enabled,
  onOpened,
}: {
  enabled: boolean;
  onOpened: () => void;
}) {
  const locale = useLocale();
  const workspace = useActiveWorkspace();
  const profile = useProfileReadScope();
  const dataScope = workspace.dataScope;
  const projectId = dataScope?.kind === "project" ? dataScope.workspaceId : null;
  const openItem = useOpenTarget();
  const queryClient = useQueryClient();
  const viewerId = useDesktop(state => state.client?.clientId ?? null);
  const viewerWorkspaceId = useDesktop(state => state.client?.workspaceId ?? null);
  const viewerToken = useDesktop(state => state.clientAttachmentToken);
  const viewer: TerminalViewerIdentity | null =
    viewerId && viewerToken && viewerWorkspaceId
      ? { id: viewerId, attachmentToken: viewerToken, workspaceId: viewerWorkspaceId }
      : null;
  // Under All projects, the same scope the dock's live mark reads, so the launcher opens on a
  // warm cache. In a single project, the server lists only that project's terminals.
  const scope = terminalAggregateScope(
    projectId === null ? [] : [projectId],
    profile.destination,
    profile.aggregate
  );
  const catalog = useQuery({ ...terminalAggregateQuery(scope), enabled });
  useTerminalAggregateStream({ scope, enabled });
  // Every project's worktrees in one store read; the catalog stream keeps it fresh.
  const worktrees = useWorktreeAggregate([], { enabled: enabled && projectId === null });
  const projectDestinations = useTerminalProjectDestinations(projectId, { enabled }).destinations;
  const destinations =
    projectId === null
      ? terminalLauncherDestinations(
          workspace.workspaces,
          worktrees.data?.worktrees,
          profile.destination,
          locale
        )
      : projectDestinations;
  const create = useMutation({
    mutationFn: ({
      destination,
      identity,
    }: {
      destination: TerminalLauncherDestination;
      identity: TerminalViewerIdentity;
    }) =>
      createTerminal(
        destination.workspaceId,
        terminalLauncherCreateInput(destination),
        { profile: profile.destination },
        identity
      ),
    onSuccess: async (terminal, { destination }) => {
      // The window that opens next reads its project's catalog; neither read may miss the new row.
      await Promise.all([
        queryClient.invalidateQueries({
          queryKey: terminalKeys.aggregate(scope.selection, scope.profileKey),
          exact: true,
        }),
        queryClient.invalidateQueries({
          queryKey: terminalKeys.catalog(
            terminalScope(destination.workspaceId, profile.destination, profile.aggregate).key
          ),
          exact: true,
        }),
      ]);
      openItem(
        terminalOpenTarget(terminal),
        m.shell_commands_couldnt_open_the_terminal_try_again({}, { locale })
      );
      onOpened();
    },
    onError: error =>
      toast.error(
        error instanceof Error
          ? error.message
          : m.shell_commands_failed_to_open_terminal({}, { locale })
      ),
  });
  return {
    destinations,
    defaultDestination: defaultTerminalLauncherDestination(
      destinations,
      projectId ?? workspace.rememberedWorkspace?.id
    ),
    running: runningTerminals(catalog.data ?? []),
    projectNames: new Map(workspace.workspaces.map(item => [item.id, item.name])),
    readOnly: profile.aggregate,
    busy: create.isPending || viewer === null,
    runningError: catalog.error
      ? m.shell_commands_couldnt_load_running_terminals({}, { locale })
      : null,
    onOpenNew: (destination: TerminalLauncherDestination) => {
      if (viewer === null || create.isPending) return;
      create.mutate({ destination, identity: viewer });
    },
    onAttach: (terminal: TerminalInfo) => {
      openItem(
        terminalOpenTarget(terminal),
        m.shell_commands_couldnt_open_the_terminal_try_again({}, { locale })
      );
      onOpened();
    },
  };
}

/**
 * Whether the rail's Terminal item opens the launcher: under All projects, where
 * a terminal needs a project first, and in a project with a ready worktree,
 * where it needs a checkout first. Elsewhere the rail opens one directly.
 */
export function useTerminalLauncherEntry() {
  const [open, setOpen] = useState(false);
  const dataScope = useActiveWorkspace().dataScope;
  const profile = useProfileReadScope();
  const projectId = dataScope?.kind === "project" ? dataScope.workspaceId : null;
  // An all-profiles read starts nothing, so a project keeps opening its read-only window.
  const project = useTerminalProjectDestinations(profile.aggregate ? null : projectId);
  // While the first worktree read is in flight the launcher opens, and its rows fill in as they
  // arrive; only a settled project without a ready worktree opens a terminal directly.
  const launches =
    dataScope?.kind === "all" ||
    project.loading ||
    project.destinations.some(destination => destination.worktreeId !== null);
  // Leaving the scope closes the launcher for good, so returning never reopens it.
  const scopeKey = dataScope?.kind === "all" ? "all" : projectId;
  const [openedScope, setOpenedScope] = useState(scopeKey);
  if (openedScope !== scopeKey) {
    setOpenedScope(scopeKey);
    setOpen(false);
  }
  // An open launcher stays open until the operator closes it, even when the first worktree read
  // settles empty or the last worktree goes away: the click that opened it still opens a terminal
  // there (the project row), and the launcher never vanishes or reopens on its own.
  return {
    open,
    setOpen,
    onOpen: launches ? () => setOpen(true) : undefined,
  };
}
