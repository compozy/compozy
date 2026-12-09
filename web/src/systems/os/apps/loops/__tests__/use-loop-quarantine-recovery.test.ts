import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { loopNodeLifecycleFixture } from "@/systems/loops/testing/loop-node-lifecycle-fixture";
import { projectBulkQuarantineReport } from "@/systems/loops";

const bulkRequeueMutateAsync = vi.fn();
const bulkCancelMutateAsync = vi.fn();
const bulkAmendMutateAsync = vi.fn();
const singleAmendMutateAsync = vi.fn();

vi.mock("@compozy/ui", async importOriginal => {
  const actual = await importOriginal<typeof import("@compozy/ui")>();
  return {
    ...actual,
    toast: {
      success: vi.fn(),
      error: vi.fn(),
      warning: vi.fn(),
    },
  };
});

vi.mock("@/systems/loops", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/loops")>();
  return {
    ...actual,
    useBulkRequeueLoopNodes: () => ({ mutateAsync: bulkRequeueMutateAsync, isPending: false }),
    useBulkCancelLoopNodes: () => ({ mutateAsync: bulkCancelMutateAsync, isPending: false }),
    useBulkAmendLoopNodes: () => ({ mutateAsync: bulkAmendMutateAsync, isPending: false }),
    useAmendLoopNode: () => ({ mutateAsync: singleAmendMutateAsync, isPending: false }),
  };
});

import { useLoopQuarantineRecovery } from "../use-loop-quarantine-recovery";

