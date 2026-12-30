import {
  parseTimestamp,
  interactionReadState,
  QUESTION_INTERACTION_KIND,
  needsYouItemKey,
  type NeedsYouItem,
  type InteractionReader,
} from "@compozy/client-core";

import type { HeldAction } from "@/data/held-actions";
import type { NeedsYouComputer, RequestTarget, RequestRecord } from "@/data/needs-you";
import type {
  NeedsYouEntry,
  NeedsYouSnapshot,
  AnswerPhase,
  RequestLookup,
} from "./needs-you-store";

/** Orders the requests from the oldest to the newest. */
export function byAge(left: NeedsYouEntry, right: NeedsYouEntry): number {
  const age =
    parseTimestamp(left.item.interaction.created_at) -
    parseTimestamp(right.item.interaction.created_at);
  return age !== 0 ? age : left.item.key.localeCompare(right.item.key);
}

/**
 * Adds the last known requests of the computers that the phone could not read. The data source
 * forgets its answers in the background, so a failed read after the return lists no request.
 */
export function withLastKnown(
  listed: readonly NeedsYouEntry[],
  last: readonly NeedsYouEntry[],
  unreadComputers: readonly { readonly id: string }[]
): NeedsYouEntry[] {
  const keys = new Set(listed.map(({ item }) => item.key));
  const unread = new Set(unreadComputers.map(({ id }) => id));
  const known = last.filter(({ item }) => unread.has(item.computerId) && !keys.has(item.key));
  return [...listed, ...known];
}

export const IDLE: AnswerPhase = { kind: "idle", problem: null };

export function requestTarget(item: NeedsYouItem): RequestTarget {
  return {
    computerId: item.computerId,
    workspaceId: item.session?.workspace_id ?? "",
    sessionId: item.interaction.session_id,
    requestId: item.interaction.provider_request_id,
  };
}

/** What this phone knows about its answer to one request. */
export function answerStateOf(
  snapshot: Pick<NeedsYouSnapshot, "phases" | "drafts">,
  key: string
): Pick<NeedsYouEntry, "phase" | "draft"> {
  return { phase: snapshot.phases.get(key) ?? IDLE, draft: snapshot.drafts.get(key) ?? "" };
}

/** The request in the queue, or the one that this phone answered. */
export function findEntry(snapshot: NeedsYouSnapshot, target: RequestTarget): NeedsYouEntry | null {
  const matches = ({ item: { computerId, interaction }, held }: NeedsYouEntry) =>
    computerId === target.computerId &&
    interaction.session_id === target.sessionId &&
    (interaction.provider_request_id === target.requestId ||
      interaction.interaction_id === target.requestId ||
      held?.operation?.id === target.requestId ||
      held?.operation?.approval_id === target.requestId);
  const linked = snapshot.entries.find(
    ({ item, held }) =>
      item.computerId === target.computerId &&
      item.interaction.session_id === target.sessionId &&
      held?.operation?.approval_id === target.requestId
  );
  return linked ?? snapshot.entries.find(matches) ?? snapshot.touched.find(matches) ?? null;
}

export function lookupRecord(
  snapshot: NeedsYouSnapshot,
  record: RequestRecord,
  target: RequestTarget,
  reader: InteractionReader
): RequestLookup {
  const state = interactionReadState(record.read, reader);
  // Held cards show the execution result and any edits, including after a decision.
  if ((state.kind === "pending" || record.held) && record.interaction) {
    const { interaction, session, computerName, permission } = record;
    const key = needsYouItemKey(target.computerId, interaction);
    const item: NeedsYouItem = {
      key,
      computerId: target.computerId,
      computerName,
      session: {
        ...session,
        id: target.sessionId,
        workspace_id: session?.workspace_id ?? target.workspaceId,
      },
      interaction,
    };
    const answer = answerStateOf(snapshot, key);
    return {
      status: "found",
      entry: {
        item,
        permission,
        held: record.held,
        ...answer,
        canAnswerSet: snapshot.canAnswerSet?.(target.computerId),
      },
    };
  }
  const question = record.read.kind === QUESTION_INTERACTION_KIND;
  return { status: "outcome", state, question };
}

export function heldPhase(held: HeldAction, other: boolean): AnswerPhase {
  const decision = held.approval?.approval_status ?? held.operation?.state ?? "unknown";
  return {
    kind: "settled",
    state: {
      kind: other ? "already-answered" : "answered",
      decision,
      resolvedBy: { kind: "unknown" },
      resolvedAt: held.approval?.resolved_at ?? null,
    },
    answer: other ? null : decision,
  };
}

/** The operation replaces its approval permanently. Only a fresh list can retire a missing operation. */
export function retireReplacedHolds(
  touched: Map<string, NeedsYouEntry>,
  phases: Map<string, AnswerPhase>,
  queue: NeedsYouEntry[],
  before: NeedsYouSnapshot,
  computers: NeedsYouComputer[]
) {
  const online = new Set(
    computers.filter(c => !c.stale && c.computer.status === "online").map(c => c.computer.id)
  );
  const listed = new Set(queue.map(({ item }) => item.key));
  const linked = new Set(
    queue.flatMap(({ item, held }) =>
      held?.operation?.approval_id
        ? [
            JSON.stringify([
              item.computerId,
              item.interaction.session_id,
              held.operation.approval_id,
            ]),
          ]
        : []
    )
  );
  for (const [key, { item, held }] of touched) {
    const phase = phases.get(key);
    if (phase?.kind !== "settled" || listed.has(key) || held?.operation?.state === "resolved")
      continue;
    // A response from before the decision cannot confirm its removal.
    const missing =
      held?.operation?.state === "uncertain" &&
      online.has(item.computerId) &&
      before.phases.get(key) === phase;
    if (!linked.has(key) && !missing) continue;
    touched.delete(key);
    phases.delete(key);
  }
}
