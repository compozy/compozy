import type { TranscriptEntry } from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import type { TranscriptMessage } from "@/data/sessions";

import { agentMessagesOf, markedRows, type MarkedRows } from "./agent-messages";
import { NO_DAY_CARDS, placeDayCards, type DayCards } from "./day-cards";
import {
  eventOf,
  steerOf,
  turnOutcomeOf,
  type Place,
  type Steer,
  type TurnOutcome,
} from "./event-model";
import { joinSenders, messageMetadata } from "./session-message-model";
import type { TranscriptRow } from "./transcript-rows";
import { turnRows } from "./turn-rows";
import { systemRows, userRows } from "./user-rows";
import { textOf } from "./values";

export type { TranscriptAttachment, TranscriptRow } from "./transcript-rows";

/** What one message says about the other messages and turns of the transcript. */
interface MessageFacts {
  turnId: string;
  /** A compaction or a report. It arrives between turns, or inside one, and is never a turn. */
  aside: boolean;
  steers: readonly Steer[];
  outcomes: readonly TurnOutcome[];
  replacedTurns: readonly string[];
}

const ASIDE_PARTS = new Set(["data-compozy-compaction", "data-compozy-report"]);

function readFacts(message: TranscriptMessage): MessageFacts {
  const turnId =
    textOf(messageMetadata(message).turn_id) ?? (message.role === "user" ? "" : message.id);
  const steers: Steer[] = [];
  const outcomes: TurnOutcome[] = [];
  const replacedTurns: string[] = [];
  for (const part of message.parts) {
    const event = eventOf(part);
    if (!event) continue;
    const steer = steerOf(event);
    if (steer) steers.push(steer);
    if (steer?.replacedTurn) replacedTurns.push(textOf(event.turn_id) ?? turnId);
    const outcome = turnOutcomeOf(event);
    if (outcome) outcomes.push(outcome.turnId ? outcome : { ...outcome, turnId });
  }
  return {
    turnId,
    aside: message.parts.length > 0 && message.parts.every(part => ASIDE_PARTS.has(part.type)),
    steers,
    outcomes,
    replacedTurns,
  };
}

// Applied messages are immutable, so each one is read once.
const factsByMessage = new WeakMap<TranscriptMessage, MessageFacts>();

function factsOf(message: TranscriptMessage): MessageFacts {
  let facts = factsByMessage.get(message);
  if (!facts) {
    facts = readFacts(message);
    factsByMessage.set(message, facts);
  }
  return facts;
}

/** The facts of the whole transcript, by the message or turn that they are about. */
interface TranscriptFacts {
  steers: ReadonlyMap<string, Steer>;
  outcomes: ReadonlyMap<string, TurnOutcome>;
  replaced: ReadonlySet<string>;
  /** The rows that the marks of the agent messages replace, by message ID. */
  marked: ReadonlyMap<string, MarkedRows>;
}

function transcriptFacts(
  messages: readonly TranscriptMessage[],
  marked: TranscriptFacts["marked"]
): TranscriptFacts {
  const prompts = new Map<string, string>();
  const steers = new Map<string, Steer>();
  const outcomes = new Map<string, TurnOutcome>();
  const replaced = new Set<string>();
  for (const message of messages) {
    if (message.role !== "user") continue;
    prompts.set(message.id, message.id);
    const authored = textOf(messageMetadata(message).message_id);
    if (authored) prompts.set(authored, message.id);
  }
  for (const message of messages) {
    const facts = factsOf(message);
    for (const steer of facts.steers) {
      const id = steer.messageId;
      const prompt = id && prompts.get(id);
      if (prompt) steers.set(prompt, steer).set(id, steer);
    }
    for (const outcome of facts.outcomes) {
      // The computer's own confirmation is stronger than a marker that arrives after it.
      if (outcomes.get(outcome.turnId)?.verified && !outcome.verified) continue;
      outcomes.set(outcome.turnId, outcome);
    }
    for (const turnId of facts.replacedTurns) replaced.add(turnId);
  }
  return { steers, outcomes, replaced, marked };
}

/** Messages that show together: one message to the agent, or the messages of one turn. */
interface Block {
  turnId: string;
  messages: TranscriptMessage[];
}

/** The computer splits a turn around a marker, so its messages in a row become one block. */
function blocksOf(messages: readonly TranscriptMessage[]): Block[] {
  const blocks: Block[] = [];
  let open: Block | null = null;
  let asides: TranscriptMessage[] = [];
  const closeAsides = () => {
    for (const aside of asides) blocks.push({ turnId: "", messages: [aside] });
    asides = [];
  };
  for (const message of messages) {
    const { turnId, aside } = factsOf(message);
    if (message.role === "assistant" && aside) {
      asides.push(message);
      continue;
    }
    if (message.role === "assistant" && open?.turnId === turnId) {
      open.messages.push(...asides, message);
      asides = [];
      continue;
    }
    closeAsides();
    const block: Block = { turnId, messages: [message] };
    blocks.push(block);
    open = message.role === "assistant" ? block : null;
  }
  closeAsides();
  return blocks;
}

