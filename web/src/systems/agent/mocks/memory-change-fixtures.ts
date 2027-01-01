import { fn } from "storybook/test";

import type { MemoryChangesModel } from "../hooks/use-memory-changes";
import type { AgentMemoryChange } from "../types";

export function memoryChangeFixture(overrides: Partial<AgentMemoryChange> = {}): AgentMemoryChange {
  return {
    id: "change-1",
    created_at: Date.parse("2026-11-01T09:00:00Z"),
    author: "operator",
    kind: "add",
    before: [],
    after: [],
    archive_before: [],
    archive_after: [],
    can_undo: true,
    undone: false,
    ...overrides,
  };
}

const REPEATED = "- 2026-10-27 · compozy · Each issue gets its own worker.";

/** One change of each kind that the card must explain, newest first. */
export function memoryChangeFixtures(): AgentMemoryChange[] {
  return [
    memoryChangeFixture({
      id: "joined",
      author: "daemon",
      kind: "merge",
      before: [REPEATED],
      archive_after: [REPEATED],
    }),
    memoryChangeFixture({
      id: "learned",
      created_at: Date.parse("2026-10-31T16:20:00Z"),
      author: "agent",
      after: ["- 2026-10-31 · compozy · Give each issue its own worker."],
      can_undo: false,
      undo_reason: "memory_changed_again",
    }),
    memoryChangeFixture({
      id: "edited",
      created_at: Date.parse("2026-10-30T11:00:00Z"),
      kind: "edit",
      before: ["Keep status updates short."],
      after: ["Keep status updates short. Two lines is usually enough."],
    }),
    memoryChangeFixture({
      id: "deleted",
      created_at: Date.parse("2026-10-29T08:30:00Z"),
      kind: "remove",
      before: ["Send the weekly report on Friday."],
      can_undo: false,
      undone: true,
      undo_reason: "memory_already_back",
    }),
  ];
}

export function memoryChangesModelFixture(
  overrides: Partial<MemoryChangesModel> = {}
): MemoryChangesModel {
  return {
    items: [],
    loading: false,
    failed: false,
    retry: fn(),
    undoing: null,
    undo: fn(),
    ...overrides,
  };
}
