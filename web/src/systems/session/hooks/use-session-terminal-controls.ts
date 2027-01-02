import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";
import * as terminalMessages from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  useMutation,
  useMutationState,
  useQueryClient,
  type Mutation,
} from "@tanstack/react-query";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, normalizeComputerId } from "@/lib/computer-scope";
import { remoteRejectionMessage } from "@/lib/remote-error-copy";
import { useOsShell } from "@/systems/os";
import {
  createTerminal,
  dismissTerminalRecord,
  TerminalApiError,
  terminalCatalogQuery,
  terminalKeys,
  terminalRun,
  terminalRunAgainRefusalNote,
  terminalScope,
  useTerminalRestartable,
  useTerminalRunAgain,
  type SessionTerminal,
  type TerminalInfo,
  type TerminalViewerIdentity,
} from "@/systems/terminal/parts";

import {
  closeIdleTerminal,
  stopTerminal,
  type SessionTerminalScope,
} from "../lib/session-terminal-stop";

function failureMessage(error: unknown, fallback: string, locale: Locale): string {
  if (error instanceof TerminalApiError) {
    return remoteRejectionMessage(error.code, error.message, error.details, locale);
  }
  return error instanceof Error && error.message ? error.message : fallback;
}

/** Creates, stops and closes the terminals of one session on the computer that runs it. */
export function useSessionTerminalControls({
  scope,
  sessionId,
  worktreeId,
  onClosed,
  onStarted,
}: {
  scope: SessionTerminalScope;
  sessionId: string;
  /** The managed worktree that the session works in. Without one, the project root. */
  worktreeId?: string | null;
  /** An ended terminal runs again. */
  onStarted: (terminalId: string) => void;
  /** Terminals that closed here. Their windows hold nothing more to read. */
  onClosed: (terminalIds: readonly string[]) => void;
}) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const { projection } = useOsShell();
  const { workspaceId, profile, computerId } = scope;
  const queryScope = terminalScope(workspaceId, profile, false, computerId);
  const catalogKey = terminalCatalogQuery(queryScope).queryKey;
  const inputKey = terminalKeys.forComputer(queryScope.computerId).inputRequests(queryScope.key);
  const root = ["session-terminal", normalizeComputerId(computerId), workspaceId, sessionId];
  const createKey = [...root, "create"];
  const stopKey = [...root, "stop"];

  const refresh = () =>
    Promise.all([
      queryClient.invalidateQueries({ queryKey: catalogKey, exact: true }),
      queryClient.invalidateQueries({ queryKey: inputKey, exact: true }),
    ]);

  const viewer = (): TerminalViewerIdentity | null => {
    // Another computer does not know the clients of this desktop.
    if (isRemoteComputerId(computerId)) return null;
    const { client, clientAttachmentToken } = projection.get();
    return client?.clientId && client.workspaceId && clientAttachmentToken
      ? {
          id: client.clientId,
          attachmentToken: clientAttachmentToken,
          workspaceId: client.workspaceId,
        }
      : null;
  };

  const create = useMutation({
    mutationKey: createKey,
    // The ids of these terminals outlive the default cache time. See `created`.
    gcTime: Infinity,
    mutationFn: () =>
      createTerminal(
        workspaceId,
        { session_id: sessionId, ...(worktreeId ? { worktree: worktreeId } : {}) },
        { profile },
        viewer(),
        undefined,
        computerId
      ),
    // Not awaited: the window opens now, and the catalog follows.
    onSuccess: () => void refresh(),
    onError: error => {
      const fallback = m.session_work_terminal_create_failed({}, { locale });
      toast.error(failureMessage(error, fallback, locale));
    },
  });
  const created = useMutationState({
    filters: { mutationKey: createKey, exact: true, status: "success" },
    select: (mutation: Mutation<TerminalInfo, Error, void>) => mutation.state.data?.id ?? null,
  });

  const stop = useMutation({
    mutationKey: stopKey,
    mutationFn: ({ terminal }: SessionTerminal) => stopTerminal(scope, terminal),
    onSuccess: (_result, { terminal, state }) => {
      if (state === "idle") onClosed([terminal.id]);
    },
    onError: error => {
      const fallback = m.session_work_terminal_stop_failed({}, { locale });
      toast.error(failureMessage(error, fallback, locale));
    },
    onSettled: refresh,
  });
  const stopping = useMutationState({
    filters: { mutationKey: stopKey, exact: true, status: "pending" },
    select: (mutation: Mutation<void, Error, SessionTerminal>) =>
      mutation.state.variables?.terminal.id ?? null,
  });

  const closeIdle = useMutation({
    mutationFn: async (terminals: readonly TerminalInfo[]) => {
      const results = await Promise.allSettled(
        terminals.map(terminal => closeIdleTerminal(scope, terminal))
      );
      // One refusal does not hide the terminals that did close.
      onClosed(
        terminals.flatMap(({ id }, index) => {
          const result = results[index];
          return result?.status === "fulfilled" && result.value ? [id] : [];
        })
      );
      const failure = results.find(result => result.status === "rejected");
      if (failure) throw failure.reason;
    },
    onError: error => {
      const fallback = m.session_work_terminal_close_idle_failed({}, { locale });
      toast.error(failureMessage(error, fallback, locale));
    },
    onSettled: refresh,
  });

  const remove = useMutation({
    mutationFn: async ({ terminal }: SessionTerminal) => {
      try {
        await dismissTerminalRecord(
          workspaceId,
          terminal.id,
          terminalRun(terminal),
          { profile },
          undefined,
          computerId
        );
      } catch (error) {
        // Another client removed it first.
        if (!(error instanceof TerminalApiError) || error.domainCode !== "terminal_not_found") {
          throw error;
        }
      }
    },
    onSuccess: (_result, { terminal }) => onClosed([terminal.id]),
    onError: error => {
      const fallback = m.session_work_terminal_remove_failed({}, { locale });
      toast.error(failureMessage(error, fallback, locale));
    },
    onSettled: refresh,
  });

  const again = useTerminalRunAgain({
    workspaceId,
    computerId,
    onStarted: terminal => onStarted(terminal.id),
    onRefused: (refusal, { ended }) => {
      if (ended) toast.error(terminalRunAgainRefusalNote(refusal, ended, locale));
    },
  });

  const mark = useTerminalRestartable({
    workspaceId,
    computerId,
    onRunChanged: () => toast.error(terminalMessages.terminal_mark_not_changed({}, { locale })),
    onError: error => {
      const fallback = terminalMessages.terminal_mark_change_failed({}, { locale });
      toast.error(failureMessage(error, fallback, locale));
    },
  });

  return {
    create,
    remove,
    again,
    mark,
    /**
     * Terminals that this client created for the session. The catalog can show one a moment later,
     * and a computer on an older release never names its session.
     */
    created: created.filter(id => id !== null),
    /** Reads the newest of `created` that still runs. */
    runningCreated: (): string | undefined => {
      const catalog = queryClient.getQueryData<TerminalInfo[]>(catalogKey) ?? [];
      const running = new Set(catalog.flatMap(item => (item.state === "running" ? [item.id] : [])));
      return created.flatMap(id => (id !== null && running.has(id) ? [id] : [])).at(-1);
    },
    stop,
    stopping: new Set(stopping.filter(id => id !== null)),
    closeIdle,
  };
}
