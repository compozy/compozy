import { useLocale } from "@compozy/i18n/react";
import { useRef, useState } from "react";
import { foldSearchText } from "@compozy/ui";

import { buildSessionListShelfThreads } from "../lib/session-list-threads";
import type { SessionPayload, WorkspaceFolderPayload } from "../types";
import type { useSessionListComputers } from "./use-session-list-computers";
import type { SessionFolderDialogState } from "./use-session-list-folder-layout";
import { useSessionListMessages } from "./use-session-list-messages";
import type { SessionListViewModel } from "./use-session-list-view";
import { useSubagentContextSessions } from "./use-subagent-context-sessions";
import { useSessionAgentLabelOf } from "./use-session-display-title";

/**
 * A session list's own UI state: the local filter of a list without a remote search, and the
 * project folder dialog. The dialog is held under the lens it opened in (`lens`): a profile or
 * scope change drops it, so it never submits a folder from the old profile.
 */
export function useSessionListLocalState(lens: string) {
  const [filter, setFilter] = useState("");
  const [dialogState, setDialogState] = useState<{
    lens: string;
    dialog: SessionFolderDialogState<WorkspaceFolderPayload>;
  }>({ lens, dialog: null });
  return {
    filter,
    setFilter,
    projectFolderDialog: dialogState.lens === lens ? dialogState.dialog : null,
    setProjectFolderDialog: (dialog: SessionFolderDialogState<WorkspaceFolderPayload>) =>
      setDialogState({ lens, dialog }),
  };
}

/** The text of the list, with the threads and the messages that it finds. */
export function useSessionListSearch(
  view: SessionListViewModel,
  sessions: readonly SessionPayload[],
  revealedSession: SessionPayload | null | undefined,
  multi: ReturnType<typeof useSessionListComputers> | null
) {
  const locale = useLocale();

  const local = useSessionListLocalState(view.selectionKey);
  const searchInputRef = useRef<HTMLInputElement>(null);
  const remoteSearch = view.search !== undefined;
  const activeSearch = view.search ?? local.filter;
  const normalizedFilter = foldSearchText(activeSearch.trim());
  const listed = useSubagentContextSessions(
    sessions,
    // The Always-on shelf lists only its agents: a revealed subagent would stand as a row of its own.
    view.shelf === "always_on" ? null : revealedSession,
    remoteSearch && normalizedFilter !== "",
    view.shelf === "archive",
    view.filtering
  );
  const agentLabelOf = useSessionAgentLabelOf();
  const threads = buildSessionListShelfThreads(
    view.shelf,
    listed,
    remoteSearch ? "" : normalizedFilter,
    agentLabelOf,
    locale
  );

  const messages = useSessionListMessages(view, multi, activeSearch);

  return {
    ...local,
    activeSearch,
    setSearch: view.setSearch ?? local.setFilter,
    normalizedFilter,
    listed,
    threads,
    messages,
    searchInputRef,
  };
}
