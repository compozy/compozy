/** Who wrote what, and which messages belong together. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_conversation";

import { activityPeople, OPERATOR_NAMES, type ActivityPerson } from "./activity-people";
import { threadsOf } from "./activity-talk";
import { formatTeamList } from "./format";
import type { TeamFeedEntry, TeamMessage } from "./conversation-types";
import type { TeamMark, TeamRun } from "./types";

export interface ConversationTalk {
  people: readonly ActivityPerson[];
  personOf: ReadonlyMap<string, ActivityPerson>;
  /** The loaded messages by number. */
  messages: ReadonlyMap<number, TeamMessage>;
  /** The loaded decisions, the newest one first. */
  decisions: readonly TeamMark[];
  /** Threads with more than one loaded message, the newest one first. */
  threads: readonly (readonly TeamMark[])[];
  /** The thread of a message by its number. */
  threadOf: ReadonlyMap<number, readonly TeamMark[]>;
  /** The questions that still wait for the operator, by the number of the message. */
  asking: ReadonlySet<string>;
}

export function isOperator(name: string): boolean {
  return OPERATOR_NAMES.includes(name);
}

export function messagesOf(entries: readonly TeamFeedEntry[]): readonly TeamMessage[] {
  return entries.flatMap(entry => (entry.type === "message" ? [entry] : []));
}

/** The message as the talk charts read it. A message without a time cannot stand in a chart. */
function markOf(message: TeamMessage): readonly TeamMark[] {
  const { number, at, from, to, kind, headline, replyTo } = message;
  if (at === undefined) return [];
  return [{ id: `message:${number}`, member: from, to, at, kind, number, headline, replyTo }];
}

/** `messages` can hold the same message two times. The last one is the newest. */
export function conversationTalk(run: TeamRun, messages: readonly TeamMessage[]): ConversationTalk {
  const people = activityPeople(run, run.activity?.timeline.lanes ?? []);
  const byNumber = new Map(messages.map(message => [message.number, message]));
  const marks = [...byNumber.values()]
    .filter(message => message.kind !== "system")
    .sort((a, b) => a.number - b.number)
    .flatMap(markOf);
  const threads = threadsOf(marks);
  return {
    people,
    personOf: new Map(people.map(person => [person.id, person])),
    messages: byNumber,
    decisions: marks.filter(mark => mark.kind === "decision").reverse(),
    threads,
    threadOf: new Map(threads.flatMap(thread => thread.map(mark => [mark.number, thread]))),
    // The program names the item of a question with the number of its message.
    asking: new Set(run.attention.flatMap(item => (item.code === "question" ? [item.id] : []))),
  };
}

/** `You` wrote in this panel. `Operator` is the same person on another surface. */
export function authorText(name: string, locale: Locale): string {
  if (name === "you") return m.swarm_conversation_you({}, { locale });
  return name === "operator" ? m.swarm_conversation_operator({}, { locale }) : name;
}

/** A message to the operator always reaches the person that reads this panel. */
export function readerText(name: string, locale: Locale): string {
  return isOperator(name) ? m.swarm_conversation_you({}, { locale }) : name;
}

/** The readers inside a sentence. A long list keeps the first name and counts the others. */
export function readersText(names: readonly string[], locale: Locale): string {
  const [first] = names;
  if (first === undefined) return m.swarm_conversation_nobody({}, { locale });
  const words = names.map(name =>
    isOperator(name) ? m.swarm_conversation_you_inside({}, { locale }) : name
  );
  if (names.length <= 2) return formatTeamList(words, locale);
  return m.swarm_conversation_name_and_more(
    { name: words[0] ?? first, count: names.length - 1 },
    { locale }
  );
}

/** The question of this message still waits for the operator. */
export function needsOperator(message: TeamMessage, talk: ConversationTalk): boolean {
  return (
    message.kind === "question" &&
    message.to.some(isOperator) &&
    talk.asking.has(String(message.number))
  );
}