/** The turn in progress. A new prompt names its own turn before the agent answers it. */
function liveTurnId(blocks: readonly Block[]): string {
  const last = blocks.findLast(({ messages: [first], turnId }) =>
    first?.role === "user" ? true : first?.role === "assistant" && turnId !== ""
  );
  return last?.turnId ?? "";
}

interface CachedRows {
  messages: readonly TranscriptMessage[];
  signature: string;
  rows: TranscriptRow[];
}

// A streamed token changes the last message only, so it builds the rows of its own turn only.
const rowsByBlock = new WeakMap<TranscriptMessage, CachedRows>();

function blockRows(
  block: Block,
  facts: TranscriptFacts,
  live: boolean,
  lastOfTurn: boolean,
  place: Place
): TranscriptRow[] {
  const [first] = block.messages;
  if (!first) return [];
  const marked = facts.marked.get(first.id);
  if (first.role === "user")
    return userRows(first, facts.steers.get(first.id) ?? null, place.locale, marked);
  if (first.role !== "assistant") return systemRows(first, place, marked);
  return turnRows({
    id: first.id,
    messages: block.messages,
    live,
    // A steer can split a turn. Only its last part says how the turn ended.
    outcome: (lastOfTurn && facts.outcomes.get(block.turnId)) || null,
    replaced: facts.replaced.has(block.turnId),
    ...place,
    steerShown: steer => steer.messageId !== null && facts.steers.has(steer.messageId),
    marked: facts.marked,
  });
}

/** Everything outside a block that changes its rows. */
function signatureOf(
  block: Block,
  facts: TranscriptFacts,
  live: boolean,
  lastOfTurn: boolean,
  { computerName, locale }: Place
): string {
  const [first] = block.messages;
  const outcome = lastOfTurn ? facts.outcomes.get(block.turnId) : undefined;
  const steer = first ? facts.steers.get(first.id) : undefined;
  const shown = block.messages.flatMap(message =>
    factsOf(message).steers.map(({ messageId }) => facts.steers.has(messageId ?? ""))
  );
  return JSON.stringify([
    live,
    computerName,
    locale,
    outcome,
    facts.replaced.has(block.turnId),
    steer && [steer.status, steer.position],
    shown,
    block.messages.map(({ id }) => [...(facts.marked.get(id) ?? [])]),
  ]);
}

/**
 * The rows of the loaded transcript, oldest first. `turnRunning` marks the last turn as live: its
 * work stays open. A finished turn puts its work behind one line. The rows hold text in the language
 * of `locale`, and their keys do not change with it. `atStart` says that the first message of the
 * session is loaded, so a message of another session there opened this one and keeps its card.
 * `dayCards` has the present card of each day of an always-on agent.
 */
export function transcriptRows(
  entries: readonly TranscriptEntry<TranscriptMessage>[],
  turnRunning: boolean,
  locale: Locale,
  computerName = m.mobile_transcript_your_computer({}, { locale }),
  atStart = true,
  dayCards: DayCards = NO_DAY_CARDS
): TranscriptRow[] {
  const place = { computerName, locale };
  const messages = entries.map(({ message }) => message);
  const { index } = agentMessagesOf(messages, { atStart, running: turnRunning });
  const facts = transcriptFacts(messages, markedRows(index));
  const blocks = blocksOf(messages);
  const liveTurn = turnRunning ? liveTurnId(blocks) : "";
  const lastBlocks = new Map(
    blocks
      .filter(block => block.messages[0]?.role === "assistant")
      .map(block => [block.turnId, block] as const)
  );
  const rows = blocks.flatMap(block => {
    const [first] = block.messages;
    if (!first) return [];
    const live = liveTurn !== "" && block.turnId === liveTurn;
    const lastOfTurn = lastBlocks.get(block.turnId) === block;
    const signature = signatureOf(block, facts, live, lastOfTurn, place);
    const cached = rowsByBlock.get(first);
    if (
      cached?.signature === signature &&
      cached.messages.length === block.messages.length &&
      cached.messages.every((message, index) => message === block.messages[index])
    ) {
      return cached.rows;
    }
    const built = blockRows(block, facts, live, lastOfTurn, place);
    rowsByBlock.set(first, { messages: block.messages, signature, rows: built });
    return built;
  });
  return joinSenders(placeDayCards(rows, dayCards, locale));
}
