/**
 * The messages feed as the Swarm program sends it: the filters, the search, the folds and the pages.
 * A view and a test then read the real block shape through `wireConversation`.
 */
import { wireConversation } from "../../lib/team-run/wire-feed";
import type {
  TeamConversation,
  TeamMessage,
  TeamMessageKind,
} from "../../lib/team-run/conversation-types";
import type { TeamRun } from "../../lib/team-run/types";
import type { PartEntry } from "../../lib/team-run/parts";
import { partKey } from "../../lib/team-run/parts";
import type { PanelBlock, PanelItem } from "../../types";
import { teamAction } from "./build-run";

const FEED_ID = "swarm-messages";
const PAGE = 50;

const WIRE_KIND: Record<TeamMessageKind, string> = {
  question: "question",
  decision: "decision",
  handoff: "handoff",
  problem: "blocked",
  result: "done",
  note: "note",
  system: "system",
};

const KIND_FILTERS = [
  "question",
  "decision",
  "handoff",
  "brief",
  "note",
  "blocked",
  "done",
  "error",
  "system",
].map(kind => `kind:${kind}`);

export interface ConversationQuery {
  filters: readonly string[];
  search: string;
  /** The first message of the window. Without it, the window has the newest messages. */
  first?: number;
  /** The last message of the window, after a jump. */
  last?: number;
}

export const DEFAULT_QUERY: ConversationQuery = { filters: [], search: "" };

export interface ConversationFixture {
  run: TeamRun;
  messages: readonly TeamMessage[];
  /** Number of the first unread message. */
  unreadFrom?: number;
  query?: ConversationQuery;
}

function isYou(name: string): boolean {
  return name === "you" || name === "operator";
}

function isHighlight({ from, to, kind }: TeamMessage): boolean {
  return isYou(from) || to.some(isYou) || (kind !== "note" && kind !== "system");
}

function wireItem(message: TeamMessage): PanelItem {
  const { number, at, from, to, kind, headline, body, replyTo, receipts, images } = message;
  return {
    id: String(number),
    number,
    time: at === undefined ? undefined : new Date(at).toISOString(),
    author: isYou(from) ? "operator" : from,
    via: from === "you" ? "panel" : undefined,
    to: to.map(name => (isYou(name) ? "operator" : name)),
    kind: WIRE_KIND[kind],
    headline,
    text: body.text,
    truncated: body.truncated,
    part: body.part,
    reply_to: replyTo,
    receipts: isYou(from)
      ? receipts.map(({ member, state, cause }) => ({
          name: member,
          state,
          cause: cause ? { code: cause } : null,
        }))
      : undefined,
    media: images.map(({ asset, title }) => ({ asset, caption: title })),
  };
}

function tabOf(name: string): string {
  return `member:${isYou(name) ? "operator" : name}`;
}

function hasText({ from, headline, body }: TeamMessage, search: string): boolean {
  return `${from} ${headline} ${body.text}`.toLowerCase().includes(search.toLowerCase());
}

/** The filter of a member finds the messages from and to that member. */
function matching(messages: readonly TeamMessage[], { filters, search }: ConversationQuery) {
  const kinds = filters.filter(id => id.startsWith("kind:"));
  const names = filters.filter(id => id.startsWith("member:"));
  return messages.filter(
    message =>
      (search === "" || hasText(message, search)) &&
      (kinds.length === 0 || kinds.includes(`kind:${WIRE_KIND[message.kind]}`)) &&
      (names.length === 0 ||
        [message.from, ...message.to].some(name => names.includes(tabOf(name))))
  );
}

function isFolded({ filters, search, last }: ConversationQuery): boolean {
  if (search !== "" || last !== undefined || filters.includes("all")) return false;
  return filters.includes("highlights") || filters.length === 0;
}

function notesRef(first: number): string {
  return `notes:${first}`;
}

function foldNotes(messages: readonly TeamMessage[]): readonly PanelItem[] {
  const items: PanelItem[] = [];
  for (const message of messages) {
    const { number } = message;
    const above = items.at(-1);
    if (isHighlight(message)) items.push(wireItem(message));
    else if (above?.kind === "fold") {
      items[items.length - 1] = { ...above, last: number, count: (above.count ?? 0) + 1 };
    } else {
      items.push({ kind: "fold", first: number, last: number, count: 1, part: notesRef(number) });
    }
  }
  return items;
}

