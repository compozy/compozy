import { createStoreLogic, type EnqueueObject, type ExtractEvents } from "@xstate/store";

import { FEED_EVENT, FEED_RANGE_PAGE } from "../lib/panel-feed";
import {
  DEFAULT_FILTER,
  filterIds,
  isKindView,
  isNarrowed,
  type ConversationFilter,
  type ConversationView,
} from "../lib/team-run/conversation";
import type { TeamMessage } from "../lib/team-run/conversation-types";

/** Messages before a cited one, so the reader sees what it answers. */
const CITATION_LEAD = 10;

/** The page around a message has no filter. */
const ALL_MESSAGES: ConversationFilter = { ...DEFAULT_FILTER, view: "all" };

export interface ConversationTarget {
  number: number;
  /** The first message of the page that the program must send. Absent before the request. */
  from?: number;
}

export interface ConversationState {
  filter: ConversationFilter;
  searching: boolean;
  /** The open message. */
  opened: number | null;
  /** Its content, for a message that is in no loaded page, such as a note of a closed row. */
  held: TeamMessage | null;
  /** The message that the list must show. */
  target: ConversationTarget | null;
  /** The message that flashes one time. */
  marked: number | null;
  /** The first messages of the open note rows. */
  unfolded: readonly number[];
  /** Changes when the list starts again at its newest message. */
  epoch: number;
}

type NoPayload = Record<never, never>;

type ConversationEmitted = {
  /** An event for the program. */
  sent: { handler: string; payload: Record<string, unknown> };
  /** The list must go to its end. */
  followed: NoPayload;
};

type ConversationEvents = {
  viewPicked: { view: ConversationView };
  memberPicked: { member: string | null };
  queryChanged: { query: string };
  searchOpened: NoPayload;
  searchClosed: NoPayload;
  messageOpened: { number: number; message?: TeamMessage };
  messageClosed: NoPayload;
  /** Another surface asked for a message. The program already sends its page, without a filter. */
  messageRequested: { number: number };
  /** Shows a message in the list. */
  jumped: { number: number };
  /** The message of the jump is not in the list. The payload is the page that the list has. */
  targetMissing: { first: number; last: number; newer: boolean };
  targetReached: NoPayload;
  markEnded: NoPayload;
  notesToggled: { first: number };
  newestRequested: NoPayload;
  highlightsRequested: NoPayload;
  /** The operator wrote a message. `newer` is true when the list does not hold the newest one. */
  messageSent: { newer: boolean };
  /** The operator saw every message to this number. */
  read: { through: number };
  /** The program lost its filter, for example after a new connection. */
  filterLost: NoPayload;
};

type Enqueue = EnqueueObject<
  ConversationState,
  ExtractEvents<ConversationEmitted>,
  ConversationEvents
>;

const INITIAL: ConversationState = {
  filter: DEFAULT_FILTER,
  searching: false,
  opened: null,
  held: null,
  target: null,
  marked: null,
  unfolded: [],
  epoch: 0,
};

function sendFilter(filter: ConversationFilter, enqueue: Enqueue) {
  enqueue.emit.sent({
    handler: FEED_EVENT.filter,
    payload: { filters: filterIds(filter), query: filter.query },
  });
}

/** A new filter starts at its newest message. */
function filtered(
  state: ConversationState,
  change: Partial<ConversationFilter>,
  enqueue: Enqueue
): ConversationState {
  const filter = { ...state.filter, ...change };
  sendFilter(filter, enqueue);
  return { ...state, filter, target: null, marked: null, unfolded: [], epoch: state.epoch + 1 };
}

/** The program answers with all messages from this one, without a filter, until its page is full. */
function pageAsked(
  state: ConversationState,
  target: ConversationTarget,
  from: number,
  enqueue: Enqueue
): ConversationState {
  enqueue.emit.sent({
    handler: FEED_EVENT.range,
    payload: { first: from, last: from + FEED_RANGE_PAGE - 1, citation: true },
  });
  return {
    ...state,
    filter: ALL_MESSAGES,
    searching: false,
    unfolded: [],
    target: { ...target, from },
  };
}

