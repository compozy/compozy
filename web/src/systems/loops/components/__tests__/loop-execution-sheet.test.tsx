import { fireEvent, render, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { LoopExecution } from "../../types";

const mockUseLoopExecutions = vi.fn();
const mockUseLoopExecutionDetail = vi.fn();
const mockUseLoopExecutionResult = vi.fn();

vi.mock("../../hooks/use-loop-executions", () => ({
  useLoopExecutions: (...args: unknown[]) => mockUseLoopExecutions(...args),
  useLoopExecutionDetail: (...args: unknown[]) => mockUseLoopExecutionDetail(...args),
  useLoopExecutionResult: (...args: unknown[]) => mockUseLoopExecutionResult(...args),
}));

vi.mock("../../hooks/use-loop-node-session-availability", () => ({
  useLoopNodeSessionAvailability: () => "available",
}));

import { LoopExecutionSheet } from "../run-page/executions/loop-execution-sheet";
import {
  LoopExecutionSheetView,
  type LoopExecutionSheetViewProps,
} from "../run-page/executions/loop-execution-sheet-view";

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, to, params, ...rest }: Record<string, unknown>) => (
    <a href={`${String(to)}:${JSON.stringify(params ?? {})}`} {...rest}>
      {children as never}
    </a>
  ),
}));

const NOW_MS = Date.parse("2026-08-19T18:45:00Z");

function makeExecution(overrides: Partial<LoopExecution> = {}): LoopExecution {
  return {
    id: "exec_1",
    workspace_id: "ws_1",
    profile_id: "prof_default",
    loop_run_id: "run_1",
    kind: "worker",
    node_id: "review",
    generation: 1,
    item_index: 0,
    attempt: 1,
    status: "completed",
    failure_kind: "",
    error: null,
    session_id: "ses_1",
    previous_execution_id: null,
    tokens_used: 12_500,
    has_result: true,
    queued_at: "2026-08-19T18:40:00Z",
    started_at: "2026-08-19T18:40:05Z",
    ended_at: "2026-08-19T18:41:05Z",
    ...overrides,
  };
}

function makeResultProps(
  overrides: Partial<LoopExecutionSheetViewProps["result"]> = {}
): LoopExecutionSheetViewProps["result"] {
  return {
    text: '{"ok":true}',
    shownBytes: 11,
    totalBytes: 11,
    eof: true,
    isLoading: false,
    isLoadingNextPage: false,
    isError: false,
    onLoadNextPage: vi.fn(),
    onRetry: vi.fn(),
    saveState: { status: "idle" },
    onSaveToFile: vi.fn(),
    onCancelSave: vi.fn(),
    ...overrides,
  };
}