/** The newest page. The highlights view counts the highlights, and it takes the notes with them. */
function pageBefore(
  messages: readonly TeamMessage[],
  query: ConversationQuery
): readonly TeamMessage[] {
  const counted = isFolded(query) ? messages.filter(isHighlight) : messages;
  const start = counted.slice(-PAGE)[0]?.number ?? 0;
  const complete = counted.length <= PAGE;
  return complete ? messages : messages.filter(({ number }) => number >= start);
}

export function feedBlock(fixture: ConversationFixture): PanelBlock {
  const { run, messages, unreadFrom, query = DEFAULT_QUERY } = fixture;
  const found = matching(messages, query);
  const { first, last = Number.MAX_SAFE_INTEGER } = query;
  const page =
    first === undefined
      ? pageBefore(found, query)
      : found.filter(({ number }) => number >= first && number <= last);
  const start = page[0]?.number ?? 0;
  const end = page.at(-1)?.number ?? 0;
  return {
    type: "feed",
    id: FEED_ID,
    role: "feed",
    filters: [
      "highlights",
      "all",
      ...run.members.map(({ name }) => `member:${name}`),
      "member:operator",
      ...KIND_FILTERS,
    ].map(id => ({ id, label: id })),
    items: [...(isFolded(query) ? foldNotes(page) : page.map(wireItem))],
    window: {
      first: start,
      last: end,
      total: found.length,
      has_earlier: found.some(({ number }) => number < start),
    },
    unread_from: unreadFrom,
    label: found.some(({ number }) => number > end) ? "Newest" : undefined,
  };
}

function composerBlock(run: TeamRun): PanelBlock | undefined {
  if (run.state === "finished") return undefined;
  const live = run.members.filter(({ state }) => state !== "finished" && state !== "closed");
  const action = teamAction("post", "Send");
  return {
    type: "composer",
    id: action.id,
    role: "composer",
    mentions: ["all", ...live.map(({ name }) => name), ...run.groups.map(({ id }) => id)],
    submit: { action: { ...action, fields: ["text"] }, field: "text" },
    hint: run.state === "paused" ? "The swarm is paused." : undefined,
  };
}

export function conversationOf(fixture: ConversationFixture): TeamConversation {
  const conversation = wireConversation(
    feedBlock(fixture),
    { parts: true },
    composerBlock(fixture.run)
  );
  if (!conversation) throw new Error("The fixture has no messages feed");
  return conversation;
}

/** The answer for each closed row of the highlights, for the store of the parts. */
export function notesParts(
  { messages }: Pick<ConversationFixture, "messages">,
  status: "ready" | "failed" = "ready"
): Readonly<Record<string, PartEntry>> {
  const entries: Record<string, PartEntry> = {};
  for (const { kind, first = 0, last = 0 } of foldNotes(messages)) {
    if (kind !== "fold") continue;
    const ref = notesRef(first);
    const items = messages.filter(({ number }) => number >= first && number <= last).map(wireItem);
    entries[partKey(ref, "")] = {
      kind: "notes",
      ref,
      first: "",
      // A part that failed goes when its last view closes it.
      users: status === "failed" ? 1 : 0,
      status,
      pages: status === "failed" ? [] : [{ ref, blocks: [{ type: "feed", items }] }],
      wanted: "",
    };
  }
  return entries;
}

export interface FeedPayload {
  filters?: readonly string[];
  query?: string;
  first?: number;
  last?: number;
  citation?: boolean;
}

/** The query after an event of the view. `focus` changes only the unread mark. */
export function nextQuery(
  query: ConversationQuery,
  handler: string,
  payload: FeedPayload,
  messages: readonly TeamMessage[]
): ConversationQuery {
  if (handler === "filter") {
    return { filters: payload.filters ?? [], search: payload.query ?? "" };
  }
  if (handler !== "range") return query;
  if (payload.citation) return { ...DEFAULT_QUERY, first: payload.first, last: payload.last };
  const { last = 0 } = payload;
  const older = matching(messages, query).filter(({ number }) => number <= last);
  return { ...query, first: pageBefore(older, query)[0]?.number ?? query.first };
}