/** The view state of one Conversation tab. The program keeps the messages and applies the filter. */
export const teamConversationLogic = createStoreLogic<
  ConversationState,
  ConversationEvents,
  ConversationEmitted,
  Partial<ConversationState> | undefined
>({
  context: initial => ({ ...INITIAL, ...initial }),
  on: {
    viewPicked: (state, { view }, enqueue) =>
      state.filter.view === view ? undefined : filtered(state, { view }, enqueue),
    memberPicked: (state, { member }, enqueue) =>
      state.filter.member === member ? undefined : filtered(state, { member }, enqueue),
    queryChanged: (state, { query }, enqueue) =>
      state.filter.query === query.trim()
        ? undefined
        : filtered(state, { query: query.trim() }, enqueue),
    searchOpened: state => ({ ...state, searching: true }),
    searchClosed: (state, _event, enqueue) => ({
      ...(state.filter.query === "" ? state : filtered(state, { query: "" }, enqueue)),
      searching: false,
    }),
    messageOpened: (state, { number, message }) => ({
      ...state,
      opened: number,
      held: message ?? null,
    }),
    messageClosed: state =>
      state.opened === null ? undefined : { ...state, opened: null, held: null },
    messageRequested: (state, { number }) => ({
      ...state,
      filter: ALL_MESSAGES,
      searching: false,
      unfolded: [],
      opened: number,
      held: null,
      target: { number, from: number },
      marked: number,
    }),
    jumped: (state, { number }) => ({
      ...state,
      target: { number },
      marked: number,
    }),
    targetMissing: (state, { first, last, newer }, enqueue) => {
      const { target } = state;
      if (!target) return undefined;
      const { number, from } = target;
      if (from === undefined) {
        return pageAsked(state, target, Math.max(1, number - CITATION_LEAD), enqueue);
      }
      // The page did not come yet, or the swarm has no message with this number.
      if (first !== from || last >= number || !newer) return undefined;
      // Long messages fill a page before the target, so the target then starts its own page.
      return pageAsked(state, target, number, enqueue);
    },
    targetReached: state => (state.target === null ? undefined : { ...state, target: null }),
    markEnded: state => (state.marked === null ? undefined : { ...state, marked: null }),
    notesToggled: (state, { first }) => ({
      ...state,
      unfolded: state.unfolded.includes(first)
        ? state.unfolded.filter(item => item !== first)
        : [...state.unfolded, first],
    }),
    newestRequested: (state, _event, enqueue) => filtered(state, {}, enqueue),
    highlightsRequested: (state, _event, enqueue) => filtered(state, DEFAULT_FILTER, enqueue),
    messageSent: (state, { newer }, enqueue) => {
      const narrowed = isNarrowed(state.filter);
      if (!narrowed && !newer) {
        enqueue.emit.followed();
        return undefined;
      }
      // A filter can hide the new message.
      const next = filtered(state, narrowed ? DEFAULT_FILTER : {}, enqueue);
      return { ...next, searching: false };
    },
    read: (_state, { through }, enqueue) => {
      enqueue.emit.sent({ handler: FEED_EVENT.focus, payload: { read_through: through } });
      return undefined;
    },
    filterLost: (state, _event, enqueue) => {
      const { filter } = state;
      const isDefault = !isNarrowed(filter) && filter.view === DEFAULT_FILTER.view;
      if (!isDefault) sendFilter(filter, enqueue);
      return undefined;
    },
  },
});

export type TeamConversationStore = ReturnType<typeof teamConversationLogic.createStore>;

/** The same kind again returns to the highlights. */
export function nextView(current: ConversationView, picked: ConversationView): ConversationView {
  return current === picked && isKindView(picked) ? "highlights" : picked;
}