describe("LoopExecutionSheetView", () => {
  it("Should render completed as finished and superseded as replaced with a jump button", () => {
    const onSelect = vi.fn();
    const attempt1 = makeExecution({
      id: "exec_1",
      attempt: 1,
      status: "failed",
      has_result: false,
    });
    const attempt2 = makeExecution({
      id: "exec_2",
      attempt: 2,
      status: "completed",
      previous_execution_id: "exec_1",
    });

    render(
      <LoopExecutionSheetView
        executions={[attempt2, attempt1]}
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        onSelect={onSelect}
        open
        result={makeResultProps({ text: "", shownBytes: 0, totalBytes: 0 })}
        round={1}
        selectedId="exec_1"
        stepName="Review"
        total={2}
      />
    );

    expect(screen.getByTestId("loop-execution-row-exec_2")).toHaveTextContent("finished");
    expect(screen.getByTestId("loop-execution-row-exec_1")).toHaveTextContent("replaced");
    expect(screen.getByTestId("loop-execution-outcome")).toHaveTextContent(
      "Replaced by a newer attempt"
    );
    expect(screen.getByTestId("loop-execution-no-result")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("loop-execution-go-to-replacement"));
    expect(onSelect).toHaveBeenCalledWith("exec_2");
  });

  it("Should degrade a pruned session to a plain note instead of a dead link", () => {
    const exec = makeExecution();
    render(
      <LoopExecutionSheetView
        executions={[exec]}
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        onSelect={vi.fn()}
        open
        result={makeResultProps()}
        round={1}
        selectedId="exec_1"
        sessionGone
        stepName="Review"
        total={1}
      />
    );

    expect(screen.queryByTestId("loop-execution-session-link")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-execution-session-gone")).toHaveTextContent(
      "Session no longer available"
    );
  });

  it("Should offer paged result controls when more bytes remain unread", () => {
    const onLoadNextPage = vi.fn();
    const onSaveToFile = vi.fn();
    const exec = makeExecution();

    render(
      <LoopExecutionSheetView
        executions={[exec]}
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        onSelect={vi.fn()}
        open
        result={makeResultProps({
          text: "line 1\nline 2",
          shownBytes: 65_536,
          totalBytes: 200_000,
          eof: false,
          onLoadNextPage,
          onSaveToFile,
        })}
        round={1}
        selectedId="exec_1"
        stepName="Review"
        total={1}
      />
    );

    expect(screen.getByTestId("loop-execution-result-range")).toHaveTextContent("Showing");
    expect(screen.getByRole("button", { name: "Copy what's shown" })).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("loop-execution-result-next"));
    expect(onLoadNextPage).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId("loop-execution-save-result"));
    expect(onSaveToFile).toHaveBeenCalledWith("review-attempt-1.txt");
  });

  it("Should clearly report when a partial file save stops midway and allow retrying", () => {
    const onSaveToFile = vi.fn();
    const exec = makeExecution();

    render(
      <LoopExecutionSheetView
        executions={[exec]}
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        onSelect={vi.fn()}
        open
        result={makeResultProps({
          text: "line 1\nline 2",
          shownBytes: 65_536,
          totalBytes: 200_000,
          eof: false,
          onSaveToFile,
          saveState: {
            status: "incomplete",
            fileName: "review-attempt-1.txt",
            bytesWritten: 65_536,
            totalBytes: 200_000,
            partialSaved: true,
            error: "connection dropped",
          },
        })}
        round={1}
        selectedId="exec_1"
        stepName="Review"
        total={1}
      />
    );

    const alert = screen.getByTestId("loop-execution-save-incomplete");
    expect(alert).toHaveTextContent("isn't complete");
    expect(alert).toHaveTextContent("review-attempt-1.txt");

    fireEvent.click(screen.getByTestId("loop-execution-save-retry"));
    expect(onSaveToFile).toHaveBeenCalledWith("review-attempt-1.txt");
  });
});

