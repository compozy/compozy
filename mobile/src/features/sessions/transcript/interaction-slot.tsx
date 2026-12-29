import {
  interactionBlocksAgent,
  isPermissionOfInteraction,
  needsYouItemKey,
  type PendingInteraction,
  type PermissionRequest,
} from "@compozy/client-core";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { View } from "react-native";
import Animated, { FadeInDown, FadeOut, ReduceMotion } from "react-native-reanimated";

import { heldNeedsAttention } from "@/data/held-actions";
import type { SessionRef } from "@/data/sessions";
import { HeldDockReceipt } from "@/features/needs-you/held-action-card";
import { OutcomeReceipt } from "@/features/needs-you/card-parts";
import { useAnswerActions, useNeedsYouSnapshot } from "@/features/needs-you/needs-you-context";
import {
  answerStateOf,
  MOVED_CARDS_GUARD_MS,
  type NeedsYouEntry,
  type NeedsYouSnapshot,
} from "@/features/needs-you/needs-you-store";
import { RequestDock, type RequestDockProps } from "@/features/needs-you/request-card";
import { isQuestion, isReach } from "@/features/needs-you/request-entry";

/** Time to read an outcome. After it, the line leaves the screen. */
const OUTCOME_MS = 8_000;
/** The smallest space under a dock on a phone without a home indicator. */
const MIN_BOTTOM = 12;

/** `--duration-base` and `--duration-fast`. */
const DOCK_ENTER = FadeInDown.duration(180).reduceMotion(ReduceMotion.System);
const LINE_LEAVE = FadeOut.duration(120).reduceMotion(ReduceMotion.System);

export interface InteractionSlotProps {
  session: SessionRef;
  computerName: string;
  /** Project and computer, "platform · Studio MacBook Pro". */
  place: string;
  /** Pending permission requests and questions of the session, oldest first. */
  interactions: readonly PendingInteraction[];
  /**
   * The undecided permission requests of the loaded transcript. Each one carries the exact
   * command, file, or tool input.
   */
  permissions: readonly PermissionRequest[];
  /** Space of the home indicator. */
  bottomInset: number;
  /** Reads the session again after an answer. */
  onChanged(): void;
  /** The composer. Its owner keeps the draft, so the text returns after the answer. */
  children: ReactNode;
}

/** The answered requests of the session. They already left its pending requests. */
function answeredEntries(snapshot: NeedsYouSnapshot, session: SessionRef): NeedsYouEntry[] {
  return snapshot.touched.filter(
    ({ item, phase }) =>
      phase.kind === "settled" &&
      item.computerId === session.computerId &&
      item.interaction.session_id === session.sessionId
  );
}

function pendingEntries(
  snapshot: NeedsYouSnapshot,
  {
    session,
    computerName,
    interactions,
    permissions,
  }: Pick<InteractionSlotProps, "session" | "computerName" | "interactions" | "permissions">
) {
  const pending = interactions.map((interaction): NeedsYouEntry => {
    const key = needsYouItemKey(session.computerId, interaction);
    return {
      item: {
        key,
        computerId: session.computerId,
        computerName,
        session: { id: session.sessionId, workspace_id: session.workspaceId },
        interaction,
      },
      permission:
        permissions.find(request => isPermissionOfInteraction(request, interaction)) ?? null,
      ...answerStateOf(snapshot, key),
      canAnswerSet: snapshot.canAnswerSet?.(session.computerId),
    };
  });
  for (const entry of snapshot.entries) {
    if (
      entry.held &&
      (entry.phase.kind !== "settled" || heldNeedsAttention(entry.held)) &&
      entry.item.computerId === session.computerId &&
      entry.item.interaction.session_id === session.sessionId
    )
      pending.push(entry);
  }
  return pending;
}

function unseenOutcomes(
  answered: readonly NeedsYouEntry[],
  pending: readonly NeedsYouEntry[],
  seen: ReadonlySet<string>
) {
  const listed = new Set(pending.map(({ item }) => item.key));
  return [
    ...answered.filter(entry => !listed.has(entry.item.key) && !heldNeedsAttention(entry.held)),
    ...pending.filter(({ phase, held }) => phase.kind === "settled" && !held),
  ].filter(({ item }) => !seen.has(item.key));
}

