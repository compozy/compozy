import { LocaleProvider } from "@compozy/i18n/react";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { loopRunDetailByRunId } from "../../mocks";
import { loopNodeLifecycleFixture } from "../../testing/loop-node-lifecycle-fixture";
import type { LoopDefinition, LoopRunRecord } from "../../types";
import {
  partitionQuarantinedNodes,
  projectBulkQuarantineReport,
} from "../../lib/loop-quarantine-recovery";
import { LoopRunNeedsYouCard } from "../run-page/loop-run-needs-you-card";
import { LoopUpgradePauseBanner } from "../run-page/loop-upgrade-pause-banner";
import { LoopQuarantineBulkDialog } from "../run-page/recovery/loop-quarantine-bulk-dialog";
import { LoopQuarantineResultsSheet } from "../run-page/recovery/loop-quarantine-results-sheet";

const baseRun = loopRunDetailByRunId.get("looprun_running")!.run;

function run(overrides: Partial<LoopRunRecord> = {}): LoopRunRecord {
  return { ...baseRun, ...overrides };
}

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

describe("S8 grouped quarantine rows in LoopRunNeedsYouCard", () => {
  it("Should render 4 grouped rows for 38 steps with partial change retry wording", () => {
    const onGroupAction = vi.fn();
    const onOpenGroup = vi.fn();
    const nodes = [
      ...Array.from({ length: 14 }, (_, i) => upgradeNode(`u_${i}`, "upgrade_unclassified")),
      ...Array.from({ length: 4 }, (_, i) => upgradeNode(`g_${i}`, "retired_task_gate")),
      ...Array.from({ length: 12 }, (_, i) => upgradeNode(`e_${i}`, "retired_watch_event", i < 3)),
      ...Array.from({ length: 8 }, (_, i) => upgradeNode(`f_${i}`, "retired_watch_field")),
    ];

    render(
      <LoopRunNeedsYouCard
        fallbackFacts={[]}
        onDecision={vi.fn()}
        onOpenQuarantineGroup={onOpenGroup}
        onQuarantineGroupAction={onGroupAction}
        quarantinedNodes={nodes}
        request={null}
        run={run({ status: "running" })}
        showApproval={false}
      />
    );

    expect(screen.getByTestId("loop-quarantine-cause-upgrade_unclassified")).toBeInTheDocument();
    expect(screen.getByTestId("loop-quarantine-cause-retired_task_gate")).toBeInTheDocument();
    expect(screen.getByTestId("loop-quarantine-cause-retired_watch_event")).toBeInTheDocument();
    expect(screen.getByTestId("loop-quarantine-cause-retired_watch_field")).toBeInTheDocument();

    // Unamended watch cause leads with Change all; partially amended watch cause leads with Retry the N changed.
    expect(
      screen.getByTestId("loop-quarantine-cause-primary-retired_watch_field")
    ).toHaveTextContent("Change all…");
    expect(
      screen.getByTestId("loop-quarantine-cause-primary-retired_watch_event")
    ).toHaveTextContent("Retry the 3 changed…");
    expect(
      screen.getByTestId("loop-quarantine-cause-primary-upgrade_unclassified")
    ).toHaveTextContent("Retry all…");

    fireEvent.click(screen.getByTestId("loop-quarantine-cause-review-retired_watch_event"));
    expect(onOpenGroup).toHaveBeenCalledWith("retired_watch_event");

    fireEvent.click(screen.getByTestId("loop-quarantine-cause-primary-retired_watch_field"));
    expect(onGroupAction).toHaveBeenCalledWith(
      expect.objectContaining({
        action: "amend",
        group: expect.objectContaining({ reason: "retired_watch_field" }),
      })
    );
  });
});

