import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { AlertCircle } from "@compozy/ui/icons";

import { Button, Empty, toast } from "@compozy/ui";
import {
  createTerminal,
  TerminalAggregateSkeleton,
  TERMINAL_ALL_PROFILES_KEY,
  TerminalNotFoundState,
  terminalKeys,
  type TerminalInfo,
  type TerminalInputRequest,
  type TerminalViewerIdentity,
} from "@/systems/terminal";
import { ownerDataScope, WINDOW_BINDING_SEARCH_KEY, windowBindingValue } from "@/systems/workspace";

import { TerminalLauncher } from "../../components/terminal-launcher";
import type { RoutingCoordinator } from "../../lib/routing-coordinator";
import { terminalAggregateCreateKey } from "../../lib/terminal-window-close";
import {
  defaultTerminalLauncherDestination,
  runningTerminals,
  terminalLauncherCreateInput,
  terminalLauncherDestinations,
  type TerminalLauncherDestination,
  type TerminalLauncherWorktree,
} from "../../lib/terminal-launcher-model";

export interface TerminalAggregateLocationProps {
  windowId: string;
  catalog: {
    data?: TerminalInfo[];
    error: Error | null;
    isPending: boolean;
    refetch: () => unknown;
  };
  coordinator: Pick<RoutingCoordinator, "userRetarget">;
  /** The terminal this window was asked to show before it knew the terminal's project. */
  requestedId: string | null;
  workspaces: readonly { id: string; name: string; root_missing?: boolean }[];
  /** Every project's managed worktrees; ready ones owned by `profile` become destinations. */
  worktrees?: readonly TerminalLauncherWorktree[];
  /** The open questions of the live terminals. */
  requests?: readonly TerminalInputRequest[];
  /** Session id → title, for the place of each terminal. */
  sessionTitles?: ReadonlyMap<string, string>;
  /** The project a new terminal starts in unless the operator picks another. */
  rememberedWorkspaceId?: string | null;
  /** The profile a new terminal opens in. */
  profile: string;
  /** All profiles is read-only: running rows open, nothing new starts. */
  readOnly: boolean;
  viewer: TerminalViewerIdentity | null;
}

/**
 * The Terminal app on the All projects desktop before it shows one terminal:
 * the launcher, in place. Opening a running terminal (or a new one in the
 * chosen project) binds this window to that terminal's project — the desktop
 * never switches.
 */
