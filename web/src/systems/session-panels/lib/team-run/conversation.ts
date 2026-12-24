/** The rows and the filters of the Conversation tab. The program filters and searches the messages. */
import type { TeamConversation, TeamFeedEntry, TeamMessage, TeamNotes } from "./conversation-types";
import type { TeamRun, TeamTimeline } from "./types";

/** Highlights and all messages are two depths of the chat. A kind reads across both. */
export type ConversationView = "highlights" | "all" | ConversationKind;

export type ConversationKind = Exclude<TeamMessage["kind"], "system">;

/** The kinds of a message in the order of the filter, with the filters of the program. */
const KIND_FILTERS: Readonly<Record<ConversationKind, readonly string[]>> = {
  question: ["kind:question"],
  decision: ["kind:decision"],
  handoff: ["kind:handoff", "kind:brief"],
  problem: ["kind:blocked", "kind:error"],
  result: ["kind:done"],
  note: ["kind:note"],
};

const MEMBER_FILTER = "member:";

export interface ConversationFilter {
  view: ConversationView;
  /** Only the messages of this member. */
  member: string | null;
  /** The search of the last answer that the tab asked for. */
  query: string;
}

export const DEFAULT_FILTER: ConversationFilter = { view: "highlights", member: null, query: "" };

export function isKindView(view: ConversationView): view is ConversationKind {
  return view !== "highlights" && view !== "all";
}

/** The filter can hide a message, so the tab proves nothing about what the operator read. */
export function isNarrowed({ view, member, query }: ConversationFilter): boolean {
  return isKindView(view) || member !== null || query !== "";
}

/** The filter IDs for the event of the program. */
export function filterIds({ view, member }: ConversationFilter): readonly string[] {
  const depth = isKindView(view) ? KIND_FILTERS[view] : [view];
  return member === null ? depth : [...depth, `${MEMBER_FILTER}${member}`];
}

/** The kinds that the program can filter. */
export function kindsOf({ filters = [] }: TeamConversation): readonly ConversationKind[] {
  const known = new Set(filters);
  const kinds = Object.keys(KIND_FILTERS) as ConversationKind[];
  return kinds.filter(kind => KIND_FILTERS[kind].some(id => known.has(id)));
}

/** The authors that the program can filter: the lead, the members in their order, then the others. */
export function authorsOf(
  { filters = [] }: TeamConversation,
  run: Pick<TeamRun, "members">
): readonly string[] {
  const names = filters.flatMap(id =>
    id.startsWith(MEMBER_FILTER) ? [id.slice(MEMBER_FILTER.length)] : []
  );
  const order = new Map(run.members.map((member, index) => [member.name, index]));
  const rank = (name: string) => order.get(name) ?? order.size;
  return names.sort((a, b) => rank(a) - rank(b));
}

export type ConversationRow =
  | {
      type: "message";
      key: string;
      message: TeamMessage;
      /** Number of the message right above. */
      above?: number;
    }
  | { type: "notes"; key: string; notes: TeamNotes }
  | { type: "quiet"; key: string; length: number }
  | { type: "new"; key: string };

export function keyOfMessage(number: number): string {
  return `message-${number}`;
}

/** A shorter pause is a part of the work. */
const QUIET_FROM_MS = 10 * 60_000;

/** Swarm repeats its reminder while nobody works. One reminder alone is a normal line. */
const REMINDERS = 2;

/**
 * The longest time between two moments in which nobody worked. It is zero when the timeline does not
 * cover both moments, because the panel then does not know it.
 */
export function quietTime(timeline: TeamTimeline | undefined, from: number, to: number): number {
  if (!timeline || from < timeline.from || to > timeline.to) return 0;
  const work = timeline.spans
    .filter(span => span.kind === "work" && span.from < to && (span.to ?? to) > from)
    .sort((a, b) => a.from - b.from);
  let edge = from;
  let longest = 0;
  for (const span of work) {
    longest = Math.max(longest, span.from - edge);
    edge = Math.max(edge, span.to ?? to);
  }
  return Math.max(longest, to - edge);
}

export interface ConversationRowsInput {
  /** The first message that was new when the tab opened. */
  newFrom?: number;
  /** Absent for a list with a filter, because the messages around a pause can be hidden. */
  quiet?: (from: number, to: number) => number;
}

/** The rows of the list, oldest first. A fold of the program stays one row. */
export function conversationRows(
  entries: readonly TeamFeedEntry[],
  { newFrom, quiet }: ConversationRowsInput = {}
): readonly ConversationRow[] {
  const rows: ConversationRow[] = [];
  let above: TeamMessage | undefined;
  let reminders: TeamMessage[] = [];
  let unread = newFrom;

  const markNew = (number: number) => {
    if (unread === undefined || number < unread) return;
    unread = undefined;
    rows.push({ type: "new", key: "new" });
  };

  const push = (message: TeamMessage) => {
    const { number } = message;
    markNew(number);
    rows.push({ type: "message", key: keyOfMessage(number), message, above: above?.number });
    above = message;
  };

  /** Writes the reminders since the last message. True when they became one quiet line. */
  const settle = (until?: number): boolean => {
    const held = reminders;
    const first = held[0];
    const last = held.at(-1);
    if (!first || !last) return false;
    reminders = [];
    const from = above?.at ?? first.at;
    const to = until ?? last.at;
    const length = from === undefined || to === undefined ? 0 : to - from;
    if (held.length < REMINDERS || length < QUIET_FROM_MS) {
      for (const message of held) push(message);
      return false;
    }
    markNew(last.number);
    rows.push({ type: "quiet", key: `quiet-${first.number}`, length });
    return true;
  };

  const pauseBefore = ({ at, number }: TeamMessage) => {
    if (above?.at === undefined || at === undefined) return;
    const length = quiet?.(above.at, at) ?? 0;
    if (length >= QUIET_FROM_MS) rows.push({ type: "quiet", key: `quiet-${number}`, length });
  };

  for (const entry of entries) {
    if (entry.type === "notes") {
      settle();
      markNew(entry.last);
      rows.push({ type: "notes", key: `notes-${entry.first}`, notes: entry });
    } else if (quiet && entry.kind === "system") {
      reminders.push(entry);
    } else {
      if (!settle(entry.at)) pauseBefore(entry);
      push(entry);
    }
  }
  settle();
  return rows;
}
