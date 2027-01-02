// Suite: Automation detail panel
// Invariant: One detail grammar serves schedules, events and links — the sentence with its
// non-optimistic switch, "How it works" (Starts / Only if / Does), the shared run list, the
// one-card rail, the lockbar, Inspect, delete by typing the name, and states with a way back —
// and it renders only what the daemon can back (Run now for jobs, secret presence, recorded ids).
// Boundary IN: AutomationDetailPanel and the pure detail/run/inspect models it renders.
// Boundary OUT: data access, toasts and navigation (use-automation-detail-page.test.tsx);
// dispatch and persistence (daemon/store suites).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { AnchorHTMLAttributes } from "react";
import { toast } from "@compozy/ui";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { renderWithTopbar } from "@/test/render-with-topbar";

interface MockLinkProps extends AnchorHTMLAttributes<HTMLAnchorElement> {
  params?: { id?: string; name?: string; runId?: string };
  search?: { workspace?: string };
  to?: string;
}

vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, params, search, to, ...props }: MockLinkProps) => {
    const path = String(to)
      .replace("$runId", params?.runId ?? "")
      .replace("$name", params?.name ?? "")
      .replace("$id", params?.id ?? "");
    const href = search?.workspace ? `${path}?workspace=${search.workspace}` : path;
    return (
      <a href={href} {...props}>
        {children}
      </a>
    );
  },
  useNavigate: () => vi.fn(),
}));

import {
  AutomationDetailPanel,
  type AutomationDetailPanelProps,
} from "../automation-detail/automation-detail-panel";
import type { AutomationDiscarded } from "../../hooks/use-automation-checks";
import type { AutomationEntity } from "../../lib/automation-entity";
import { automationDiscardedRows } from "../../lib/automation-discarded";
import { checkTestFailure, checkTestOutcome } from "../../lib/automation-check-results";
import { toAutomationView } from "../../lib/automation-view";
import { AutomationApiError } from "../../adapters/automation-api-error";
import {
  checkTestFixture,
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
  makeDetailJob,
  makeDetailRun,
  makeDetailTrigger,
  morningDigestJob,
  morningDigestRuns,
  nightlyDeliveryJob,
  releaseChecklistJob,
  rerunDeliveryRuns,
  rerunDeliveryTrigger,
  summarizeFailuresTrigger,
} from "../../mocks/detail-fixtures";
import { linkedActionJob } from "../../mocks/linked-action-fixtures";

beforeEach(() => {
  vi.spyOn(toast, "error").mockReturnValue("toast");
  vi.spyOn(toast, "success").mockReturnValue("toast");
});

const NOW = new Date("2026-10-07T19:00:00Z");
const ctx = {
  timeZone: "UTC",
  workspaceName: (id: string) => (id === "ws_checkout_api" ? "checkout-api" : id),
};

function renderPanel(
  entity: AutomationEntity | undefined,
  overrides: Partial<AutomationDetailPanelProps> = {}
) {
  const handlers = {
    onBack: vi.fn(),
    onDelete: vi.fn(),
    onEdit: vi.fn(),
    onRetryRuns: vi.fn(),
    onRunNow: vi.fn(),
    onSetUpRetries: vi.fn(),
    onToggleEnabled: vi.fn(),
  };
  const build = (
    next: AutomationEntity | undefined,
    extra: Partial<AutomationDetailPanelProps>
  ) => (
    <AutomationDetailPanel
      entity={next}
      lastRanAt={null}
      loopMissing={false}
      loopWorkspaceName="checkout-api"
      runs={[]}
      runsError={null}
      runsLoading={false}
      sentenceContext={ctx}
      state={{
        isDeleting: false,
        isRunNowDisabled: false,
        isRunNowPending: false,
        isTogglePending: false,
      }}
      status={next ? "ready" : "missing"}
      statusMessage="This automation is no longer available."
      view={next ? toAutomationView(next, ctx) : undefined}
      {...handlers}
      {...extra}
    />
  );
  const view = renderWithTopbar(build(entity, overrides));
  return {
    ...handlers,
    container: view.container,
    rerenderPanel: (next: AutomationEntity, extra: Partial<AutomationDetailPanelProps> = {}) =>
      view.rerender(build(next, extra)),
  };
}

function mockClampMeasurements({
  scrollHeight,
  clientHeight,
}: {
  scrollHeight: number;
  clientHeight: number;
}) {
  vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockReturnValue(scrollHeight);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(clientHeight);
}