describe("useLoopQuarantineRecovery", () => {
  beforeEach(() => {
    bulkRequeueMutateAsync.mockReset();
    bulkCancelMutateAsync.mockReset();
    bulkAmendMutateAsync.mockReset();
    singleAmendMutateAsync.mockReset();
  });

  it("Should send single-step watch amend without unknown expected_revision field", async () => {
    singleAmendMutateAsync.mockResolvedValueOnce({ ok: true });
    const node = loopNodeLifecycleFixture({
      nodeId: "watch_step",
      itemIndex: 2,
      revision: 7,
      state: "quarantined",
      quarantined: true,
    });

    const { result } = renderHook(() => useLoopQuarantineRecovery("ws_1", "run_1", [node]));

    await act(async () => {
      await result.current.confirmSingleAmend(node, [{ kind: "loop.execution.completed" }], "fix");
    });

    expect(singleAmendMutateAsync).toHaveBeenCalledTimes(1);
    const call = singleAmendMutateAsync.mock.calls[0]?.[0];
    expect(call).toEqual({
      workspaceId: "ws_1",
      runId: "run_1",
      nodeId: "watch_step",
      data: {
        events: [{ kind: "loop.execution.completed" }],
        item_index: 2,
        reason: "fix",
      },
    });
    expect("expected_revision" in call.data).toBe(false);
  });

  it("Should repeat failed amend, requeue, and cancel through the single bulk endpoint with deduped node_ids and original reason/note", async () => {
    bulkAmendMutateAsync.mockResolvedValue({
      action: "amend",
      reason: "retired_watch_event",
      succeeded: 2,
      skipped: 0,
      failed: 0,
      results: [
        { node_id: "watch_fail_a", item_index: 1, outcome: "amended" },
        { node_id: "watch_fail_b", item_index: 3, outcome: "amended" },
      ],
    });
    bulkRequeueMutateAsync.mockResolvedValue({
      action: "requeue",
      reason: "upgrade_unclassified",
      succeeded: 1,
      skipped: 0,
      failed: 0,
      results: [{ node_id: "step_left", item_index: 4, outcome: "requeued" }],
    });
    bulkCancelMutateAsync.mockResolvedValue({
      action: "cancel",
      reason: "retired_task_gate",
      succeeded: 1,
      skipped: 0,
      failed: 0,
      results: [{ node_id: "gate_left", item_index: 2, outcome: "canceled" }],
    });

    const { result } = renderHook(() => useLoopQuarantineRecovery("ws_1", "run_1", []));

    const amendReport = projectBulkQuarantineReport(
      {
        action: "amend",
        reason: "retired_watch_event",
        succeeded: 1,
        skipped: 0,
        failed: 3,
        results: [
          { node_id: "watch_ok", item_index: 0, outcome: "amended" },
          { node_id: "watch_fail_a", item_index: 1, outcome: "failed", code: "node_busy" },
          { node_id: "watch_fail_a", item_index: 2, outcome: "failed", code: "node_busy" },
          { node_id: "watch_fail_b", item_index: 3, outcome: "failed", code: "node_busy" },
        ],
      },
      "amend",
      "retired_watch_event",
      [],
      [{ kind: "loop.execution.completed" }],
      "switch to loop event"
    );

    await act(async () => {
      await result.current.repeatFailed(amendReport);
    });

    expect(singleAmendMutateAsync).not.toHaveBeenCalled();
    expect(bulkAmendMutateAsync).toHaveBeenCalledTimes(1);
    expect(bulkAmendMutateAsync).toHaveBeenCalledWith({
      workspaceId: "ws_1",
      runId: "run_1",
      data: {
        reason: "retired_watch_event",
        events: [{ kind: "loop.execution.completed" }],
        note: "switch to loop event",
        node_ids: ["watch_fail_a", "watch_fail_b"],
      },
    });

    const requeueReport = projectBulkQuarantineReport(
      {
        action: "requeue",
        reason: "upgrade_unclassified",
        succeeded: 1,
        skipped: 0,
        failed: 1,
        results: [
          { node_id: "step_done", item_index: 0, outcome: "requeued" },
          { node_id: "step_left", item_index: 4, outcome: "failed", code: "node_busy" },
        ],
      },
      "requeue",
      "upgrade_unclassified",
      [],
      undefined,
      "retry after fix"
    );

    await act(async () => {
      await result.current.repeatFailed(requeueReport);
    });

    expect(bulkRequeueMutateAsync).toHaveBeenCalledTimes(1);
    expect(bulkRequeueMutateAsync).toHaveBeenCalledWith({
      workspaceId: "ws_1",
      runId: "run_1",
      data: {
        reason: "upgrade_unclassified",
        note: "retry after fix",
        node_ids: ["step_left"],
      },
    });

    const cancelReport = projectBulkQuarantineReport(
      {
        action: "cancel",
        reason: "retired_task_gate",
        succeeded: 1,
        skipped: 0,
        failed: 1,
        results: [
          { node_id: "gate_done", item_index: 0, outcome: "canceled" },
          { node_id: "gate_left", item_index: 2, outcome: "failed", code: "node_busy" },
        ],
      },
      "cancel",
      "retired_task_gate",
      []
    );

    await act(async () => {
      await result.current.repeatFailed(cancelReport);
    });

    expect(bulkCancelMutateAsync).toHaveBeenCalledTimes(1);
    expect(bulkCancelMutateAsync).toHaveBeenCalledWith({
      workspaceId: "ws_1",
      runId: "run_1",
      data: {
        reason: "retired_task_gate",
        note: undefined,
        node_ids: ["gate_left"],
      },
    });
  });

  it("Should keep the report open with persisted skipped/failed cancel outcomes instead of claiming canceled", async () => {
    bulkCancelMutateAsync.mockResolvedValue({
      action: "cancel",
      reason: "retired_task_gate",
      succeeded: 0,
      skipped: 1,
      failed: 0,
      results: [
        {
          node_id: "gate_left",
          item_index: 0,
          outcome: "skipped",
          code: "node_not_quarantined",
        },
      ],
    });

    const { result } = renderHook(() => useLoopQuarantineRecovery("ws_1", "run_1", []));
    const cancelReport = projectBulkQuarantineReport(
      {
        action: "cancel",
        reason: "retired_task_gate",
        succeeded: 0,
        skipped: 0,
        failed: 1,
        results: [{ node_id: "gate_left", item_index: 0, outcome: "failed", code: "node_busy" }],
      },
      "cancel",
      "retired_task_gate",
      []
    );

    await act(async () => {
      await result.current.repeatFailed(cancelReport);
    });

    expect(result.current.report).toMatchObject({
      action: "cancel",
      succeeded: 0,
      skipped: 1,
      failed: 0,
    });
    expect(result.current.report?.rows[0]).toMatchObject({
      nodeId: "gate_left",
      outcome: "skipped",
      code: "node_not_quarantined",
    });
  });
});