/** The requests to answer now: the ones that stop the agent first, and then the other ones. */
function askLine(waiting: readonly NeedsYouEntry[]) {
  const blocking = waiting.filter(
    ({ item, held }) => !held && interactionBlocksAgent(item.interaction)
  );
  return { asks: blocking.length > 0 ? blocking : waiting, blocks: blocking.length > 0 };
}

/**
 * The bottom of an open session. A request that stops the agent takes the place of the composer,
 * as on the desktop (M8, M9). The answers go through the store of the queue, so the queue and the
 * session show the same state.
 */
export function InteractionSlot({
  session,
  computerName,
  place,
  interactions,
  permissions,
  bottomInset,
  onChanged,
  children,
}: InteractionSlotProps) {
  const snapshot = useNeedsYouSnapshot();
  const { decide, answer, setDraft } = useAnswerActions();
  const answered = answeredEntries(snapshot, session);
  // An outcome from before this screen opened is old news.
  const [seen, setSeen] = useState<ReadonlySet<string>>(
    () =>
      new Set(answered.filter(entry => !heldNeedsAttention(entry.held)).map(({ item }) => item.key))
  );
  const [heldKey, setHeldKey] = useState<string | null>(null);

  const pending = pendingEntries(snapshot, { session, computerName, interactions, permissions });
  const outcomes = unseenOutcomes(answered, pending, seen);

  const { asks, blocks } = askLine(
    pending.filter(({ phase, held }) => phase.kind !== "settled" || !!held)
  );
  // A new request never takes the place of the one that the person reads.
  const current = asks.find(({ item }) => item.key === heldKey) ?? asks[0] ?? null;
  const currentKey = current?.item.key ?? null;
  if (currentKey !== heldKey) setHeldKey(currentKey);

  const outcomeKeys = JSON.stringify(outcomes.map(({ item }) => item.key));
  useEffect(() => {
    const keys: string[] = JSON.parse(outcomeKeys);
    if (keys.length === 0) return;
    const timer = setTimeout(() => setSeen(known => new Set([...known, ...keys])), OUTCOME_MS);
    return () => clearTimeout(timer);
  }, [outcomeKeys]);

  const latest = outcomes.at(-1);
  return (
    <View className="bg-background">
      <DockOutcome latest={latest} />
      {current && (
        <View
          className="px-3 pt-2"
          style={blocks ? { paddingBottom: Math.max(bottomInset, MIN_BOTTOM) } : undefined}
        >
          <DockedAsk
            key={current.item.key}
            entry={current}
            count={asks.length > 1 ? `1/${asks.length}` : null}
            place={place}
            onDecide={decision => void decide(current, decision).then(onChanged)}
            onAnswer={value => void answer(current, value).then(onChanged)}
            onDraft={text => setDraft(current, text)}
          />
        </View>
      )}
      {!blocks && children}
    </View>
  );
}

function DockOutcome({ latest }: { latest: NeedsYouEntry | undefined }) {
  if (latest?.held)
    return <HeldDockReceipt key={latest.item.key} entry={latest} action={latest.held} />;
  if (latest?.phase.kind !== "settled") return null;
  return (
    <Animated.View key={latest.item.key} exiting={LINE_LEAVE} className="px-4.5 pb-1 pt-2">
      <OutcomeReceipt phase={latest.phase} question={isQuestion(latest)} reach={isReach(latest)} />
    </Animated.View>
  );
}

/**
 * A dock can arrive under a finger that types or that answered the request before it. The first
 * moment ignores a press, so no request gets an answer that the person did not read.
 */
function DockedAsk({ onDecide, onAnswer, ...props }: Required<RequestDockProps>) {
  const shownAt = useRef(0);
  useEffect(() => {
    shownAt.current = Date.now();
  }, []);
  const afterGuard = (act: () => void) => {
    if (Date.now() - shownAt.current >= MOVED_CARDS_GUARD_MS) act();
  };
  return (
    <Animated.View entering={DOCK_ENTER}>
      <RequestDock
        {...props}
        onDecide={decision => afterGuard(() => onDecide(decision))}
        onAnswer={value => afterGuard(() => onAnswer(value))}
      />
    </Animated.View>
  );
}