describe("AutomationDetailPanel", () => {
  beforeEach(() => {
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
  });
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    vi.clearAllMocks();
  });

  describe("head", () => {
    it("Should lead a schedule with its sentence, the On switch and a dated subhead (UT-060)", () => {
      renderPanel(morningDigestJob);

      expect(screen.getByTestId("topbar-title-text")).toHaveTextContent("morning-digest");
      expect(screen.getByTestId("automation-detail-sentence")).toHaveTextContent(
        "Every weekday at 09:00 UTC, ask summarizer."
      );
      expect(screen.getByTestId("automation-enable-label")).toHaveTextContent("On");
      expect(screen.getByRole("switch", { name: "Turn morning-digest on or off" })).toBeChecked();
      const subhead = screen.getByTestId("automation-detail-subhead");
      expect(subhead).toHaveTextContent("On a schedule");
      expect(subhead).toHaveTextContent("Project checkout-api");
      expect(subhead).toHaveTextContent("Next run in 14h");
      expect(subhead).toHaveTextContent("Updated");
    });

    it("Should keep panel-only props off the DOM (F10)", () => {
      const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
      renderPanel(morningDigestJob);

      expect(screen.getByTestId("automation-detail-panel")).not.toHaveAttribute("statusmessage");
      expect(
        consoleError.mock.calls.some(([message]) =>
          String(message).includes("React does not recognize")
        )
      ).toBe(false);
    });

    it("Should date an event by when it last ran instead of a next run (UT-060)", () => {
      renderPanel(rerunDeliveryTrigger, { lastRanAt: "2026-10-07T17:00:00Z" });

      const subhead = screen.getByTestId("automation-detail-subhead");
      expect(subhead).toHaveTextContent("On an event");
      expect(subhead).toHaveTextContent("Last ran 2h ago");
      expect(subhead).not.toHaveTextContent("Next run");
    });

    it("Should announce the transition and keep the confirmed state while the switch saves (UT-061)", () => {
      const { onToggleEnabled } = renderPanel(morningDigestJob, {
        state: {
          isDeleting: false,
          isRunNowDisabled: false,
          isRunNowPending: false,
          isTogglePending: true,
        },
      });

      const track = screen.getByTestId("automation-enable-switch");
      expect(screen.getByTestId("automation-enable-label")).toHaveTextContent("Turning off…");
      expect(track).toHaveAttribute("aria-checked", "true");
      fireEvent.click(track);
      expect(onToggleEnabled).not.toHaveBeenCalled();
    });

    it.each([
      {
        entity: makeDetailJob({
          id: "paused-digest",
          name: "paused-digest",
          enabled: false,
          next_run: null,
          scheduler: { job_id: "paused-digest", registered: false },
        }),
        pause: "Off. It won't run on its schedule until you turn it on.",
      },
      {
        entity: makeDetailJob({
          id: "failing-digest",
          name: "failing-digest",
          enabled: false,
          next_run: null,
          scheduler: { job_id: "failing-digest", registered: false },
          last_run: { id: "run_5", status: "failed", failure_streak: 5, paused_job: true },
        }),
        pause: "Paused after 5 failed runs. Fix the cause, then turn it on.",
      },
      {
        entity: makeDetailTrigger({ enabled: false }),
        pause: "Off. Matching events won't start it until you turn it on.",
      },
    ])("Should explain what Off means for $entity.name (UT-061)", ({ entity, pause }) => {
      const { onToggleEnabled } = renderPanel(entity);

      expect(screen.getByTestId("automation-enable-label")).toHaveTextContent("Off");
      expect(screen.getByTestId("automation-pause-line")).toHaveTextContent(pause);
      fireEvent.click(screen.getByTestId("automation-enable-switch"));
      expect(onToggleEnabled).toHaveBeenCalledWith(true);
    });

    it("Should drop the next run everywhere while a schedule is Off (UT-061)", () => {
      renderPanel(
        makeDetailJob({
          enabled: false,
          next_run: null,
          scheduler: { job_id: "morning-digest", registered: false },
        })
      );

      expect(screen.getByTestId("automation-detail-subhead")).toHaveTextContent("No next run");
      expect(screen.queryByTestId("automation-next-runs")).not.toBeInTheDocument();
    });
  });

  describe("how it works", () => {
    it("Should read a cron schedule in words with its zone, expression and next 3 runs (UT-063)", () => {
      renderPanel(morningDigestJob);

      const starts = screen.getByTestId("automation-rule-starts");
      expect(starts).toHaveTextContent("Every weekday at 09:00");
      expect(starts).toHaveTextContent("Monday to Friday · times in UTC · 0 9 * * 1-5");
      const nextRuns = within(screen.getByTestId("automation-next-runs")).getAllByRole("listitem");
      expect(nextRuns).toHaveLength(3);
      expect(nextRuns[0]).toHaveTextContent("in 14h");
      expect(nextRuns[0]).toHaveTextContent("Thu Oct 8, 09:00");
      expect(screen.queryByTestId("automation-rule-only-if")).not.toBeInTheDocument();
    });

    it("Should start the next runs with the run that the daemon holds, in the zone of the schedule", () => {
      // The held run can differ from the expression, for example while its agent has no capacity.
      const held = "2026-10-08T12:05:00Z";
      renderPanel(
        makeDetailJob({
          next_run: held,
          scheduler: { ...morningDigestJob.scheduler!, next_run_at: held },
        }),
        { sentenceContext: { ...ctx, timeZone: "America/Sao_Paulo" } }
      );

      expect(screen.getByTestId("automation-rule-starts")).toHaveTextContent(
        "Monday to Friday · times in America/Sao_Paulo · 0 9 * * 1-5"
      );
      const nextRuns = within(screen.getByTestId("automation-next-runs")).getAllByRole("listitem");
      expect(nextRuns.map(run => run.textContent)).toEqual([
        expect.stringContaining("Thu Oct 8, 09:05"),
        expect.stringContaining("Fri Oct 9, 09:00"),
        expect.stringContaining("Mon Oct 12, 09:00"),
      ]);
    });

    it("Should show only the run that the daemon holds while the zone is unknown", () => {
      renderPanel(morningDigestJob, { sentenceContext: { workspaceName: ctx.workspaceName } });

      const nextRuns = within(screen.getByTestId("automation-next-runs")).getAllByRole("listitem");
      expect(nextRuns).toHaveLength(1);
      expect(nextRuns[0]).toHaveTextContent("Thu Oct 8, 09:00");
    });

    it("Should count an every schedule from turn-on and mark a past once as already ran (UT-064)", () => {
      const { rerenderPanel } = renderPanel(releaseChecklistJob);

      let starts = screen.getByTestId("automation-rule-starts");
      expect(starts).toHaveTextContent("Every 30 minutes");
      expect(starts).toHaveTextContent("Starts counting from when it was turned on");
      expect(screen.queryByTestId("automation-next-runs")).not.toBeInTheDocument();

      rerenderPanel(
        makeDetailJob({ schedule: { mode: "at", time: "2026-10-01T09:00:00Z" }, scheduler: null })
      );
      starts = screen.getByTestId("automation-rule-starts");
      expect(starts).toHaveTextContent("Once, on Thu Oct 1 at 09:00 UTC");
      expect(starts).toHaveTextContent("Already ran");
      expect(screen.queryByTestId("automation-next-runs")).not.toBeInTheDocument();
    });

    it("Should translate the trigger scope without changing the project name or event ID", () => {
      renderPanel(rerunDeliveryTrigger);
      const starts = screen.getByTestId("automation-rule-starts");
      expect(starts).toHaveTextContent("In project checkout-api");
      const previous = getLocalePreference();
      try {
        act(() => {
          setLocalePreference("pt-BR");
        });
        expect(starts).toHaveTextContent("No projeto checkout-api");
        expect(starts).toHaveTextContent(rerunDeliveryTrigger.event);
      } finally {
        act(() => {
          setLocalePreference(previous);
        });
      }
    });

    it("Should render one Only if clause per condition joined with and (UT-065)", () => {
      renderPanel(deployWebhookTrigger);

      const onlyIf = screen.getByTestId("automation-rule-only-if");
      expect(onlyIf).toHaveTextContent("Action is");
      expect(onlyIf).toHaveTextContent("and branch is");
      expect(onlyIf).toHaveTextContent("data.action");
      expect(onlyIf).toHaveTextContent("data.branch");
    });

    it("Should show a schedule's message word for word and an event's message as a template (UT-066)", () => {
      // The clamp hides lines: content is taller than the three-line box.
      mockClampMeasurements({ scrollHeight: 96, clientHeight: 54 });
      const { rerenderPanel } = renderPanel(morningDigestJob);

      const does = screen.getByTestId("automation-rule-does");
      expect(does).toHaveTextContent("Ask Summarizer");
      expect(does).toHaveTextContent("word for word");
      expect(screen.getByTestId("automation-prompt-preview")).toHaveAttribute(
        "data-expanded",
        "false"
      );
      fireEvent.click(screen.getByRole("button", { name: "Show full prompt" }));
      expect(screen.getByTestId("automation-prompt-preview")).toHaveAttribute(
        "data-expanded",
        "true"
      );

      rerenderPanel(summarizeFailuresTrigger);
      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent(
        "The message is filled in from each event."
      );
      expect(screen.getByText("{{ .Data.session_id }}")).toHaveAttribute("data-tone", "variable");
    });

    it("Should offer Show full prompt only when the three-line clamp truncates (F11)", () => {
      mockClampMeasurements({ scrollHeight: 18, clientHeight: 18 });
      renderPanel(makeDetailJob({ prompt: "Summarize yesterday's sessions." }));

      expect(screen.getByTestId("automation-prompt-preview")).toHaveTextContent(
        "Summarize yesterday's sessions."
      );
      expect(screen.queryByRole("button", { name: "Show full prompt" })).not.toBeInTheDocument();
    });

    it("Should list a Loop's inputs as from-the-event and always rows with a linked Loop (UT-067)", () => {
      renderPanel(rerunDeliveryTrigger);

      expect(screen.getByTestId("automation-loop-link")).toHaveAttribute(
        "href",
        "/loops/software-delivery?workspace=ws_checkout_api"
      );
      const inputs = screen.getByTestId("automation-loop-inputs");
      expect(inputs).toHaveTextContent("slug←data.session_namefrom the event");
      expect(inputs).toHaveTextContent("target_branch=mainalways");
    });

    it("Should read a schedule that starts a Loop with its linked Loop and fixed inputs (UT-067)", () => {
      renderPanel(nightlyDeliveryJob);

      expect(screen.getByTestId("automation-detail-sentence")).toHaveTextContent(
        "Every day at 02:00 UTC, start the Loop software-delivery on main."
      );
      expect(screen.getByTestId("automation-loop-link")).toHaveAttribute(
        "href",
        "/loops/software-delivery?workspace=ws_checkout_api"
      );
      expect(screen.getByTestId("automation-loop-inputs")).toHaveTextContent(
        "target_branch=mainalways"
      );
      expect(screen.getByTestId("automation-rail-details")).toHaveTextContent(
        "Loopsoftware-deliveryLoop projectcheckout-api"
      );
    });

    it("Should preserve a retired task target read-only, and give a link its endpoint and signed example (UT-068)", async () => {
      const user = userEvent.setup();
      const { rerenderPanel } = renderPanel(dependencyReviewJob);

      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent("Retired task target");
      const task = screen.getByTestId("automation-task-details");
      expect(task).toHaveTextContent("TitleReview dependency updates");
      expect(task).toHaveTextContent("ForAgent pool reviewers");
      expect(screen.getByTestId("automation-pause-line")).toHaveTextContent(
        "Retired task target — no longer runs. Switch to an agent or Loop target."
      );
      expect(screen.queryByTestId("automation-enable-switch")).not.toBeInTheDocument();
      expect(screen.queryByTestId("automation-run-now-btn")).not.toBeInTheDocument();
      expect(screen.queryByTestId("automation-edit-btn")).not.toBeInTheDocument();

      rerenderPanel(deployWebhookTrigger);
      const endpoint = screen.getByTestId("automation-webhook-endpoint");
      expect(endpoint).toHaveTextContent(
        "POST/api/webhooks/workspaces/ws_checkout_api/deploy--wbh_abc123"
      );
      expect(within(endpoint).getByRole("button", { name: "Copy webhook path" })).toBeVisible();
      await user.click(screen.getByTestId("automation-webhook-example-toggle"));
      expect(endpoint).toHaveTextContent("X-Compozy-Webhook-Signature");
    });

    it("Should keep a deleted Loop's name unlinked and say it is gone (UT-069)", () => {
      renderPanel(rerunDeliveryTrigger, { loopMissing: true });

      expect(screen.queryByTestId("automation-loop-link")).not.toBeInTheDocument();
      expect(screen.getByTestId("automation-loop-name")).toHaveTextContent("software-delivery");
      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent(
        "This Loop no longer exists."
      );
    });
  });

  describe("runs", () => {
    it("Should read each run as glyph + shared word, with one drawer open at a time (UT-070)", () => {
      renderPanel(morningDigestJob, { runs: morningDigestRuns });

      const completed = screen.getByTestId("automation-run-run_001");
      expect(completed).toHaveTextContent("Completed");
      expect(completed).toHaveTextContent("Sessionsess_9f2a1c");
      expect(completed).toHaveTextContent("42s");
      expect(completed.querySelector("[data-state='done']")).not.toBeNull();
      expect(screen.getByTestId("automation-run-run_missed")).toHaveTextContent(
        "MissedThe start window expired"
      );

      fireEvent.click(completed);
      const drawer = screen.getByTestId("automation-run-drawer-run_001");
      expect(drawer).toBeVisible();
      expect(completed).toHaveAttribute("aria-controls", drawer.id);
      expect(drawer).toHaveTextContent("sess_9f2a1c");
      fireEvent.click(screen.getByTestId("automation-run-run_missed"));
      expect(screen.getByTestId("automation-run-drawer-run_001")).not.toBeVisible();
      expect(screen.getByTestId("automation-run-drawer-run_missed")).toHaveTextContent(
        "The start window expired."
      );
    });

    it("Should control only the matching run drawer when two windows show the same run", () => {
      const left = within(renderPanel(morningDigestJob, { runs: morningDigestRuns }).container);
      const right = within(renderPanel(morningDigestJob, { runs: morningDigestRuns }).container);
      const first = left.getByTestId("automation-run-run_001");
      const second = right.getByTestId("automation-run-run_001");
      const firstDrawer = left.getByTestId("automation-run-drawer-run_001");
      const secondDrawer = right.getByTestId("automation-run-drawer-run_001");
      expect(firstDrawer.id).not.toBe(secondDrawer.id);
      expect(first).toHaveAttribute("aria-controls", firstDrawer.id);
      expect(second).toHaveAttribute("aria-controls", secondDrawer.id);
      fireEvent.click(second);
      expect(firstDrawer).not.toBeVisible();
      expect(secondDrawer).toBeVisible();
    });

    it("Should keep a failure's cause muted on the row and red only in its drawer (UT-071)", () => {
      const { onSetUpRetries } = renderPanel(morningDigestJob, { runs: morningDigestRuns });

      const row = screen.getByTestId("automation-run-run_failed");
      expect(within(row).getByText("Agent summarizer was not available")).toHaveAttribute(
        "data-tone",
        "neutral"
      );
      fireEvent.click(row);
      const drawer = screen.getByTestId("automation-run-drawer-run_failed");
      expect(within(drawer).getByText("Agent summarizer was not available")).toHaveAttribute(
        "data-tone",
        "destructive"
      );
      expect(drawer).toHaveTextContent("Attempt 2.");
      fireEvent.click(within(drawer).getByRole("button", { name: "Set up retries" }));
      expect(onSetUpRetries).toHaveBeenCalledOnce();
      expect(screen.getByTestId("automation-run-run_manual")).toHaveTextContent(
        "Run now · Sessionsess_4b80d2"
      );
    });

    it("Should open what each run produced: session or loop run, and keep archived tasks read-only (UT-072)", () => {
      const { rerenderPanel } = renderPanel(rerunDeliveryTrigger, { runs: rerunDeliveryRuns });

      fireEvent.click(screen.getByTestId("automation-run-run_handed_off"));
      expect(screen.getByTestId("automation-run-run_handed_off")).toHaveTextContent("Handed off");
      expect(screen.getByTestId("automation-run-open-run_handed_off")).toHaveAttribute(
        "href",
        "/loop-runs/looprun_8f3a2bce41d07a55?workspace=ws_checkout_api"
      );

      rerenderPanel(dependencyReviewJob, {
        runs: [
          makeDetailRun({
            id: "run_task",
            status: "delegated",
            session_id: undefined,
            task_id: "task_42",
          }),
        ],
      });
      const archivedRow = screen.getByTestId("automation-run-run_task");
      expect(archivedRow).toHaveTextContent("Archived tasktask_42");
      fireEvent.click(archivedRow);
      expect(screen.getByTestId("automation-run-drawer-run_task")).toHaveTextContent(
        "Created a historical task record. Past run details stay readable here."
      );
      expect(screen.queryByTestId("automation-run-open-run_task")).not.toBeInTheDocument();

      rerenderPanel(morningDigestJob, { runs: morningDigestRuns });
      fireEvent.click(screen.getByTestId("automation-run-run_001"));
      expect(screen.getByTestId("automation-run-open-run_001")).toHaveAttribute(
        "href",
        "/session/sess_9f2a1c"
      );
    });

    it("Should say no runs yet and, for a schedule that is on, when the next one is (UT-073)", () => {
      const { rerenderPanel } = renderPanel(morningDigestJob);

      expect(screen.getByTestId("automation-run-list-empty")).toHaveTextContent("No runs yet");
      expect(screen.getByTestId("automation-run-list-empty")).toHaveTextContent("Next run in 14h");

      rerenderPanel(rerunDeliveryTrigger);
      expect(screen.getByTestId("automation-run-list-empty")).not.toHaveTextContent("Next run");
    });

    it("Should offer Try again when the runs cannot be read", () => {
      const { onRetryRuns } = renderPanel(morningDigestJob, {
        runsError: new Error("runs unavailable"),
      });

      expect(screen.getByTestId("automation-run-list-error")).toHaveTextContent("runs unavailable");
      fireEvent.click(screen.getByRole("button", { name: "Try again" }));
      expect(onRetryRuns).toHaveBeenCalledOnce();
    });
  });

  describe("actions", () => {
    it("Should offer Run now for schedules only, Starting… while pending, disabled when unavailable (UT-074)", () => {
      const { onRunNow, rerenderPanel } = renderPanel(
        makeDetailJob({
          enabled: false,
          next_run: null,
          scheduler: { job_id: "morning-digest", registered: false },
        })
      );

      fireEvent.click(screen.getByRole("button", { name: "Run now" }));
      expect(onRunNow).toHaveBeenCalledOnce();

      rerenderPanel(morningDigestJob, {
        state: {
          isDeleting: false,
          isRunNowDisabled: false,
          isRunNowPending: true,
          isTogglePending: false,
        },
      });
      expect(screen.getByTestId("automation-run-now-btn")).toHaveTextContent("Starting…");
      expect(screen.getByTestId("automation-run-now-btn")).toBeDisabled();

      rerenderPanel(morningDigestJob, {
        state: {
          isDeleting: false,
          isRunNowDisabled: true,
          isRunNowPending: false,
          isTogglePending: false,
        },
      });
      expect(screen.getByTestId("automation-run-now-btn")).toBeDisabled();

      rerenderPanel(summarizeFailuresTrigger);
      expect(screen.queryByTestId("automation-run-now-btn")).not.toBeInTheDocument();
      expect(screen.queryByText("Run now")).not.toBeInTheDocument();
    });

    it("Should give config automations the lockbar and On/Off only, keeping Run now (UT-077)", () => {
      renderPanel(releaseChecklistJob);

      expect(screen.getByTestId("automation-lockbar")).toHaveTextContent(
        'This automation is defined in configuration files. You can only turn it on or off here. Lives in config.toml — [[automation.jobs]] name = "release-checklist"'
      );
      expect(screen.queryByTestId("automation-edit-btn")).not.toBeInTheDocument();
      expect(screen.getByTestId("automation-run-now-btn")).toBeEnabled();
      expect(screen.getByTestId("automation-enable-switch")).toBeEnabled();
      fireEvent.click(screen.getByTestId("automation-detail-overflow"));
      expect(screen.getByTestId("automation-edit-in-config")).toHaveAttribute(
        "aria-disabled",
        "true"
      );
      expect(screen.queryByTestId("automation-delete-btn")).not.toBeInTheDocument();
    });

    it("Should name the package for package automations and cite the trigger table for config triggers", () => {
      const { rerenderPanel } = renderPanel(makeDetailTrigger({ source: "package" }));

      expect(screen.getByTestId("automation-lockbar")).toHaveTextContent(
        "This automation is provided by an installed package."
      );
      rerenderPanel(makeDetailTrigger({ source: "config" }));
      expect(screen.getByTestId("automation-lockbar")).toHaveTextContent(
        '[[automation.triggers]] name = "rerun-delivery"'
      );
    });

    it("Should offer the row's automation menu, with the copies behind Copy", async () => {
      const user = userEvent.setup();
      renderPanel(deployWebhookTrigger);

      await user.click(screen.getByTestId("automation-detail-overflow"));
      const menu = await screen.findByTestId("automation-detail-overflow-menu");
      expect(
        within(menu)
          .getAllByRole("menuitem")
          .map(item => item.textContent?.trim())
      ).toEqual(["Edit", "Inspect", "Copy", "Delete automation…"]);
      await user.click(within(menu).getByRole("menuitem", { name: "Copy" }));
      expect(await screen.findByRole("menuitem", { name: "Copy link" })).toBeVisible();
      expect(screen.getByTestId("automation-copy-id-btn")).toBeVisible();
    });

    it("Should report a copy failure when the browser has no Clipboard API", async () => {
      // Set up before removing the Clipboard API: setup installs its own clipboard stub.
      const user = userEvent.setup();
      const descriptor = Object.getOwnPropertyDescriptor(navigator, "clipboard");
      Object.defineProperty(navigator, "clipboard", { configurable: true, value: undefined });
      try {
        renderPanel(morningDigestJob);
        await user.click(screen.getByTestId("automation-detail-overflow"));
        // A schedule has one copy, so it sits at the top level instead of behind Copy.
        const menu = await screen.findByTestId("automation-detail-overflow-menu");
        expect(within(menu).queryByRole("menuitem", { name: "Copy" })).not.toBeInTheDocument();
        await user.click(within(menu).getByTestId("automation-copy-id-btn"));
        expect(toast.error).toHaveBeenCalledWith("Could not copy the automation ID.");
      } finally {
        if (descriptor) Object.defineProperty(navigator, "clipboard", descriptor);
        else Reflect.deleteProperty(navigator, "clipboard");
      }
    });

    it("Should keep Delete disabled until the exact name is typed (UT-079)", async () => {
      vi.useRealTimers();
      const user = userEvent.setup();
      const { onDelete, onEdit } = renderPanel(morningDigestJob);

      await user.click(screen.getByTestId("automation-edit-btn"));
      expect(onEdit).toHaveBeenCalledOnce();
      fireEvent.click(screen.getByTestId("automation-detail-overflow"));
      fireEvent.click(screen.getByTestId("automation-delete-btn"));
      const dialog = screen.getByRole("dialog", { name: "Delete automation?" });
      expect(dialog).toHaveTextContent(
        "This permanently deletes morning-digest. Its schedule will stop asking summarizer. Past runs stay in the log."
      );
      const confirm = screen.getByTestId("confirm-delete-automation-btn");
      await user.type(screen.getByLabelText("Type to confirm"), "morning-diges");
      expect(confirm).toBeDisabled();
      await user.type(screen.getByLabelText("Type to confirm"), "t");
      await user.click(confirm);
      expect(onDelete).toHaveBeenCalledOnce();
    });

    it("Should keep the dialog open with the daemon's error when delete fails (UT-079)", async () => {
      vi.useRealTimers();
      const user = userEvent.setup();
      renderPanel(rerunDeliveryTrigger, {
        onDelete: () => Promise.reject(new Error("Internal server error")),
      });

      fireEvent.click(screen.getByTestId("automation-detail-overflow"));
      fireEvent.click(screen.getByTestId("automation-delete-btn"));
      expect(screen.getByRole("dialog", { name: "Delete automation?" })).toHaveTextContent(
        "Matching events will stop starting it. Past runs stay in the log."
      );
      await user.type(screen.getByLabelText("Type to confirm"), "rerun-delivery");
      await user.click(screen.getByTestId("confirm-delete-automation-btn"));
      expect(await screen.findByTestId("automation-delete-error")).toHaveTextContent(
        "Internal server error"
      );
      expect(screen.getByRole("dialog", { name: "Delete automation?" })).toBeInTheDocument();
    });
  });

  describe("rail and inspect", () => {
    it("Should give a schedule one rail card with Details, Schedule, Reliability, Identity and the CLI hint (UT-076)", () => {
      renderPanel(morningDigestJob, { lastRanAt: "2026-10-07T09:00:00Z" });

      const rail = screen.getByTestId("automation-rail");
      expect(within(rail).getByTestId("automation-rail-details")).toHaveTextContent(
        "StartsOn a scheduleDoesAsk an agentAgentSummarizerLocationProject checkout-apiSourceYou created this"
      );
      const schedule = within(rail).getByTestId("automation-rail-schedule");
      expect(schedule).toHaveTextContent("RepeatsEvery weekday at 09:00 UTC");
      expect(schedule).toHaveTextContent("Time zoneUTC");
      expect(schedule).toHaveTextContent("Missed runsSkip missed");
      expect(within(rail).getByTestId("automation-rail-reliability")).toHaveTextContent(
        "RetriesNo retriesRun limitUp to 12 runs per hour"
      );
      expect(within(rail).getByTestId("automation-rail-identity")).toHaveTextContent(
        "morning-digest"
      );
      expect(screen.getByTestId("automation-rail-cli")).toHaveTextContent(
        "compozy automation jobs get morning-digest"
      );
      expect(within(rail).queryByTestId("automation-rail-public-link")).not.toBeInTheDocument();
    });

    it("Should replace Schedule with Public link and Security for a link, never the secret (UT-076)", () => {
      const { rerenderPanel } = renderPanel(deployWebhookTrigger);

      expect(screen.queryByTestId("automation-rail-schedule")).not.toBeInTheDocument();
      expect(screen.getByTestId("automation-rail-public-link")).toHaveTextContent("StatusLive");
      expect(screen.getByTestId("automation-rail-security")).toHaveTextContent("Signing secretSet");

      rerenderPanel(
        makeDetailTrigger({
          ...deployWebhookTrigger,
          webhook_secret_present: false,
          ingress: { ...deployWebhookTrigger.ingress!, reachability: "broken" },
        })
      );
      expect(screen.getByText("Broken")).toHaveAttribute("data-tone", "destructive");
      expect(screen.getByTestId("automation-rail-security")).toHaveTextContent(
        "Signing secretNot set"
      );
    });

    it("Should show a job's machine truth and scheduler state in Inspect (UT-078)", async () => {
      vi.useRealTimers();
      const user = userEvent.setup();
      renderPanel(morningDigestJob);

      await user.click(screen.getByTestId("automation-inspect-btn"));
      const sheet = await screen.findByTestId("automation-inspect-sheet");
      expect(sheet).toHaveTextContent("CompozyOS stores this as a job.");
      expect(screen.getByTestId("automation-inspect-tile-kind")).toHaveTextContent("job · cron");
      expect(screen.getByTestId("automation-inspect-tile-scheduler")).toHaveTextContent(
        "Registered"
      );
      expect(screen.getByTestId("automation-inspect-tile-missed")).toHaveTextContent("1");
      expect(screen.getByTestId("automation-inspect-tile-last-fire")).toHaveTextContent(
        "fire_morning_digest_118"
      );
      expect(screen.getByTestId("automation-inspect-diagnostics")).toHaveTextContent(
        "Expression 0 9 * * 1-5 · catch-up skip_missed · grace 30s · fire limit 12 / 1h."
      );
      await user.click(screen.getByRole("tab", { name: "Scheduler state" }));
      await waitFor(() =>
        expect(screen.getByTestId("automation-inspect-raw")).toHaveTextContent('"registered": true')
      );
    });

    it("Should show a trigger's sample event in Inspect without its secret (UT-078)", async () => {
      vi.useRealTimers();
      const user = userEvent.setup();
      renderPanel(deployWebhookTrigger);

      await user.click(screen.getByTestId("automation-inspect-btn"));
      const sheet = await screen.findByTestId("automation-inspect-sheet");
      expect(sheet).toHaveTextContent("CompozyOS stores this as a trigger.");
      expect(screen.getByTestId("automation-inspect-tile-kind")).toHaveTextContent(
        "trigger · webhook"
      );
      expect(screen.getByTestId("automation-inspect-tile-secret")).toHaveTextContent("present");
      await user.click(screen.getByRole("tab", { name: "Sample event" }));
      await waitFor(() =>
        expect(screen.getByTestId("automation-inspect-raw")).toHaveTextContent(
          '"endpoint": "deploy--wbh_abc123"'
        )
      );
    });

    it("Should close overlays owned by one automation when the route changes automation", async () => {
      vi.useRealTimers();
      const user = userEvent.setup();
      const { rerenderPanel } = renderPanel(morningDigestJob);

      await user.click(screen.getByTestId("automation-inspect-btn"));
      expect(await screen.findByTestId("automation-inspect-sheet")).toBeInTheDocument();
      rerenderPanel(rerunDeliveryTrigger);
      await waitFor(() =>
        expect(screen.queryByTestId("automation-inspect-sheet")).not.toBeInTheDocument()
      );
    });
  });

  describe("states", () => {
    it.each([
      {
        status: "missing" as const,
        message: "This automation is no longer available.",
        testId: "automation-detail-empty",
        title: "Automation unavailable",
      },
      {
        status: "elsewhere" as const,
        message: "This automation belongs to another project. Switch to it to open this page.",
        testId: "automation-detail-elsewhere",
        title: "Unable to load details",
      },
    ])(
      "Should offer a way back from the $status state (UT-080)",
      ({ status, message, testId, title }) => {
        const { onBack } = renderPanel(undefined, { status, statusMessage: message });

        expect(screen.getByTestId(testId)).toHaveTextContent(title);
        expect(screen.getByTestId(testId)).toHaveTextContent(message);
        fireEvent.click(screen.getByRole("button", { name: "Back to Automations" }));
        expect(onBack).toHaveBeenCalledOnce();
      }
    );

    it("Should hold the page geometry while loading instead of guessing a sentence (UT-080)", () => {
      renderPanel(undefined, { status: "loading" });

      expect(screen.getByTestId("automation-detail-loading")).toBeInTheDocument();
      expect(screen.queryByTestId("automation-detail-sentence")).not.toBeInTheDocument();
      // The head says what loads until the automation gives its own name.
      expect(screen.getByRole("heading", { level: 1, name: "Automation" })).toBeInTheDocument();
    });

    it.each([
      { kind: "job" as const, schedule: true },
      { kind: "trigger" as const, schedule: false },
    ])(
      "Should hold one busy region with the bands of a $kind (schedule band: $schedule)",
      ({ kind, schedule }) => {
        renderPanel(undefined, { status: "loading", kind });

        const loading = screen.getByTestId("automation-detail-loading");
        const region = within(loading).getByRole("status");
        expect(region).toHaveAttribute("aria-busy", "true");
        expect(region).toHaveTextContent("Loading automation details");
        // Real labels over placeholder rows; only a schedule has a Schedule band.
        expect(within(loading).getByText("How it works")).toBeVisible();
        expect(within(loading).getByText("Runs")).toBeVisible();
        expect(within(loading).getByText("Reliability")).toBeVisible();
        expect(within(loading).queryByText("Schedule") !== null).toBe(schedule);
      }
    );

    it("Should label an Act schedule as work in the rule summary", () => {
      const job = makeDetailJob({
        target_kind: "agent_instance",
        delivery_mode: "act",
        prompt: "Send the report.",
        last_run: { id: "run-act", status: "failed" },
        last_read_status: {
          occurrence_id: "prior-check",
          checked_at: "2026-10-07T08:00:00Z",
          read_status: "ok",
          unsatisfied_reads: [],
        },
      });
      const view = toAutomationView(job);
      expect(view.lastReadStatus).toBeUndefined();
      expect(view.lastRun?.status).toBe("failed");
      renderPanel(job);
      expect(screen.getByTestId("automation-rail-schedule")).not.toHaveTextContent(
        "Verified clean"
      );
      expect(screen.queryByTestId("automation-detail-read-status")).toBeNull();
      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent("Do the work");
      expect(screen.getByTestId("automation-rule-does")).not.toHaveTextContent("Check with");
    });

    it("Should surface per-job timezone and last_read_status for scheduled agent_instance jobs [IT-008]", () => {
      renderPanel(
        makeDetailJob({
          target_kind: "agent_instance",
          target_instance_scope: "",
          schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/Sao_Paulo" },
          delivery_mode: "report_always",
          respect_quiet_window: false,
          last_read_status: {
            occurrence_id: "occ-1",
            checked_at: "2026-10-07T08:00:00Z",
            read_status: "incomplete_read",
            unsatisfied_reads: [{ read_id: "ana-thread", reason: "missing" }],
          },
          required_reads: [{ id: "ana-thread", tool: "mcp__gmail__get_thread" }],
        })
      );

      expect(screen.getByTestId("automation-rule-starts")).toHaveTextContent("America/Sao_Paulo");
      expect(screen.getByTestId("automation-rail-schedule")).toHaveTextContent("America/Sao_Paulo");
      expect(screen.getByTestId("automation-rail-schedule")).toHaveTextContent("Incomplete read");
      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent("Incomplete read");
      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent("Always send a report");
      expect(screen.getByTestId("automation-rule-does")).toHaveTextContent(
        "Runs during quiet hours"
      );
    });
  });

  describe("check first (US-012)", () => {
    it("Should name the check between Starts and Does and say what a test found", () => {
      const run = vi.fn();
      const { rerenderPanel } = renderPanel(lateOrdersJob, {
        check: { outcome: null, pending: false, run },
      });

      const check = screen.getByTestId("automation-rule-check");
      expect(check).toHaveTextContent("Web address");
      expect(check).toHaveTextContent("https://status.example.com/orders");
      expect(check).toHaveTextContent("A test starts nothing and saves nothing.");
      fireEvent.click(screen.getByTestId("automation-check-test"));
      expect(run).toHaveBeenCalledOnce();

      rerenderPanel(lateOrdersJob, {
        check: { outcome: checkTestOutcome(checkTestFixture), pending: false, run },
      });
      expect(screen.getByTestId("automation-check-test-result")).toHaveTextContent(
        "2 changes. A run would start."
      );

      const refused = new AutomationApiError("refused", 422, "precheck_private_address");
      rerenderPanel(lateOrdersJob, {
        check: { outcome: checkTestFailure(refused), pending: false, run },
      });
      expect(screen.getByTestId("automation-check-test-result")).toHaveTextContent(
        "The address is in a private network"
      );
      expect(screen.getByTestId("automation-rule-check")).toHaveTextContent(
        "CompozyOS reads only public addresses."
      );
    });

    it("Should tell two checks of one host apart and keep the query of an address hidden", () => {
      const at = (url: string) =>
        makeDetailJob({ ...lateOrdersJob, precheck: { kind: "http", with: { url } } });
      const { rerenderPanel } = renderPanel(at("https://status.example.com/stock?key=abc123"));
      const check = () => screen.getByTestId("automation-rule-check");
      expect(check()).toHaveTextContent("https://status.example.com/stock?…");
      expect(check()).not.toHaveTextContent("abc123");

      rerenderPanel(at("https://status.example.com/"));
      expect(check()).toHaveTextContent("https://status.example.com ·");
    });

    it("Should have no check row for a schedule without a check", () => {
      renderPanel(morningDigestJob, { check: { outcome: null, pending: false, run: vi.fn() } });
      expect(screen.queryByTestId("automation-rule-check")).not.toBeInTheDocument();
    });

    it("Should give many quiet checks one line with nothing to open", () => {
      renderPanel(lateOrdersJob, { runs: [quietRun] });

      const line = screen.getByTestId("automation-run-quiet-run_quiet");
      expect(line).toHaveTextContent("Checked 47 times since");
      expect(line).toHaveTextContent("No change");
      expect(within(line).queryByRole("link")).not.toBeInTheDocument();
      expect(within(line).queryByRole("button")).not.toBeInTheDocument();
    });
  });

  describe("linked action (US-011)", () => {
    const action = {
      options: [],
      title: "Draft replies",
      block: null,
      isLoading: false,
      isError: false,
      onRetry: vi.fn(),
    };

    it("Should name the action after Does and say what stops it", () => {
      const { rerenderPanel } = renderPanel(linkedActionJob, { linkedAction: action });
      const row = () => screen.getByTestId("automation-rule-then-run");
      expect(row()).toHaveTextContent("Then run");
      expect(row()).toHaveTextContent("Draft replies");
      expect(row()).toHaveTextContent("Runs without a question");
      expect(within(row()).queryByTestId("automation-open-heartbeat")).not.toBeInTheDocument();

      rerenderPanel(linkedActionJob, { linkedAction: { ...action, block: "consent" } });
      expect(row()).toHaveTextContent("The schedule only reports until you allow this action");
      expect(within(row()).getByTestId("automation-open-heartbeat")).toBeInTheDocument();

      rerenderPanel(linkedActionJob, { linkedAction: { ...action, block: "missing" } });
      expect(row()).toHaveTextContent("Action not found.");
    });

    it("Should have no Then run row for a schedule without an action", () => {
      renderPanel(morningDigestJob, { linkedAction: null });
      expect(screen.queryByTestId("automation-rule-then-run")).not.toBeInTheDocument();
    });
  });

  describe("source of a trigger (US-013)", () => {
    function discardedOf(overrides: Partial<AutomationDiscarded> = {}): AutomationDiscarded {
      return {
        rows: automationDiscardedRows(discardedEventFixtures, removedPricesTrigger, [replayedRun]),
        isLoading: false,
        error: null,
        startingId: null,
        failure: null,
        onRetry: vi.fn(),
        onRun: vi.fn(),
        ...overrides,
      };
    }

    it("Should name the source and its rules in words", () => {
      renderPanel(removedPricesTrigger);

      const starts = screen.getByTestId("automation-rule-starts");
      expect(starts).toHaveTextContent("When a file changes");
      expect(starts).toHaveTextContent("prices/*.csv");
      expect(screen.getByTestId("automation-rule-only-if")).toHaveTextContent("Removed");
      expect(screen.getByTestId("automation-detail-panel")).not.toHaveTextContent(
        "Extension event"
      );
      expect(screen.queryByTestId("automation-discarded")).not.toBeInTheDocument();
    });

    it("Should start a discarded event one time and then open its run", () => {
      const onRun = vi.fn();
      const { rerenderPanel } = renderPanel(removedPricesTrigger, {
        discarded: discardedOf({ onRun }),
      });

      const waiting = screen.getByTestId("automation-discarded-dsc_2");
      expect(waiting).toHaveTextContent("prices/january.csv");
      expect(waiting).toHaveTextContent("Did not match:");
      expect(waiting).toHaveTextContent("Removed");
      fireEvent.click(
        within(waiting).getByRole("button", { name: "Run anyway: prices/january.csv" })
      );
      expect(onRun).toHaveBeenCalledExactlyOnceWith("dsc_2");

      // The event that already ran has its run and no second start.
      expect(screen.getByTestId("automation-discarded-open-dsc_1")).toHaveAttribute(
        "href",
        "/session/sess_replayed"
      );
      expect(screen.queryByTestId("automation-discarded-run-dsc_1")).not.toBeInTheDocument();

      rerenderPanel(removedPricesTrigger, { discarded: discardedOf({ startingId: "dsc_2" }) });
      expect(screen.getByTestId("automation-discarded-run-dsc_2")).toBeDisabled();

      rerenderPanel(removedPricesTrigger, {
        discarded: discardedOf({ failure: { id: "dsc_2", message: "fire limit reached" } }),
      });
      expect(
        within(screen.getByTestId("automation-discarded-dsc_2")).getByRole("alert")
      ).toHaveTextContent("fire limit reached");
    });

    it("Should say why a trigger turned itself off and where to repair it", () => {
      const { rerenderPanel } = renderPanel(newIssueOffTrigger);

      const notice = screen.getByTestId("automation-off-notice");
      expect(notice).toHaveTextContent("The GitHub extension is not available");
      expect(within(notice).getByRole("link")).toHaveAttribute("href", "/marketplace");

      rerenderPanel(makeDetailTrigger({ ...newIssueOffTrigger, disabled_reason: "new_reason" }));
      expect(screen.getByTestId("automation-off-notice")).toHaveTextContent(
        "CompozyOS turned it off because it could not start."
      );
      expect(screen.getByTestId("automation-off-notice")).not.toHaveTextContent("new_reason");

      rerenderPanel(makeDetailTrigger({ ...newIssueOffTrigger, disabled_reason: undefined }));
      expect(screen.queryByTestId("automation-off-notice")).not.toBeInTheDocument();
    });
  });
});
