import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { TeamReceipt } from "../../../lib/team-run/conversation-types";
import type { TeamRun } from "../../../lib/team-run/types";
import {
  FEED_QUESTION,
  UNREAD_FROM,
  volumeMessages,
  withReceipts,
  withReminders,
} from "../../../mocks/team-run/conversation-messages";
import { notesParts } from "../../../mocks/team-run/conversation-program";
import {
  ConversationScene,
  type ConversationSceneProps,
} from "../../../mocks/team-run/conversation-scene";
import { teamMessages } from "../../../mocks/team-run/messages";
import { DELIVERED_RUN } from "../../../mocks/team-run/results";
import { PAUSED_RUN, STARTING_RUN, VOLUME_RUN, WORKING_RUN } from "../../../mocks/team-run/runs";

export const meta = definePrototype({
  title: "Team conversation",
  spec: "swarm-ui",
  surface: "Session panel",
  route: "/sessions/$id",
  states: [
    { id: "highlights", label: "The messages that matter, open on the newest one" },
    { id: "notes-open", label: "The notes between two highlights, open in place" },
    { id: "notes-failed", label: "The notes between two highlights did not load" },
    { id: "all", label: "Every message, with the quiet time marked" },
    { id: "one-member", label: "Only the messages of s1-stream" },
    { id: "decisions", label: "Only the decisions" },
    { id: "message-open", label: "One message open, with the thread it belongs to" },
    { id: "long-report", label: "A long report open" },
    { id: "text-loading", label: "A long report open while its complete text loads" },
    { id: "search", label: "Search finds messages in every report" },
    { id: "search-empty", label: "Search finds nothing" },
    { id: "receipt", label: "Your message was read by the member" },
    { id: "receipt-waiting", label: "Your message waits for the member" },
    { id: "receipt-not-delivered", label: "Your message did not reach two members" },
    { id: "paused", label: "The swarm is paused" },
    { id: "empty", label: "No messages yet" },
    { id: "finished", label: "The swarm is finished" },
    { id: "volume", label: "26 members and 382 messages" },
    { id: "narrow", label: "Panel at its smallest width, 360 px" },
    { id: "wide", label: "Wide panel, 1090 px: the decisions and threads stand beside the chat" },
    { id: "wide-open", label: "Wide panel: the open report stands beside the chat" },
  ],
});

function withQuestion(run: TeamRun): TeamRun {
  return { ...run, attention: [...run.attention, FEED_QUESTION] };
}

const RUN = withQuestion(WORKING_RUN);
const MESSAGES = teamMessages(RUN);
const BASE: ConversationSceneProps = {
  run: RUN,
  messages: MESSAGES,
  unreadFrom: UNREAD_FROM,
  parts: notesParts({ messages: MESSAGES }),
};

function sent(...receipts: readonly TeamReceipt[]): ConversationSceneProps {
  return { ...BASE, messages: withReceipts(RUN, receipts) };
}

const REPORT = 131;

/** The tree has only the start of the report, and no answer comes. */
const CUT_REPORT = MESSAGES.map(message =>
  message.number === REPORT
    ? {
        ...message,
        body: { text: message.body.text.slice(0, 420), truncated: true, part: "text:131" },
      }
    : message
);

const VOLUME_MESSAGES = volumeMessages(VOLUME_RUN);

const PRESETS: Record<string, ConversationSceneProps> = {
  highlights: BASE,
  "notes-open": { ...BASE, view: { unfolded: [118, 136] } },
  "notes-failed": {
    ...BASE,
    parts: notesParts({ messages: MESSAGES }, "failed"),
    view: { unfolded: [118] },
  },
  all: {
    ...BASE,
    messages: withReminders(RUN, MESSAGES),
    filter: { view: "all" },
  },
  "one-member": { ...BASE, filter: { member: "s1-stream" } },
  decisions: { ...BASE, filter: { view: "decision" } },
  "message-open": { ...BASE, view: { opened: 126 } },
  "long-report": { ...BASE, view: { opened: REPORT } },
  "text-loading": { ...BASE, messages: CUT_REPORT, view: { opened: REPORT } },
  search: {
    ...BASE,
    view: { searching: true },
    filter: { query: "resize" },
  },
  "search-empty": {
    ...BASE,
    view: { searching: true },
    filter: { query: "invoice" },
  },
  receipt: sent({ member: "s1-stream", state: "read" }),
  "receipt-waiting": sent(
    { member: "s1-stream", state: "waiting" },
    { member: "s5-window", state: "not_confirmed" }
  ),
  "receipt-not-delivered": sent(
    { member: "lead", state: "read" },
    { member: "s1-stream", state: "not_notified", cause: "stopped" },
    { member: "s3-contracts", state: "not_delivered" }
  ),
  paused: { ...BASE, run: PAUSED_RUN, draft: "@s1-stream Keep the scroll test short." },
  empty: { run: STARTING_RUN, messages: [] },
  finished: {
    ...BASE,
    run: DELIVERED_RUN,
    messages: teamMessages(DELIVERED_RUN),
    unreadFrom: undefined,
  },
  volume: {
    ...BASE,
    run: withQuestion(VOLUME_RUN),
    messages: VOLUME_MESSAGES,
    parts: notesParts({ messages: VOLUME_MESSAGES }),
    unreadFrom: 371,
  },
  narrow: { ...BASE, width: 360 },
  wide: { ...BASE, width: 1090 },
  "wide-open": { ...BASE, view: { opened: REPORT }, width: 1090 },
};

export default function ConversationPrototype({ state }: PrototypeProps) {
  return <ConversationScene key={state} {...(PRESETS[state] ?? BASE)} />;
}