describe("S8 LoopQuarantineBulkDialog watch editors", () => {
  it("Should prefill event.execution_id and require a non-empty literal before saving", () => {
    const onConfirmBulkAmend = vi.fn();
    const nodes = [
      upgradeNode("watch_a", "retired_watch_field"),
      upgradeNode("watch_b", "retired_watch_field"),
    ];
    const group = partitionQuarantinedNodes(nodes).groups[0]!;
    const definition = {
      graph: {
        nodes: [
          {
            id: "watch_a",
            kind: "watch-events",
            params: {
              events: [{ kind: "loop.execution.completed", filter: 'event.task_id == "task_old"' }],
            },
          },
        ],
      },
    } as unknown as LoopDefinition;

    render(
      <LoopQuarantineBulkDialog
        definition={definition}
        onConfirmBulkAmend={onConfirmBulkAmend}
        onConfirmBulkReason={vi.fn()}
        onConfirmSingleAmend={vi.fn()}
        onOpenChange={vi.fn()}
        request={{ kind: "bulk", action: "amend", group }}
      />
    );

    expect(screen.getByTestId("loop-quarantine-filter-field")).toHaveTextContent(
      "event.execution_id =="
    );
    const literalInput = screen.getByTestId("loop-quarantine-filter-literal");
    expect(literalInput).toHaveValue("");
    expect(screen.getByTestId("loop-quarantine-bulk-confirm")).toBeDisabled();

    fireEvent.change(literalInput, { target: { value: "exec_99" } });
    expect(screen.getByTestId("loop-quarantine-bulk-confirm")).toBeEnabled();

    fireEvent.click(screen.getByTestId("loop-quarantine-bulk-confirm"));
    expect(onConfirmBulkAmend).toHaveBeenCalledWith("retired_watch_field", [
      { kind: "loop.execution.completed", filter: 'event.execution_id == "exec_99"' },
    ]);
  });

  it("Should show plain wait names and allow toggling to edit the technical event kind", () => {
    const onConfirmSingleAmend = vi.fn();
    const node = upgradeNode("watch_done", "retired_watch_event");

    render(
      <LoopQuarantineBulkDialog
        onConfirmBulkAmend={vi.fn()}
        onConfirmBulkReason={vi.fn()}
        onConfirmSingleAmend={onConfirmSingleAmend}
        onOpenChange={vi.fn()}
        request={{ kind: "single-amend", node }}
      />
    );

    expect(screen.getByTestId("loop-quarantine-wait-select")).toHaveTextContent(
      "When a step finishes"
    );
    fireEvent.click(screen.getByTestId("loop-quarantine-wait-edit-toggle"));
    const technicalInput = screen.getByTestId("loop-quarantine-wait-technical-input");
    expect(technicalInput).toHaveValue("loop.execution.completed");

    fireEvent.change(technicalInput, { target: { value: "loop.execution.failed" } });
    fireEvent.click(screen.getByTestId("loop-quarantine-bulk-confirm"));
    expect(onConfirmSingleAmend).toHaveBeenCalledWith(node, [{ kind: "loop.execution.failed" }]);
  });
});

describe("S8 LoopQuarantineResultsSheet", () => {
  it("Should repeat failed retries and failed changes directly with no second confirm", () => {
    const onRepeatFailed = vi.fn();
    const onRetryAfterAmend = vi.fn();
    const report = projectBulkQuarantineReport(
      {
        action: "amend",
        reason: "retired_watch_event",
        succeeded: 3,
        skipped: 0,
        failed: 2,
        results: [
          { node_id: "s1", item_index: 0, outcome: "amended" },
          { node_id: "s2", item_index: 0, outcome: "failed", code: "node_busy" },
        ],
      },
      "amend",
      "retired_watch_event",
      [],
      [{ kind: "loop.execution.completed" }]
    );

    render(
      <LoopQuarantineResultsSheet
        onOpenChange={vi.fn()}
        onRepeatFailed={onRepeatFailed}
        onRetryAfterAmend={onRetryAfterAmend}
        remainingUnchanged={2}
        report={report}
      />
    );

    const repeatButton = screen.getByTestId("loop-quarantine-results-repeat-left");
    expect(repeatButton).toHaveTextContent("Change the 2 left");
    fireEvent.click(repeatButton);
    expect(onRepeatFailed).toHaveBeenCalledWith(report);

    const retryChanged = screen.getByTestId("loop-quarantine-results-retry-changed");
    expect(retryChanged).toHaveTextContent("Retry the 3 changed…");
    fireEvent.click(retryChanged);
    expect(onRetryAfterAmend).toHaveBeenCalledWith(report);
  });
});

