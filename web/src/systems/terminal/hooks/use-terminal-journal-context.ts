import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { createContext, use } from "react";

import type { Filter } from "@compozy/ui";

import type { TerminalRemoteOwner } from "../lib/terminal-owner";
import type { TerminalJournalEntry } from "../types";

export interface TerminalJournalState {
  chips: Filter<string>[];
  compact: boolean;
  emptyMatch: boolean;
  entries: readonly TerminalJournalEntry[];
  examinedCount?: number;
  filtered: boolean;
  hasMore: boolean;
  inline: boolean;
  isLoadingMore: boolean;
  loaded: number | undefined;
  loading: boolean;
  /** The terminals that an agent on another computer opened, by terminal ID. */
  remoteOwners: ReadonlyMap<string, TerminalRemoteOwner>;
  replay?: React.ReactNode;
  selected: TerminalJournalEntry | null;
  selectedId: string | null;
  showOwner: boolean;
}

export interface TerminalJournalActions {
  onCopyCommand?: (command: string) => void | Promise<void>;
  onFiltersChange: (chips: Filter<string>[]) => void;
  onLoadMore: () => void;
  onOpenNewTerminal?: () => void;
  onOpenTerminal?: (terminalId: string) => void;
  onReplay?: (recordingId: string, entry: TerminalJournalEntry) => void;
  select: (id: string | null) => void;
}

export const TerminalJournalStateContext = createContext<TerminalJournalState | null>(null);
export const TerminalJournalActionsContext = createContext<TerminalJournalActions | null>(null);

export function useTerminalJournalState(): TerminalJournalState {
  const locale = useLocale();

  const state = use(TerminalJournalStateContext);
  if (state === null)
    throw new Error(m.terminal_terminal_journal_state_is_unavailable({}, { locale }));
  return state;
}

export function useTerminalJournalActions(): TerminalJournalActions {
  const locale = useLocale();

  const actions = use(TerminalJournalActionsContext);
  if (actions === null)
    throw new Error(m.terminal_terminal_journal_actions_are_unavailable({}, { locale }));
  return actions;
}
