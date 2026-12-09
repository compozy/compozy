import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { loopNodeLifecycleFixture } from "@/systems/loops/testing/loop-node-lifecycle-fixture";
import { projectBulkQuarantineReport } from "@/systems/loops";

const bulkRequeueMutateAsync = vi.fn();
const bulkCancelMutateAsync = vi.fn();
const bulkAmendMutateAsync = vi.fn();
const singleAmendMutateAsync = vi.fn();
const singleRequeueMutateAsync = vi.fn();
const singleCancelMutateAsync = vi.fn();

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
    useRequeueLoopNode: () => ({ mutateAsync: singleRequeueMutateAsync, isPending: false }),
    useCancelLoopNode: () => ({ mutateAsync: singleCancelMutateAsync, isPending: false }),
  };
});

import { useLoopQuarantineRecovery } from "../use-loop-quarantine-recovery";

describe("useLoopQuarantineRecovery", () => {
  beforeEach(() => {
    bulkRequeueMutateAsync.mockReset();
    bulkCancelMutateAsync.mockReset();
    bulkAmendMutateAsync.mockReset();
    singleAmendMutateAsync.mockReset();
    singleRequeueMutateAsync.mockReset();
    singleCancelMutateAsync.mockReset();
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

  it("Should target only the exact remaining failed (nodeId, itemIndex) items when repeating failed amend/requeue/cancel", async () => {
    singleAmendMutateAsync.mockResolvedValue({ ok: true });
    singleRequeueMutateAsync.mockResolvedValue({ ok: true });
    singleCancelMutateAsync.mockResolvedValue({ ok: true });

    const { result } = renderHook(() => useLoopQuarantineRecovery("ws_1", "run_1", []));

    const amendReport = projectBulkQuarantineReport(
      {
        action: "amend",
        reason: "retired_watch_event",
        succeeded: 1,
        skipped: 0,
        failed: 2,
        results: [
          { node_id: "watch_ok", item_index: 0, outcome: "amended" },
          { node_id: "watch_fail_a", item_index: 1, outcome: "failed", code: "node_busy" },
          { node_id: "watch_fail_b", item_index: 3, outcome: "failed", code: "node_busy" },
        ],
      },
      "amend",
      "retired_watch_event",
      [],
      [{ kind: "loop.execution.completed" }]
    );

    await act(async () => {
      await result.current.repeatFailed(amendReport);
    });

    expect(bulkAmendMutateAsync).not.toHaveBeenCalled();
    expect(singleAmendMutateAsync).toHaveBeenCalledTimes(2);
    expect(singleAmendMutateAsync).toHaveBeenNthCalledWith(1, {
      workspaceId: "ws_1",
      runId: "run_1",
      nodeId: "watch_fail_a",
      data: { events: [{ kind: "loop.execution.completed" }], item_index: 1 },
    });
    expect(singleAmendMutateAsync).toHaveBeenNthCalledWith(2, {
      workspaceId: "ws_1",
      runId: "run_1",
      nodeId: "watch_fail_b",
      data: { events: [{ kind: "loop.execution.completed" }], item_index: 3 },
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
      []
    );

    await act(async () => {
      await result.current.repeatFailed(requeueReport);
    });

    expect(bulkRequeueMutateAsync).not.toHaveBeenCalled();
    expect(singleRequeueMutateAsync).toHaveBeenCalledTimes(1);
    expect(singleRequeueMutateAsync).toHaveBeenCalledWith({
      workspaceId: "ws_1",
      runId: "run_1",
      nodeId: "step_left",
      data: { item_index: 4 },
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

    expect(bulkCancelMutateAsync).not.toHaveBeenCalled();
    expect(singleCancelMutateAsync).toHaveBeenCalledTimes(1);
    expect(singleCancelMutateAsync).toHaveBeenCalledWith({
      workspaceId: "ws_1",
      runId: "run_1",
      nodeId: "gate_left",
      data: { item_index: 2 },
    });
  });
});
