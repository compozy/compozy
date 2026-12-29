/**
 * The answers that the owner gives on the map. The next snapshot can come late, so a session with
 * an accepted answer stops asking at once. A new question has another id and shows again.
 */
import { useRef, useState } from "react";

import type { FleetSession, FleetSnapshot, OnAnswer } from "../../contract";

export type AnswerState =
  | { status: "pending"; choiceId: string }
  /** Without a message the request broke before the computer gave a reason. */
  | { status: "failed"; choiceId: string; message: string | null };

/** The last accepted answer. Each one is a new object, so the same session can tell it again. */
export interface AnswerNews {
  session: FleetSession;
  result: "answered" | "answered_elsewhere";
}

interface Entries {
  open: ReadonlyMap<string, AnswerState>;
  settled: ReadonlySet<string>;
}

const NONE: Entries = { open: new Map(), settled: new Set() };

/** Two computers can use the same session id and the same question id. */
function keyOf({ computerId, id, interaction }: FleetSession): string | null {
  return interaction ? JSON.stringify([computerId, id, interaction.id]) : null;
}

/** The snapshot in which every session with an accepted answer works again. */
function withAnswers(snapshot: FleetSnapshot, settled: ReadonlySet<string>): FleetSnapshot {
  const isSettled = (session: FleetSession) => {
    const key = keyOf(session);
    return key !== null && settled.has(key);
  };
  if (settled.size === 0 || !snapshot.sessions.some(isSettled)) return snapshot;
  return {
    ...snapshot,
    sessions: snapshot.sessions.map((session): FleetSession => {
      if (!isSettled(session)) return session;
      const { interaction: _interaction, question: _question, ...rest } = session;
      return { ...rest, state: "working" };
    }),
  };
}

export interface Answers {
  snapshot: FleetSnapshot;
  news: AnswerNews | null;
  stateOf: (session: FleetSession) => AnswerState | null;
  answer: (session: FleetSession, choiceId: string) => Promise<void>;
}

/** `onSettle` runs before the card goes away, while its controls still exist. */
export function useAnswers(
  snapshot: FleetSnapshot,
  onAnswer: OnAnswer,
  onSettle?: (session: FleetSession) => void
): Answers {
  const [entries, setEntries] = useState(NONE);
  const [news, setNews] = useState<AnswerNews | null>(null);
  /** The answers on their way. A second press in the same frame does not see the new state. */
  const running = useRef(new Set<string>());

  const setOpen = (key: string, state: AnswerState) =>
    setEntries(now => ({ ...now, open: new Map(now.open).set(key, state) }));

  const answer = async (session: FleetSession, choiceId: string) => {
    const key = keyOf(session);
    if (key === null || running.current.has(key)) return;
    running.current.add(key);
    setOpen(key, { status: "pending", choiceId });
    const result = await onAnswer(session, choiceId).catch(() => null);
    running.current.delete(key);
    if (result === null || result.outcome === "failed") {
      setOpen(key, { status: "failed", choiceId, message: result?.message ?? null });
      return;
    }
    onSettle?.(session);
    setNews({ session, result: result.outcome });
    setEntries(now => {
      const open = new Map(now.open);
      open.delete(key);
      return { open, settled: new Set(now.settled).add(key) };
    });
  };

  return {
    snapshot: withAnswers(snapshot, entries.settled),
    news,
    stateOf: session => entries.open.get(keyOf(session) ?? "") ?? null,
    answer,
  };
}
