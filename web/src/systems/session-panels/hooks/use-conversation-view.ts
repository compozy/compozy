import { useState } from "react";

import {
  conversationRows,
  isNarrowed,
  quietTime,
  type ConversationRow,
} from "../lib/team-run/conversation";
import {
  conversationTalk,
  messagesOf,
  type ConversationTalk,
} from "../lib/team-run/conversation-talk";
import type {
  TeamConversation,
  TeamFeedEntry,
  TeamMessage,
} from "../lib/team-run/conversation-types";
import type { TeamRun } from "../lib/team-run/types";
import type { ConversationState } from "../stores/team-conversation-store";

/** The work of the team over time. Each tab has it in its own section. */
function workOf(run: TeamRun) {
  return run.overview?.run ?? run.team?.run ?? run.activity?.timeline;
}

/**
 * The entries of the last list without a filter. The threads and the decisions come from them, so
 * they do not change with a filter.
 */
function useFullEntries(
  entries: readonly TeamFeedEntry[],
  narrowed: boolean
): readonly TeamFeedEntry[] {
  const [held, setHeld] = useState({ seen: entries, full: entries });
  if (held.seen === entries) return held.full;
  const full = narrowed ? held.full : entries;
  setHeld({ seen: entries, full });
  return full;
}

/** The first message that was new when the tab opened. It stays, so the line does not move. */
function useNewFrom(unreadFrom: number | undefined, ready: boolean): number | undefined {
  const [opened, setOpened] = useState<{ newFrom?: number } | null>(null);
  if (opened) return opened.newFrom;
  if (ready) setOpened({ newFrom: unreadFrom });
  return unreadFrom;
}

/** An open message stays open when the list no longer holds it. */
function useOpenMessage(
  { opened, held }: ConversationState,
  messages: ReadonlyMap<number, TeamMessage>
): TeamMessage | undefined {
  const [last, setLast] = useState<TeamMessage | null>(held);
  if (opened === null) return undefined;
  const current = messages.get(opened);
  if (current && current !== last) setLast(current);
  return current ?? (last?.number === opened ? last : undefined);
}

export interface UseConversationViewResult {
  talk: ConversationTalk;
  rows: readonly ConversationRow[];
  /** The open message. Absent while the program sends its page. */
  message?: TeamMessage;
}

/** What the Conversation tab draws for its filter. */
export function useConversationView(
  run: TeamRun,
  { entries, unreadFrom }: TeamConversation,
  state: ConversationState,
  ready: boolean
): UseConversationViewResult {
  const narrowed = isNarrowed(state.filter);
  const full = useFullEntries(entries, narrowed);
  const newFrom = useNewFrom(unreadFrom, ready);
  const held = state.held ? [state.held] : [];
  const talk = conversationTalk(run, [...held, ...messagesOf(full), ...messagesOf(entries)]);
  const message = useOpenMessage(state, talk.messages);
  const work = workOf(run);
  const rows = conversationRows(
    entries,
    narrowed ? {} : { newFrom, quiet: (from, to) => quietTime(work, from, to) }
  );
  return { talk, rows, message };
}