export function TerminalAggregateLocation({
  windowId,
  catalog,
  coordinator,
  requestedId,
  workspaces,
  worktrees,
  requests,
  sessionTitles,
  rememberedWorkspaceId,
  profile,
  readOnly,
  viewer,
}: TerminalAggregateLocationProps) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  // The requested id the operator chose the launcher over; a new request asks again.
  const [launcherFor, setLauncherFor] = useState<string | null>(null);
  const terminals = catalog.data ?? [];
  const destinations = terminalLauncherDestinations(workspaces, worktrees, profile, locale);
  const defaultDestination = defaultTerminalLauncherDestination(
    destinations,
    rememberedWorkspaceId
  );

  const retargetBound = (terminalId: string, workspaceId: string) =>
    coordinator.userRetarget(windowId, {
      app: "terminal",
      instanceKey: terminalId,
      route: {
        pathname: `/terminal/${encodeURIComponent(terminalId)}`,
        search: { [WINDOW_BINDING_SEARCH_KEY]: windowBindingValue(ownerDataScope(workspaceId)) },
      },
    });
  const openBound = (terminalId: string, workspaceId: string) =>
    void retargetBound(terminalId, workspaceId);

  // A terminal opened by id without its project (a transcript block, a palette
  // row) binds as soon as the aggregate names that terminal's project.
  const requested = requestedId ? terminals.find(terminal => terminal.id === requestedId) : null;
  useEffect(() => {
    if (requested) openBound(requested.id, requested.workspace_id);
  });

  // Keyed to this window so the close guard holds the window until the new
  // terminal has been created and shown in it.
  const create = useMutation({
    mutationKey: terminalAggregateCreateKey(windowId),
    // The daemon is local: an offline browser must fail the create through
    // onError, not park it pending and hold the window's close admission.
    networkMode: "always",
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
        { profile },
        identity
      ),
    onSuccess: async terminal => {
      // The bound window reads its owner's catalog: a cached list must already
      // name the new terminal, or the window says it isn't here until a read lands.
      const owner = windowBindingValue(ownerDataScope(terminal.workspace_id));
      // The profile the daemon says owns it: a profile switch mid-create must not
      // file it under the new lens.
      for (const profileKey of [terminal.profile_name || profile, TERMINAL_ALL_PROFILES_KEY]) {
        queryClient.setQueryData<TerminalInfo[]>(
          terminalKeys.catalog({ workspaceId: owner, profileKey }),
          current =>
            current && !current.some(item => item.id === terminal.id)
              ? [...current, terminal]
              : current
        );
      }
      // Refreshed in the background: a stalled read must not keep the terminal
      // from showing, nor hold the window's close admission.
      void queryClient.invalidateQueries({ queryKey: [...terminalKeys.all(), "aggregate"] });
      void queryClient.invalidateQueries({ queryKey: [...terminalKeys.all(), "catalog", owner] });
      await retargetBound(terminal.id, terminal.workspace_id);
    },
    onError: error =>
      toast.error(
        error instanceof Error
          ? error.message
          : m.shell_apps_failed_to_open_terminal({}, { locale })
      ),
  });
  const creating = create.isPending;

  const startNew = (destination: TerminalLauncherDestination) => {
    if (!viewer || creating) return;
    create.mutate({ destination, identity: viewer });
  };

  if (requested || (requestedId && catalog.isPending)) return <TerminalAggregateSkeleton />;
  // A terminal asked for by id cannot bind until the catalog names its project,
  // and one a failed read did not list may still exist: offer the retry.
  const awaitingRequested = Boolean(requestedId) && launcherFor !== requestedId;
  if (awaitingRequested && catalog.error) {
    return (
      <div className="flex min-h-0 flex-1 items-center justify-center px-6 py-10">
        <Empty
          action={
            <Button
              onClick={() => void catalog.refetch()}
              size="sm"
              type="button"
              variant="secondary"
            >
              {m.shell_apps_retry({}, { locale })}
            </Button>
          }
          className="max-w-md"
          description={catalog.error.message}
          icon={AlertCircle}
          title={m.shell_apps_couldnt_load_terminal({}, { locale })}
        />
      </div>
    );
  }

  // The settled catalog does not have it: it exited and was reaped, or it ran
  // before a daemon restart. Say so instead of swapping in the launcher; a new
  // terminal stays one secondary action away.
  if (awaitingRequested) {
    // All profiles is read-only: nothing new starts, so no action promises one.
    return (
      <TerminalNotFoundState
        onOpenTerminal={readOnly ? undefined : () => setLauncherFor(requestedId)}
      />
    );
  }

  return (
    <div className="flex min-h-0 flex-1 justify-center overflow-y-auto px-6 pt-[12vh] pb-6">
      <TerminalLauncher
        busy={creating || viewer === null}
        className="w-full max-w-lg self-start rounded-lg border border-line"
        defaultDestination={defaultDestination}
        destinations={destinations}
        onAttach={terminal => openBound(terminal.id, terminal.workspace_id)}
        onOpenNew={startNew}
        projectNames={new Map(workspaces.map(workspace => [workspace.id, workspace.name]))}
        readOnly={readOnly}
        requests={requests}
        sessionTitles={sessionTitles}
        running={runningTerminals(terminals)}
        runningError={
          catalog.error ? m.shell_apps_couldnt_load_running_terminals({}, { locale }) : null
        }
      />
    </div>
  );
}
