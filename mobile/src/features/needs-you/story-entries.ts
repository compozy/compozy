import {
  buildNeedsYouQueue,
  interactionAnswerState,
  type InteractionState,
} from "@compozy/client-core";

import { FIXTURE_NOW } from "@/data/fixtures";
import {
  fixtureDeviceNames,
  fixtureStudio,
  needsYouComputer,
  type RequestFixture,
} from "@/data/needs-you-fixtures";
import type { NeedsYouComputer } from "@/data/needs-you";

import type { AnswerProblem } from "./answer-refusal";
import type { AnswerPhase, NeedsYouEntry } from "./needs-you-store";
import type { NeedsYouListProps } from "./needs-you-list";

const SELF_DEVICE = "dev_01JFA3M9K7TR";

/** Cards of the fixture computers, in queue order. */
export function storyEntries(computers: readonly NeedsYouComputer[]): NeedsYouEntry[] {
  return buildNeedsYouQueue(computers).items.map(item => ({
    item,
    permission:
      computers.find(entry => entry.computer.id === item.computerId)?.permissions?.get(item.key) ??
      null,
    phase: { kind: "idle", problem: null },
    draft: "",
  }));
}

export function storyEntry(
  request: RequestFixture,
  phase?: AnswerPhase,
  draft: NeedsYouEntry["draft"] = ""
): NeedsYouEntry {
  const entry = storyEntries([needsYouComputer(fixtureStudio, request)])[0];
  if (!entry) throw new Error("The fixture has no pending request.");
  return { ...entry, draft, phase: phase ?? entry.phase };
}

/** The tab badge for these cards: a request with an outcome does not count. */
export function waitingCount(entries: readonly NeedsYouEntry[]): number {
  return entries.filter(({ phase }) => phase.kind !== "settled").length;
}

export function storyList(
  computers: readonly NeedsYouComputer[],
  patch: Partial<NeedsYouListProps["state"]> = {}
): NeedsYouListProps["state"] {
  return {
    status: "ready",
    stale: false,
    entries: storyEntries(computers),
    offlineComputers: buildNeedsYouQueue(computers).offlineComputers,
    unreadComputers: computers.filter(({ stale }) => stale).map(({ computer }) => computer),
    loadedAt: FIXTURE_NOW.getTime(),
    ...patch,
  };
}

export const failed = (problem: AnswerProblem): AnswerPhase => ({ kind: "idle", problem });

export const settled = (state: InteractionState, answer: string | null = null): AnswerPhase => ({
  kind: "settled",
  state,
  answer,
});

/** This phone's answer won. */
export const answeredHere = (answer: string): AnswerPhase =>
  settled(
    interactionAnswerState(
      { outcome: "applied", resolved_by: `device:${SELF_DEVICE}` },
      { selfDeviceId: SELF_DEVICE }
    ),
    answer
  );

/** `actor` answered first. */
export const answeredBy = (actor: string, answer: string): AnswerPhase =>
  settled(
    interactionAnswerState(
      { outcome: "already-resolved", resolved_by: actor, resolved_decision: answer },
      { selfDeviceId: SELF_DEVICE, deviceNameOf: id => fixtureDeviceNames.get(id) }
    )
  );

export const OTHER_DEVICE = "device:dev_01JF8Z6X2N4Q";
export const REMOVED_DEVICE = "device:dev_01JREMOVED";
