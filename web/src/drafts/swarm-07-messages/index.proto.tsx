/**
 * Swarm · Messages prototype (`swarm-07-messages`): covers every S8 state.
 * Every state configures its initial scroll target so its subject lands in view
 * at 1396 by 693 with no manual scroll.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  FINISHED_MESSAGES,
  NORMAL_MESSAGES,
  NOT_WOKEN_MESSAGES,
  PAUSED_MESSAGES,
  VOLUME_MESSAGES,
  VOLUME_UNREAD_FROM,
} from "../swarm-shared/fixtures/messages";
import {
  FINISHED_SWARM,
  NORMAL_SWARM,
  PAUSED_OPERATOR_SWARM,
  STARTING_SWARM,
  VOLUME_SWARM,
} from "../swarm-shared/fixtures/swarm";
import { MessagesScreen, type MessagesPreset } from "./messages-screen";

export const meta = definePrototype({
  title: "Swarm · Messages",
  spec: "swarm",
  surface: "S8",
  route: "/sessions/$id",
  states: [
    { id: "live", label: "S8 - Messages - live feed" },
    { id: "empty", label: "S8 - Messages - empty" },
    { id: "unread", label: "S8 - Messages - unread divider (298 messages)" },
    { id: "filter-member", label: "S8 - Messages - filtered by member" },
    { id: "filter-mentions", label: "S8 - Messages - mentions me" },
    { id: "search", label: "S8 - Messages - search matches" },
    { id: "no-match", label: "S8 - Messages - no match" },
    { id: "long-message", label: "S8 - Messages - 32 KiB message clamped" },
    { id: "citation-jump", label: "S8 - Messages - citation jump marked" },
    { id: "scrolled-up", label: "S8 - Messages - scrolled up with new messages" },
    { id: "compose-mention", label: "S8 - Messages - composer with @ mention menu" },
    { id: "paused", label: "S8 - Messages - paused (wakes held)" },
    { id: "not-woken", label: "S8 - Messages - member not woken" },
    { id: "finished", label: "S8 - Messages - finished (read-only)" },
  ],
});

const BASE: MessagesPreset = {
  swarm: NORMAL_SWARM,
  messages: NORMAL_MESSAGES,
};

const PRESETS: Record<string, MessagesPreset> = {
  live: BASE,
  empty: {
    swarm: STARTING_SWARM,
    messages: [],
    railPreset: "empty-members",
  },
  unread: {
    swarm: VOLUME_SWARM,
    messages: VOLUME_MESSAGES,
    unreadFromSeq: VOLUME_UNREAD_FROM,
    initialFocusKey: `msg-${VOLUME_UNREAD_FROM}`,
    initialAlign: "start",
  },
  "filter-member": {
    swarm: NORMAL_SWARM,
    messages: NORMAL_MESSAGES,
    initialMemberFilter: "backfill",
  },
  "filter-mentions": {
    swarm: NORMAL_SWARM,
    messages: NORMAL_MESSAGES,
    initialKindFilter: "mentions_me",
  },
  search: {
    swarm: NORMAL_SWARM,
    messages: NORMAL_MESSAGES,
    initialSearch: "ledger_entries",
    initialAtTop: true,
  },
  "no-match": {
    swarm: NORMAL_SWARM,
    messages: NORMAL_MESSAGES,
    initialSearch: "stripe-v1-legacy",
  },
  "long-message": {
    swarm: VOLUME_SWARM,
    messages: VOLUME_MESSAGES,
    initialFocusKey: "msg-284",
    initialAlign: "start",
  },
  "citation-jump": {
    swarm: NORMAL_SWARM,
    messages: NORMAL_MESSAGES,
    initialFocusKey: "msg-12",
    initialAlign: "center",
    initialMarkedSeq: 12,
    initialFlashSeq: 12,
  },
  "scrolled-up": {
    swarm: VOLUME_SWARM,
    messages: VOLUME_MESSAGES.slice(40),
    earlierMessages: VOLUME_MESSAGES.slice(0, 40),
    unreadFromSeq: VOLUME_UNREAD_FROM,
    initialScrolledUp: true,
    initialAtTop: true,
    initialNewCount: 8,
  },
  "compose-mention": {
    swarm: NORMAL_SWARM,
    messages: NORMAL_MESSAGES,
    initialDraft: "@",
    defaultMentionMenuOpen: true,
  },
  paused: {
    swarm: PAUSED_OPERATOR_SWARM,
    messages: PAUSED_MESSAGES,
  },
  "not-woken": {
    swarm: {
      ...NORMAL_SWARM,
      members: NORMAL_SWARM.members.map(m =>
        m.name === "api"
          ? { ...m, state: "standing_by", waitingOn: undefined, statusLine: "Stopped by you" }
          : m
      ),
    },
    messages: NOT_WOKEN_MESSAGES,
    stoppedMembers: ["api"],
  },
  finished: {
    swarm: FINISHED_SWARM,
    messages: FINISHED_MESSAGES,
  },
};

export default function SwarmMessagesPrototype({ state }: PrototypeProps) {
  return <MessagesScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