describe("LoopExecutionSheet cell isolation and explicit executionId precedence", () => {
  beforeEach(() => {
    mockUseLoopExecutions.mockReset();
    mockUseLoopExecutionDetail.mockReset();
    mockUseLoopExecutionResult.mockReset();
    mockUseLoopExecutionResult.mockReturnValue({
      text: '{"cell":0}',
      shownBytes: 10,
      totalBytes: 10,
      eof: true,
      isLoading: false,
      isLoadingNextPage: false,
      isError: false,
      loadNextPage: vi.fn(),
      retry: vi.fn(),
      saveState: { status: "idle" },
      saveToFile: vi.fn(async () => ({ status: "canceled" })),
      cancelSave: vi.fn(),
    });
  });

  it("Should prioritize explicit executionId off-page and never fall back to another fan-out cell", () => {
    const otherCellExec = makeExecution({
      id: "exec_cell_1_a1",
      item_index: 1,
      generation: 1,
      attempt: 1,
      error: "other-cell",
    });
    const requestedCellExec = makeExecution({
      id: "exec_cell_0_a1",
      item_index: 0,
      generation: 1,
      attempt: 1,
    });

    mockUseLoopExecutions.mockReturnValue({
      executions: [otherCellExec],
      total: 2,
      hasMore: true,
      isLoading: false,
      isError: false,
      isLoadingMore: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
    });
    mockUseLoopExecutionDetail.mockReturnValue({
      detail: requestedCellExec,
      isLoading: false,
      isError: false,
      retry: vi.fn(),
    });

    render(
      <LoopExecutionSheet
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        runId="run_1"
        target={{
          nodeId: "review",
          itemIndex: 0,
          generation: 1,
          executionId: "exec_cell_0_a1",
          attempt: 1,
        }}
        workspaceId="ws_1"
      />
    );

    expect(mockUseLoopExecutionDetail).toHaveBeenCalledWith(
      "ws_1",
      "run_1",
      "exec_cell_0_a1",
      true
    );
    expect(mockUseLoopExecutionResult).toHaveBeenCalledWith(
      "ws_1",
      "run_1",
      "exec_cell_0_a1",
      true,
      true
    );
    expect(screen.queryByTestId("loop-execution-row-exec_cell_1_a1")).not.toBeInTheDocument();
  });

  it("Should keep explicit off-page executionId pinned on detail error, expose retry, and never read another attempt's result", () => {
    const retryDetail = vi.fn();
    const otherLoadedAttempt = makeExecution({
      id: "exec_cell_0_a2",
      item_index: 0,
      generation: 1,
      attempt: 2,
      has_result: true,
    });

    mockUseLoopExecutions.mockReturnValue({
      executions: [otherLoadedAttempt],
      total: 2,
      hasMore: true,
      isLoading: false,
      isError: false,
      isLoadingMore: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
    });
    mockUseLoopExecutionDetail.mockReturnValue({
      detail: null,
      isLoading: false,
      isError: true,
      retry: retryDetail,
    });

    render(
      <LoopExecutionSheet
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        runId="run_1"
        target={{
          nodeId: "review",
          itemIndex: 0,
          generation: 1,
          executionId: "exec_cell_0_a1",
          attempt: 1,
        }}
        workspaceId="ws_1"
      />
    );

    expect(mockUseLoopExecutionResult).toHaveBeenCalledWith("ws_1", "run_1", null, false, false);
    expect(screen.getByTestId("loop-execution-detail-error")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-execution-heading")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("loop-execution-detail-retry"));
    expect(retryDetail).toHaveBeenCalledTimes(1);
  });

  it("Should not read or render another attempt while an explicit off-page executionId is still loading", () => {
    const otherLoadedAttempt = makeExecution({
      id: "exec_cell_0_a2",
      item_index: 0,
      generation: 1,
      attempt: 2,
      has_result: true,
    });

    mockUseLoopExecutions.mockReturnValue({
      executions: [otherLoadedAttempt],
      total: 2,
      hasMore: true,
      isLoading: false,
      isError: false,
      isLoadingMore: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
    });
    mockUseLoopExecutionDetail.mockReturnValue({
      detail: null,
      isLoading: true,
      isError: false,
      retry: vi.fn(),
    });

    render(
      <LoopExecutionSheet
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        runId="run_1"
        target={{
          nodeId: "review",
          itemIndex: 0,
          generation: 1,
          executionId: "exec_cell_0_a1",
          attempt: 1,
        }}
        workspaceId="ws_1"
      />
    );

    expect(mockUseLoopExecutionResult).toHaveBeenCalledWith("ws_1", "run_1", null, false, false);
    expect(screen.queryByTestId("loop-execution-heading")).not.toBeInTheDocument();
  });

  it("Should reject an off-page detail record whose cell identity does not match the requested target", () => {
    const mismatchedCellDetail = makeExecution({
      id: "exec_cell_1_a1",
      item_index: 1,
      generation: 1,
      attempt: 1,
      has_result: true,
    });

    mockUseLoopExecutions.mockReturnValue({
      executions: [],
      total: 1,
      hasMore: false,
      isLoading: false,
      isError: false,
      isLoadingMore: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
    });
    mockUseLoopExecutionDetail.mockReturnValue({
      detail: mismatchedCellDetail,
      isLoading: false,
      isError: false,
      retry: vi.fn(),
    });

    render(
      <LoopExecutionSheet
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        runId="run_1"
        target={{
          nodeId: "review",
          itemIndex: 0,
          generation: 1,
          executionId: "exec_cell_1_a1",
          attempt: 1,
        }}
        workspaceId="ws_1"
      />
    );

    expect(mockUseLoopExecutionResult).toHaveBeenCalledWith("ws_1", "run_1", null, false, false);
    expect(screen.queryByTestId("loop-execution-heading")).not.toBeInTheDocument();
  });

  it.each([
    [
      "missing item_index",
      makeExecution({ id: "exec_hist_item", node_id: "review", item_index: null, generation: 1 }),
    ],
    [
      "missing generation",
      makeExecution({ id: "exec_hist_gen", node_id: "review", item_index: 0, generation: null }),
    ],
    [
      "coordinator missing all cell coordinates",
      makeExecution({
        id: "exec_coord",
        kind: "coordinator",
        node_id: null,
        item_index: null,
        generation: null,
      }),
    ],
  ])(
    "Should block result reading and Save to file with an unconfirmed notice when an off-page execution has %s",
    (_label, historicalDetail) => {
      mockUseLoopExecutions.mockReturnValue({
        executions: [],
        total: 1,
        hasMore: false,
        isLoading: false,
        isError: false,
        isLoadingMore: false,
        loadMore: vi.fn(),
        retry: vi.fn(),
      });
      mockUseLoopExecutionDetail.mockReturnValue({
        detail: historicalDetail,
        isLoading: false,
        isError: false,
        retry: vi.fn(),
      });

      render(
        <LoopExecutionSheet
          nowMs={NOW_MS}
          onOpenChange={vi.fn()}
          runId="run_1"
          target={{
            nodeId: "review",
            itemIndex: 0,
            generation: 1,
            executionId: historicalDetail.id,
            attempt: 1,
          }}
          workspaceId="ws_1"
        />
      );

      expect(mockUseLoopExecutionResult).toHaveBeenCalledWith("ws_1", "run_1", null, false, false);
      expect(screen.queryByTestId("loop-execution-heading")).not.toBeInTheDocument();
      expect(screen.queryByTestId("loop-execution-save-result")).not.toBeInTheDocument();
      expect(screen.getByTestId("loop-execution-unconfirmed")).toHaveTextContent(
        "Couldn't confirm this attempt for this step"
      );
    }
  );

  it("Should block result reading and show an unconfirmed notice when the list only contains historical rows without cell coordinates", () => {
    const historicalRow = makeExecution({
      id: "exec_hist_list",
      node_id: "review",
      item_index: null,
      generation: null,
      has_result: true,
    });

    mockUseLoopExecutions.mockReturnValue({
      executions: [historicalRow],
      total: 1,
      hasMore: false,
      isLoading: false,
      isError: false,
      isLoadingMore: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
    });
    mockUseLoopExecutionDetail.mockReturnValue({
      detail: null,
      isLoading: false,
      isError: false,
      retry: vi.fn(),
    });

    render(
      <LoopExecutionSheet
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        runId="run_1"
        target={{ nodeId: "review", itemIndex: 0, generation: 1 }}
        workspaceId="ws_1"
      />
    );

    expect(mockUseLoopExecutionResult).toHaveBeenCalledWith("ws_1", "run_1", null, false, false);
    expect(screen.queryByTestId("loop-execution-heading")).not.toBeInTheDocument();
    expect(screen.queryByTestId("loop-execution-save-result")).not.toBeInTheDocument();
    expect(screen.getByTestId("loop-execution-unconfirmed")).toBeInTheDocument();
  });

  it("Should keep an explicitly requested unconfirmed execution blocked while letting the operator switch to a confirmed attempt", () => {
    const confirmedAttempt = makeExecution({
      id: "exec_cell_0_a2",
      node_id: "review",
      item_index: 0,
      generation: 1,
      attempt: 2,
      has_result: true,
    });
    const unconfirmedDetail = makeExecution({
      id: "exec_hist_a1",
      node_id: "review",
      item_index: null,
      generation: 1,
      attempt: 1,
      has_result: true,
    });

    mockUseLoopExecutions.mockReturnValue({
      executions: [confirmedAttempt],
      total: 2,
      hasMore: true,
      isLoading: false,
      isError: false,
      isLoadingMore: false,
      loadMore: vi.fn(),
      retry: vi.fn(),
    });
    mockUseLoopExecutionDetail.mockReturnValue({
      detail: unconfirmedDetail,
      isLoading: false,
      isError: false,
      retry: vi.fn(),
    });

    render(
      <LoopExecutionSheet
        nowMs={NOW_MS}
        onOpenChange={vi.fn()}
        runId="run_1"
        target={{
          nodeId: "review",
          itemIndex: 0,
          generation: 1,
          executionId: "exec_hist_a1",
          attempt: 1,
        }}
        workspaceId="ws_1"
      />
    );

    expect(mockUseLoopExecutionResult).toHaveBeenLastCalledWith(
      "ws_1",
      "run_1",
      null,
      false,
      false
    );
    expect(screen.getByTestId("loop-execution-unconfirmed")).toBeInTheDocument();
    expect(screen.queryByTestId("loop-execution-save-result")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("loop-execution-row-exec_cell_0_a2"));
    expect(mockUseLoopExecutionResult).toHaveBeenLastCalledWith(
      "ws_1",
      "run_1",
      "exec_cell_0_a2",
      true,
      true
    );
    expect(screen.getByTestId("loop-execution-heading")).toHaveTextContent("Attempt 2");
  });
});
