import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import {
  useMutation,
  useMutationState,
  useQueryClient,
  type Mutation,
} from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { remoteRejectionMessage } from "@/lib/remote-error-copy";
import { toast } from "@compozy/ui";
import {
  createTerminal,
  TerminalApiError,
  terminalKeys,
  type TerminalInfo,
  type TerminalProfileQueryScope,
  type TerminalQueryScope,
  type TerminalRestart,
  type TerminalViewerIdentity,
} from "@/systems/terminal";

import type { RoutingCoordinator } from "../../../lib/routing-coordinator";
import { terminalWindowCreateKey } from "../../../lib/terminal-window-close";
import { windowManagerStore } from "../../../stores/window-manager-store";
import { isTerminalWorktreeRefusal } from "../lib/terminal-new-tab";

interface TerminalWindowCreationScope {
  windowId: string;
  workspaceId: string;
  computerId?: ComputerId;
  catalogScope: TerminalQueryScope;
  destinationScope: TerminalProfileQueryScope;
  coordinator: RoutingCoordinator;
  /** The window's binding, kept on the terminal route it retargets to. */
  retargetSearch?: Record<string, unknown>;
  /** The managed worktree a new local terminal starts in; omitted or `null` for the project root. */
  worktree?: string | null;
}

interface TerminalWindowCreation extends TerminalWindowCreationScope {
  identity: TerminalViewerIdentity | null;
  restart?: TerminalRestart & { isCurrent: () => boolean };
  binding: ReturnType<typeof windowManagerStore.getSnapshot>["context"]["binding"];
}

async function requestTerminal(input: TerminalWindowCreation) {
  const remote = isRemoteComputerId(input.computerId);
  const worktree = input.restart ? input.restart.worktreeId : input.worktree;
  const sessionId = input.restart?.sessionId;
  const create = (owner: { session_id?: string }) => {
    const body = {
      ...(input.restart ? { cwd: input.restart.cwd } : {}),
      ...(!remote && worktree ? { worktree } : {}),
      ...owner,
    };
    return remote
      ? createTerminal(
          input.workspaceId,
          body,
          input.destinationScope.params,
          null,
          undefined,
          input.computerId
        )
      : createTerminal(input.workspaceId, body, input.destinationScope.params, input.identity);
  };
  if (!sessionId) return create({});
  try {
    return await create({ session_id: sessionId });
  } catch (error) {
    // The session was deleted or moved. The shell still restarts, without an owner.
    const lost =
      error instanceof TerminalApiError && error.domainCode === "profile_session_conflict";
    if (!lost) throw error;
    return create({});
  }
}

/** A pending creation retains its request scope even when the shell rebinds. */
export function useTerminalWindowCreation(scope: TerminalWindowCreationScope) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const completed = useMutationState({
    filters: {
      mutationKey: terminalWindowCreateKey(scope.windowId),
      exact: true,
      status: "success",
    },
    select: (
      candidate: Mutation<Awaited<ReturnType<typeof createTerminal>>, Error, TerminalWindowCreation>
    ) => {
      const { data, variables } = candidate.state;
      return data && variables
        ? {
            computerId: variables.computerId,
            workspaceId: variables.workspaceId,
            profileKey: variables.catalogScope.key.profileKey,
            destinationProfile: variables.destinationScope.params.profile,
            terminal: data,
          }
        : null;
    },
  });
  const mutation = useMutation({
    mutationKey: terminalWindowCreateKey(scope.windowId),
    mutationFn: requestTerminal,
    onSuccess: async (terminal, input) => {
      const keys = terminalKeys.forComputer(input.computerId);
      const catalogKey = keys.catalog(input.catalogScope.key);
      // The window looks for its terminal in this list, so the list names it before the reread,
      // also when the first read of the list failed.
      queryClient.setQueryData<TerminalInfo[]>(catalogKey, (current = []) =>
        current.some(item => item.id === terminal.id) ? current : [...current, terminal]
      );
      // A slow read must not keep the new terminal from its window.
      void queryClient.invalidateQueries({ queryKey: catalogKey, exact: true });
      void queryClient.invalidateQueries({
        queryKey: keys.inputRequests(input.catalogScope.key),
        exact: true,
      });
      void queryClient.invalidateQueries({ queryKey: keys.journalScope(input.catalogScope.key) });
      // The coordinator targets the currently bound desktop. A terminal created
      // for a previous binding remains available in its owner's catalog instead.
      if (
        input.binding === null ||
        windowManagerStore.getSnapshot().context.binding !== input.binding ||
        (input.restart && !input.restart.isCurrent())
      ) {
        return;
      }
      await input.coordinator.userRetarget(input.windowId, {
        app: "terminal",
        instanceKey: terminal.id,
        route: {
          pathname: `/terminal/${encodeURIComponent(terminal.id)}`,
          search: input.retargetSearch ?? {},
        },
      });
    },
    onError: error => {
      const message =
        error instanceof TerminalApiError
          ? remoteRejectionMessage(error.code, error.message, error.details, locale)
          : error instanceof Error
            ? error.message
            : m.shell_apps_failed_to_open_terminal({}, { locale });
      toast.error(message);
    },
  });
  // A worktree the daemon refused (removed, not ready, checkout gone) stays on the window's
  // route; the next create from this window falls back to the project root instead.
  const refusedWorktree = isTerminalWorktreeRefusal(mutation.error)
    ? (mutation.variables?.worktree ?? null)
    : null;
  const capture = (identity: TerminalViewerIdentity | null): TerminalWindowCreation => ({
    ...scope,
    worktree: scope.worktree === refusedWorktree ? null : scope.worktree,
    identity,
    binding: windowManagerStore.getSnapshot().context.binding,
  });
  return {
    completedTerminal:
      completed
        .filter(
          candidate =>
            candidate !== null &&
            candidate.computerId === scope.computerId &&
            candidate.workspaceId === scope.workspaceId &&
            candidate.profileKey === scope.catalogScope.key.profileKey &&
            candidate.destinationProfile === scope.destinationScope.params.profile
        )
        .at(-1)?.terminal ?? null,
    mutate: (identity: TerminalViewerIdentity | null) => mutation.mutate(capture(identity)),
    restart: (
      identity: TerminalViewerIdentity | null,
      source: TerminalRestart,
      isCurrent: () => boolean
    ) => mutation.mutate({ ...capture(identity), restart: { ...source, isCurrent } }),
    mutateAsync: (identity: TerminalViewerIdentity | null) =>
      mutation.mutateAsync(capture(identity)),
    isPending: mutation.isPending,
    /** The last create's submission time when it was refused; a later create clears it. */
    refusal: mutation.isError ? mutation.submittedAt : null,
  };
}
