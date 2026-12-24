/** Messages that only Conversation shows: receipts, reminders and a long run. */
import type { TeamMessage, TeamReceipt } from "../../lib/team-run/conversation-types";
import type { TeamAttention, TeamRun } from "../../lib/team-run/types";
import { MINUTE } from "./members";
import { teamMessages } from "./messages";

/** The question of `s2-native` as an item of the program. */
export const FEED_QUESTION: TeamAttention = {
  id: "question-134",
  code: "question",
  title: "Should a page stay signed in when you move it to another window?",
  member: "s2-native",
  actions: [],
};

/** The number of the first message that the operator did not read. */
export const UNREAD_FROM = 119;

/** The message of the operator with one state for each reader. */
export function withReceipts(
  run: TeamRun,
  receipts: readonly TeamReceipt[]
): readonly TeamMessage[] {
  return teamMessages(run, { sent: true }).map(message =>
    message.from === "you"
      ? { ...message, to: receipts.map(({ member }) => member), receipts }
      : message
  );
}

function reminder(number: number, at: number): TeamMessage {
  const text = "Nobody works now, and the tasks are still open.";
  return {
    type: "message",
    number,
    at,
    from: "system",
    to: ["lead"],
    kind: "system",
    headline: text,
    body: { text, truncated: false },
    receipts: [],
    images: [],
  };
}

/** The reminders of Swarm in a pause of 39 minutes. */
export function withReminders(
  run: TeamRun,
  messages: readonly TeamMessage[]
): readonly TeamMessage[] {
  const start = run.startedAt ?? 0;
  const reminders = [70, 80, 90].map((minute, index) =>
    reminder(30 + index, start + minute * MINUTE)
  );
  return [...messages, ...reminders].sort((a, b) => a.number - b.number);
}

const TALK = [
  "The first check is green. I continue with the next one.",
  "I read the shared messages. Nothing changes for my part.",
  "The page opens in 0.4 seconds now. It took 1.1 seconds before.",
  "I wait for the size of the window, and I write the notes until then.",
  "One small text is wrong in Portuguese. I repair it with my next change.",
];

/** 382 messages: the conversation of the run, and short notes of the team between them. */
export function volumeMessages(run: TeamRun): readonly TeamMessage[] {
  const known = new Map(teamMessages(run).map(message => [message.number, message]));
  const authors = run.members.filter(({ state }) => state !== "ready");
  const start = run.startedAt ?? 0;
  // The run has 194 minutes. The last known message stays the last one of its time.
  return Array.from({ length: 382 }, (_, index): TeamMessage => {
    const number = index + 1;
    const message = known.get(number);
    if (message) return message;
    const author = authors[(number * 7) % authors.length];
    const text = TALK[number % TALK.length] ?? "";
    const minute = number <= 136 ? (number / 136) * 189 : 189 + ((number - 136) / 246) * 5;
    return {
      type: "message",
      number,
      at: start + Math.round(minute * MINUTE),
      from: author?.name ?? "lead",
      to: ["lead"],
      kind: number % 29 === 0 ? "handoff" : "note",
      headline: text,
      body: { text, truncated: false },
      receipts: [],
      images: [],
    };
  });
}
