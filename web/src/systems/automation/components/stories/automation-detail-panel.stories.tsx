import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { PanelSurface } from "@/storybook/story-layout";

import {
  AutomationDetailPanel,
  type AutomationDetailPanelProps,
} from "../automation-detail/automation-detail-panel";
import type { AutomationEntity } from "../../lib/automation-entity";
import type { LinkedActionBlock } from "../../lib/automation-linked-action";
import { toAutomationView } from "../../lib/automation-view";
import { automationDiscardedRows } from "../../lib/automation-discarded";
import {
  discardedEventFixtures,
  lateOrdersJob,
  newIssueOffTrigger,
  quietRun,
  removedPricesTrigger,
  replayedRun,
} from "../../mocks/check-fixtures";
import {
  dependencyReviewJob,
  deployWebhookTrigger,
  makeDetailRun,
  morningDigestJob,
  morningDigestRuns,
  releaseChecklistJob,
  rerunDeliveryRuns,
  rerunDeliveryTrigger,
} from "../../mocks/detail-fixtures";
import { linkedActionJob } from "../../mocks/linked-action-fixtures";

const ctx = {
  timeZone: "UTC",
  workspaceName: (id: string) => (id === "ws_checkout_api" ? "checkout-api" : id),
};

function detailArgs(
  entity: AutomationEntity | undefined,
  overrides: Partial<AutomationDetailPanelProps> = {}
): AutomationDetailPanelProps {
  return {
    status: entity ? "ready" : "missing",
    statusMessage: "This automation is no longer available.",
    entity,
    view: entity ? toAutomationView(entity, ctx) : undefined,
    sentenceContext: ctx,
    loopWorkspaceName: "checkout-api",
    loopMissing: false,
    lastRanAt: null,
    runs: [],
    runsError: null,
    runsLoading: false,
    state: {
      isDeleting: false,
      isRunNowDisabled: false,
      isRunNowPending: false,
      isTogglePending: false,
    },
    onBack: fn(),
    onDelete: fn(),
    onEdit: fn(),
    onRetryRuns: fn(),
    onRunNow: fn(),
    onSetUpRetries: fn(),
    onToggleEnabled: fn(),
    ...overrides,
  };
}

function linkedActionState(
  block: LinkedActionBlock | null
): NonNullable<AutomationDetailPanelProps["linkedAction"]> {
  return {
    options: [],
    title: block === "missing" ? "draft-replies" : "Draft replies",
    block,
    isLoading: false,
    isError: false,
    onRetry: fn(),
  };
}

