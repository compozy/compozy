import { describe, expect, it } from "vitest";

import { loopNodeLifecycleFixture } from "../../testing/loop-node-lifecycle-fixture";
import {
  buildTargetedQuarantineResponse,
  composeWatchFilter,
  extractNodeWatchContext,
  partitionQuarantinedNodes,
  prefillWatchFilter,
  projectBulkQuarantineReport,
  validateWatchAmendDraft,
} from "../loop-quarantine-recovery";

function upgradeNode(id: string, reason: string, amended = false) {
  return loopNodeLifecycleFixture({
    nodeId: id,
    label: id.replaceAll("_", " "),
    state: "quarantined",
    quarantined: true,
    quarantineEntry: {
      nodeId: id,
      reason,
      inputRef: "",
      target: reason === "retired_watch_field" ? "event.task_id" : "task.run.completed",
      episodes: [],
      requeues: [],
      watchAmendment: amended
        ? {
            events: [{ kind: "loop.execution.completed" }],
            actorKind: "user",
            actorId: "pedro",
          }
        : undefined,
      truncated: false,
      attemptCount: 0,
      hint: "",
    },
  });
}

describe("partitionQuarantinedNodes", () => {
  it("Should collapse 38 steps across 4 upgrade reasons into 4 cause rows in canonical order", () => {
    const nodes = [
      ...Array.from({ length: 8 }, (_, i) => upgradeNode(`field_${i}`, "retired_watch_field")),
      ...Array.from({ length: 14 }, (_, i) => upgradeNode(`unclass_${i}`, "upgrade_unclassified")),
      ...Array.from({ length: 12 }, (_, i) =>
        upgradeNode(`event_${i}`, "retired_watch_event", i < 3)
      ),
      ...Array.from({ length: 4 }, (_, i) => upgradeNode(`gate_${i}`, "retired_task_gate")),
    ];

    const { groups, genericNodes } = partitionQuarantinedNodes(nodes);

    expect(genericNodes).toEqual([]);
    expect(groups.map(group => [group.reason, group.nodes.length])).toEqual([
      ["upgrade_unclassified", 14],
      ["retired_task_gate", 4],
      ["retired_watch_event", 12],
      ["retired_watch_field", 8],
    ]);
    const eventGroup = groups.find(group => group.reason === "retired_watch_event")!;
    expect(eventGroup.isWatchReason).toBe(true);
    expect(eventGroup.changedCount).toBe(3);
    expect(eventGroup.leftCount).toBe(9);
  });
});

describe("prefillWatchFilter and validateWatchAmendDraft", () => {
  it("Should prefill event.execution_id and clear the compared literal for retired task fields", () => {
    expect(prefillWatchFilter('event.task_id == "task_old_123"')).toEqual({
      field: "event.execution_id",
      operator: "==",
      literal: "",
    });
    expect(prefillWatchFilter('event.payload.task_run_id != "tr_9"')).toEqual({
      field: "event.execution_id",
      operator: "!=",
      literal: "",
    });
    expect(composeWatchFilter("event.execution_id", "==", "exec_42", "", false)).toBe(
      'event.execution_id == "exec_42"'
    );
  });

  it("Should reject blank literals, retired fields, and retired event kinds", () => {
    expect(
      validateWatchAmendDraft({
        reason: "retired_watch_field",
        kind: "loop.execution.completed",
        filter: "",
        savedKind: "loop.execution.completed",
        savedFilter: 'event.task_id == "task_1"',
        literal: "",
        useCustomFilter: false,
      }).ok
    ).toBe(false);

    expect(
      validateWatchAmendDraft({
        reason: "retired_watch_field",
        kind: "loop.execution.completed",
        filter: 'event.execution_id == ""',
        savedKind: "loop.execution.completed",
        savedFilter: 'event.task_id == "task_1"',
        literal: "",
        useCustomFilter: true,
      }).ok
    ).toBe(false);

    expect(
      validateWatchAmendDraft({
        reason: "retired_watch_field",
        kind: "loop.execution.completed",
        filter: 'event.task_id == "exec_42"',
        savedKind: "loop.execution.completed",
        savedFilter: 'event.task_id == "task_1"',
        literal: "",
        useCustomFilter: true,
      }).ok
    ).toBe(false);

    expect(
      validateWatchAmendDraft({
        reason: "retired_watch_event",
        kind: "task.run.completed",
        filter: "",
        savedKind: "task.run.completed",
        savedFilter: "",
        literal: "",
        useCustomFilter: true,
      }).ok
    ).toBe(false);

    expect(
      validateWatchAmendDraft({
        reason: "retired_watch_field",
        kind: "loop.execution.completed",
        filter: 'event.execution_id == "exec_42"',
        savedKind: "loop.execution.completed",
        savedFilter: 'event.task_id == "task_1"',
        literal: "exec_42",
        useCustomFilter: false,
      })
    ).toEqual({ ok: true });
  });
});

describe("projectBulkQuarantineReport", () => {
  it("Should order failed rows first, then skipped, then succeeded", () => {
    const report = projectBulkQuarantineReport(
      {
        action: "requeue",
        reason: "retired_watch_event",
        succeeded: 1,
        skipped: 1,
        failed: 1,
        results: [
          { node_id: "step_ok", item_index: 0, outcome: "requeued" },
          {
            node_id: "step_skip",
            item_index: 0,
            outcome: "skipped",
            code: "node_amend_required",
          },
          {
            node_id: "step_fail",
            item_index: 0,
            outcome: "failed",
            code: "node_busy",
          },
        ],
      },
      "requeue",
      "retired_watch_event",
      []
    );

    expect(report.rows.map(row => [row.nodeId, row.outcome])).toEqual([
      ["step_fail", "failed"],
      ["step_skip", "skipped"],
      ["step_ok", "succeeded"],
    ]);
    expect(report.failedTargets).toEqual([
      { nodeId: "step_fail", itemIndex: 0, label: "step fail" },
    ]);
  });

  it("Should retain fan-out item_index on failedTargets and build targeted responses", () => {
    const response = buildTargetedQuarantineResponse("amend", "retired_watch_event", [
      { node_id: "watch_a", item_index: 2, outcome: "amended" },
      { node_id: "watch_b", item_index: 4, outcome: "failed", code: "node_busy" },
    ]);
    const report = projectBulkQuarantineReport(response, "amend", "retired_watch_event", []);

    expect(response.succeeded).toBe(1);
    expect(response.failed).toBe(1);
    expect(report.failedTargets).toEqual([{ nodeId: "watch_b", itemIndex: 4, label: "watch b" }]);
  });
});

describe("extractNodeWatchContext", () => {
  it("Should prefill saved watch event and filter from watchEvents.subscriptions when definition lacks them", () => {
    const node = upgradeNode("watch_events_step", "retired_watch_field");
    const context = extractNodeWatchContext(undefined, node, {
      subscriptions: [{ kind: "loop.execution.completed", filter: 'event.task_id == "task_9"' }],
    });

    expect(context.savedKind).toBe("loop.execution.completed");
    expect(context.savedFilter).toBe('event.task_id == "task_9"');
    expect(context.suggestedField).toBe("event.execution_id");
  });
});