describe("S8 counts of the steps left and changed", () => {
  it.each([
    [
      "en",
      1,
      "Change the 1 left",
      "Retry the 1 changed…",
      "The 1 updated step runs again. The 1 still waiting for a change stays here.",
    ],
    [
      "en",
      2,
      "Change the 2 left",
      "Retry the 2 changed…",
      "The 2 updated steps run again. The 2 still waiting for a change stay here.",
    ],
    [
      "pt-BR",
      1,
      "Alterar a 1 restante",
      "Repetir a 1 alterada…",
      "1 etapa atualizada será executada novamente. 1 etapa ainda precisa de alteração e continua aqui.",
    ],
    [
      "pt-BR",
      2,
      "Alterar as 2 restantes",
      "Repetir as 2 alteradas…",
      "2 etapas atualizadas serão executadas novamente. 2 etapas ainda precisam de alteração e continuam aqui.",
    ],
  ] as const)("Should count in %s groups of %d", (locale, count, repeat, retry, description) => {
    const reason = "retired_watch_event";
    const report = projectBulkQuarantineReport(
      {
        action: "amend",
        reason,
        succeeded: count,
        skipped: 0,
        failed: count,
        results: [{ node_id: "s1", item_index: 0, outcome: "failed", code: "node_busy" }],
      },
      "amend",
      reason,
      [],
      [{ kind: "loop.execution.completed" }]
    );
    const sheet = render(
      <LocaleProvider locale={locale}>
        <LoopQuarantineResultsSheet
          onOpenChange={vi.fn()}
          onRepeatFailed={vi.fn()}
          onRetryAfterAmend={vi.fn()}
          remainingUnchanged={count}
          report={report}
        />
      </LocaleProvider>
    );
    expect(screen.getByTestId("loop-quarantine-results-repeat-left")).toHaveTextContent(repeat);
    expect(screen.getByTestId("loop-quarantine-results-retry-changed")).toHaveTextContent(retry);
    sheet.unmount();

    const nodes = Array.from({ length: count * 2 }, (_, index) =>
      upgradeNode(`watch_${index}`, reason, index < count)
    );
    render(
      <LocaleProvider locale={locale}>
        <LoopQuarantineBulkDialog
          onConfirmBulkAmend={vi.fn()}
          onConfirmBulkReason={vi.fn()}
          onConfirmSingleAmend={vi.fn()}
          onOpenChange={vi.fn()}
          request={{
            kind: "bulk",
            action: "requeue",
            group: partitionQuarantinedNodes(nodes).groups[0]!,
          }}
        />
      </LocaleProvider>
    );
    expect(screen.getByText(description)).toBeInTheDocument();
  });
});

describe("S9 LoopUpgradePauseBanner", () => {
  it("Should explain paused upgrade state, state resuming will not rerun the unknown step, and offer Resume and Cancel", () => {
    const onResume = vi.fn();
    const onCancel = vi.fn();

    render(
      <LoopUpgradePauseBanner
        onCancel={onCancel}
        onResume={onResume}
        quarantinedCount={3}
        run={run({ status: "paused", pause_reason: "upgrade_quarantine", pause_requested: false })}
      />
    );

    const banner = screen.getByTestId("loop-upgrade-pause-banner");
    expect(banner).toHaveAttribute("data-state", "paused");
    expect(banner).toHaveTextContent("Resuming does not rerun the unknown step");
    expect(screen.getByTestId("loop-upgrade-pause-review")).toHaveTextContent(
      "Review 3 steps needing a decision"
    );

    fireEvent.click(screen.getByTestId("loop-upgrade-pause-resume"));
    expect(onResume).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByTestId("loop-upgrade-pause-cancel"));
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("Should render the pausing boundary state without Resume while pause_requested is true", () => {
    render(
      <LoopUpgradePauseBanner
        onCancel={vi.fn()}
        onResume={vi.fn()}
        quarantinedCount={0}
        run={run({ status: "running", pause_reason: "upgrade_quarantine", pause_requested: true })}
      />
    );

    const banner = screen.getByTestId("loop-upgrade-pause-banner");
    expect(banner).toHaveAttribute("data-state", "pausing");
    expect(banner).toHaveTextContent("Resuming does not rerun the unknown step");
    expect(screen.queryByTestId("loop-upgrade-pause-resume")).not.toBeInTheDocument();
  });

  it("Should render nothing once resumed or paused for another reason", () => {
    const { container } = render(
      <LoopUpgradePauseBanner
        onCancel={vi.fn()}
        onResume={vi.fn()}
        quarantinedCount={0}
        run={run({ status: "running", pause_reason: "upgrade_quarantine", pause_requested: false })}
      />
    );
    expect(container).toBeEmptyDOMElement();
  });
});