const meta: Meta<typeof AutomationDetailPanel> = {
  title: "systems/automation/components/AutomationDetailPanel",
  component: AutomationDetailPanel,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "One detail page for every automation (board automations-detail.html VC-01…09): sentence + switch, How it works, Runs, one-card rail, lockbar, Inspect, delete, states.",
      },
    },
  },
  decorators: [
    Story => (
      <PanelSurface>
        <Story />
      </PanelSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** VC-01 — a schedule that asks an agent: Run now, next 3 runs, mixed run history. */
export const Schedule: Story = {
  args: detailArgs(morningDigestJob, {
    lastRanAt: "2026-10-07T09:00:00Z",
    runs: morningDigestRuns,
  }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByTestId("automation-detail-sentence")).toHaveTextContent(
      "Every weekday at 09:00 UTC, ask summarizer."
    );
    await expect(canvas.getByTestId("automation-next-runs")).toBeVisible();
  },
};

/** VC-02 — an event that starts a Loop: Only if, labeled Loop inputs, handed-off runs. */
export const EventStartsLoop: Story = {
  args: detailArgs(rerunDeliveryTrigger, {
    lastRanAt: "2026-10-07T13:41:00Z",
    runs: rerunDeliveryRuns,
  }),
};

/** VC-03 — a link another app calls: endpoint, signed example, Public link + Security. */
export const Webhook: Story = {
  args: detailArgs(deployWebhookTrigger),
};

/** VC-04 — Retired task target: preserved read-only detail, no switch or Run now, archived historical run. */
export const RetiredTaskTarget: Story = {
  args: detailArgs(dependencyReviewJob, {
    runs: [
      makeDetailRun({
        id: "run_task",
        job_id: "dependency-review",
        status: "delegated",
        session_id: undefined,
        task_id: "task_review_42",
        ended_at: undefined,
      }),
    ],
  }),
};

/** VC-05 — from config: lockbar, On/Off and Run now only. */
export const FromConfig: Story = {
  args: detailArgs(releaseChecklistJob),
};

/** US-012 — a schedule with a check: the last test, and many quiet checks in one line. */
export const CheckFirst: Story = {
  args: detailArgs(lateOrdersJob, {
    check: {
      outcome: { kind: "start", text: "2 changes. A run would start." },
      pending: false,
      run: fn(),
    },
    lastRanAt: "2026-10-07T09:00:00Z",
    runs: [quietRun, ...morningDigestRuns],
  }),
};

/** US-011 — a quiet check that runs one action, and the runs that say what the action did. */
export const ThenRun: Story = {
  args: detailArgs(linkedActionJob, {
    linkedAction: linkedActionState(null),
    lastRanAt: "2026-10-07T09:00:00Z",
    runs: [
      makeDetailRun({
        id: "run_action_sent",
        metadata: { action_id: "draft-replies", action_state: "queued" },
      }),
      makeDetailRun({
        id: "run_action_refused",
        metadata: {
          action_id: "draft-replies",
          action_state: "refused",
          action_reason: "limit",
        },
      }),
    ],
  }),
};

/** US-011 EC — the action was renamed or removed, so the schedule only reports. */
export const ThenRunMissing: Story = {
  args: detailArgs(linkedActionJob, { linkedAction: linkedActionState("missing") }),
};

/** US-012 EC — the address is in a private network, so the check cannot read it. */
export const CheckRefused: Story = {
  args: detailArgs(lateOrdersJob, {
    check: {
      outcome: {
        kind: "problem",
        text: "The address is in a private network",
        detail: "CompozyOS reads only public addresses. Choose another address or use a script.",
      },
      pending: false,
      run: fn(),
    },
  }),
};

/** US-013 — the events that the filter stopped: one to run anyway, one with its run. */
export const DiscardedEvents: Story = {
  args: detailArgs(removedPricesTrigger, {
    runs: [replayedRun],
    discarded: {
      rows: automationDiscardedRows(discardedEventFixtures, removedPricesTrigger, [replayedRun]),
      isLoading: false,
      error: null,
      startingId: null,
      failure: null,
      onRetry: fn(),
      onRun: fn(),
    },
  }),
};

/** US-013 EC-2 — the extension is gone, so the trigger turned itself off and says why. */
export const TurnedOffByExtension: Story = {
  args: detailArgs(newIssueOffTrigger),
};

/** VC-06 — every run status and both skip reasons, one dictionary. */
export const RunStatuses: Story = {
  args: detailArgs(morningDigestJob, {
    runs: [
      makeDetailRun({
        id: "run_scheduled",
        status: "scheduled",
        session_id: undefined,
        ended_at: undefined,
      }),
      makeDetailRun({ id: "run_running", status: "running", ended_at: undefined }),
      makeDetailRun({
        id: "run_delegated",
        status: "delegated",
        session_id: undefined,
        loop_run_id: "looprun_8f3a2b",
      }),
      makeDetailRun({ id: "run_completed" }),
      makeDetailRun({
        id: "run_failed",
        status: "failed",
        session_id: undefined,
        error: "Agent summarizer was not available",
      }),
      makeDetailRun({ id: "run_canceled", status: "canceled", session_id: undefined }),
      makeDetailRun({
        id: "run_skipped",
        status: "canceled",
        session_id: undefined,
        metadata: { reason: "self_overlap" },
      }),
      makeDetailRun({
        id: "run_missed",
        status: "canceled",
        session_id: undefined,
        metadata: { reason: "misfire_grace_exceeded" },
      }),
    ],
  }),
};

/** VC-07 — Inspect: the machine truth for a job. */
export const Inspect: Story = {
  args: detailArgs(morningDigestJob),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByTestId("automation-inspect-btn"));
    const page = within(canvasElement.ownerDocument.body);
    await expect(await page.findByTestId("automation-inspect-tile-kind")).toHaveTextContent(
      "job · cron"
    );
  },
};

/** VC-08 — Delete by typing the name. */
export const DeleteConfirm: Story = {
  args: detailArgs(morningDigestJob),
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    await userEvent.click(page.getByTestId("automation-detail-overflow"));
    await userEvent.click(await page.findByTestId("automation-delete-btn"));
    await waitFor(() =>
      expect(page.getByRole("dialog", { name: "Delete automation?" })).toBeVisible()
    );
  },
};

/** VC-09 — loading keeps the geometry. */
export const Loading: Story = {
  args: detailArgs(undefined, { status: "loading" }),
};

/** VC-09 — a missing automation, with a way back. */
export const Missing: Story = {
  args: detailArgs(undefined),
};

/** VC-09 — an automation from another project, with a way back. */
export const OtherProject: Story = {
  args: detailArgs(undefined, {
    status: "elsewhere",
    statusMessage: "This automation belongs to another project. Switch to it to open this page.",
  }),
};
