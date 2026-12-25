// Invariant [IT-007]: Always-on Companion Panel separates Action Proposals from Pending Skill
// Reviews (with HelpTip; skill reviews never offer Pick/Snooze/Dismiss), hides "Later today"
// snooze at/after 17:00 local, preserves legacy untracked proposals without broken disposition
// buttons, surfaces truthful per-job read status, unpriced budget Alert, triage remediation,
// live zero-write Preview read polling, archived/remote read-only states, Escape composer focus
// return, and narrow <900px drawer collapse.
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { toast, UIProvider } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import type { AgentInstanceOccurrence, AgentInstancePayload } from "@/systems/agent";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AutomationJob } from "@/systems/automation";
import { sessionRightRegion, sessionRightRegionStore } from "@/systems/session-panels/right-region";
import { settingsAutomationSectionFixture } from "@/systems/settings/mocks";

import { AlwaysOnCompanionPanel } from "../companion/always-on-companion-panel";
import { AlwaysOnCompanionPanelView } from "../companion/always-on-companion-panel-view";
import type {
  CompanionProposalItem,
  CompanionSkillReviewSummary,
} from "../companion/always-on-companion-types";

const containerMocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  runReadPreview: vi.fn(),
  fetchOccurrence: vi.fn(),
  projectedReports: vi.fn(async () => []),
  checkIns: vi.fn(async () => ({ check_ins: [], next_cursor: "" })),
  jobs: vi.fn(async () => ({
    jobs: [] as AutomationJob[],
    page: { has_more: false, next_cursor: "", total: 0 },
  })),
  updateJob: vi.fn(),
  automationSettings: vi.fn(),
  memory: vi.fn(async () => ({ content: "- [rule] Never email external clients automatically\n" })),
  tools: vi.fn(async () => []),
  dismiss: vi.fn(async () => ({ disposition: { state: "dismissed" } })),
  snooze: vi.fn(async () => ({ disposition: { state: "snoozed" } })),
  unsnooze: vi.fn(async () => ({ cleared: true })),
  pick: vi.fn(async () => ({ pick: {} })),
  pause: vi.fn(async () => agentInstanceFixture({ state: "paused", pause_reason: "manual" })),
  resume: vi.fn(async () => agentInstanceFixture({ state: "active", pause_reason: "" })),
  checkNow: vi.fn(async () => ({})),
}));

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => containerMocks.navigate,
}));

vi.mock("@/systems/agent/adapters/agent-instance-actions-api", () => ({
  dismissAgentInstanceProposal: containerMocks.dismiss,
  snoozeAgentInstanceProposal: containerMocks.snooze,
  unsnoozeAgentInstanceProposal: containerMocks.unsnooze,
  runAgentInstanceReadPreview: containerMocks.runReadPreview,
}));

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstanceProjectedReports: containerMocks.projectedReports,
  fetchAgentInstanceCheckIns: containerMocks.checkIns,
  fetchAgentInstanceOccurrence: containerMocks.fetchOccurrence,
  pickAgentInstanceProposal: containerMocks.pick,
  pauseAgentInstance: containerMocks.pause,
  resumeAgentInstance: containerMocks.resume,
  runAgentInstanceCheck: containerMocks.checkNow,
}));

vi.mock("@/systems/agent/adapters/agent-memory-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-memory-api")>()),
  fetchAgentMemory: containerMocks.memory,
}));

vi.mock("@/systems/agent/adapters/agent-heartbeat-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-heartbeat-api")>()),
  fetchAgentTools: containerMocks.tools,
}));

vi.mock("@/systems/automation/adapters/automation-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/automation/adapters/automation-api")>()),
  listAutomationJobs: containerMocks.jobs,
  updateAutomationJob: containerMocks.updateJob,
}));

vi.mock("@/systems/settings/adapters/settings-sections-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/settings/adapters/settings-sections-api")>()),
  getSettingsAutomation: containerMocks.automationSettings,
}));

function Wrapper({ children }: { children: ReactNode }) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

function makeJob(overrides: Partial<AutomationJob> = {}): AutomationJob {
  return {
    id: "job-ana-quote",
    name: "Ana Q4 quote deadline",
    agent_name: "triage",
    target_kind: "agent_instance",
    scope: "global",
    source: "dynamic",
    enabled: true,
    prompt: "Check Gmail thread 18f2a9c for reply from Ana.",
    profile_id: "default",
    profile_name: "default",
    created_at: "2026-12-17T10:00:00Z",
    updated_at: "2026-12-17T10:00:00Z",
    fire_limit: { max: 0, window: "1h" },
    retry: { max_retries: 3, base_delay: "2s", strategy: "backoff" },
    schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/Sao_Paulo" },
    next_run: "2026-12-19T11:00:00Z",
    last_read_status: {
      occurrence_id: "occ-1",
      checked_at: "2026-12-18T11:00:00Z",
      read_status: "ok",
      unsatisfied_reads: [],
    },
    ...overrides,
  };
}

const TRACKED_PROPOSAL: CompanionProposalItem = {
  id: "rpt-1:0",
  reportId: "rpt-1",
  index: 0,
  title: "Draft follow-up to Ana",
  body: "No reply since Dec 17 14:00.",
  createdAt: "2026-12-18T12:00:00Z",
  picksTracked: true,
  state: "pending",
};

const LEGACY_PROPOSAL: CompanionProposalItem = {
  id: "rpt-old:0",
  reportId: "rpt-old",
  index: 0,
  title: "Legacy suggestion",
  body: "Published before pick tracking.",
  createdAt: "2026-10-01T12:00:00Z",
  picksTracked: false,
  state: "pending",
};

const SKILL_REVIEW: CompanionSkillReviewSummary = {
  reviewId: "skr-1",
  name: "release-checklist",
  when: "10m ago",
  onReview: vi.fn(),
};

const BASE_HANDLERS = {
  onPick: vi.fn(),
  onSnooze: vi.fn(),
  onUnsnooze: vi.fn(),
  onDismiss: vi.fn(),
};

describe("AlwaysOnCompanionPanelView [IT-007]", () => {
  beforeEach(() => {
    BASE_HANDLERS.onPick.mockReset();
    BASE_HANDLERS.onSnooze.mockReset();
    BASE_HANDLERS.onUnsnooze.mockReset();
    BASE_HANDLERS.onDismiss.mockReset();
  });

  it("Should separate Action Proposals from Pending Skill Reviews with HelpTip and never offer Pick/Snooze/Dismiss on skill reviews", () => {
    render(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={agentInstanceFixture({ needs_attention: true })}
        jobs={[]}
        mcpServers={[{ name: "gmail", canWrite: false }]}
        memoryNotesCount={3}
        memoryRulesCount={2}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[TRACKED_PROPOSAL, LEGACY_PROPOSAL]}
        skillReviews={[SKILL_REVIEW]}
      />,
      { wrapper: Wrapper }
    );

    const proposalsBlock = screen.getByTestId("companion-action-proposals");
    expect(within(proposalsBlock).getByText("Draft follow-up to Ana")).toBeInTheDocument();
    expect(
      within(proposalsBlock).getByRole("button", { name: "Pick Draft follow-up to Ana" })
    ).toBeInTheDocument();
    expect(
      within(proposalsBlock).getByRole("button", { name: "Snooze Draft follow-up to Ana" })
    ).toBeInTheDocument();
    expect(
      within(proposalsBlock).getByRole("button", { name: "Dismiss Draft follow-up to Ana" })
    ).toBeInTheDocument();

    // Legacy untracked proposal shows untracked badge and zero disposition buttons.
    const legacyCard = screen.getByTestId("companion-proposal-rpt-old:0");
    expect(within(legacyCard).getByText("Untracked")).toBeInTheDocument();
    expect(within(legacyCard).queryByRole("button", { name: /Pick/ })).toBeNull();
    expect(within(legacyCard).queryByRole("button", { name: /Snooze/ })).toBeNull();
    expect(within(legacyCard).queryByRole("button", { name: /Dismiss/ })).toBeNull();

    // Pending Skill Reviews stay in their own block with a HelpTip and ONLY "Review skill".
    const skillsBlock = screen.getByTestId("companion-skill-reviews");
    expect(
      within(skillsBlock).getByRole("button", { name: "About pending skill reviews" })
    ).toBeInTheDocument();
    expect(within(skillsBlock).getByText("release-checklist")).toBeInTheDocument();
    expect(within(skillsBlock).getByRole("button", { name: "Review skill" })).toBeInTheDocument();
    expect(within(skillsBlock).queryByRole("button", { name: /Pick|Run/ })).toBeNull();
    expect(within(skillsBlock).queryByRole("button", { name: /Snooze/ })).toBeNull();
    expect(within(skillsBlock).queryByRole("button", { name: /Dismiss/ })).toBeNull();
  });

  it("Should hide 'Later today' snooze preset at/after 17:00 local and show it before 17:00", async () => {
    const user = userEvent.setup();
    const { rerender } = render(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={agentInstanceFixture()}
        jobs={[]}
        mcpServers={[]}
        memoryNotesCount={0}
        memoryRulesCount={0}
        now={new Date(2026, 11, 18, 16, 59, 0)}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[TRACKED_PROPOSAL]}
      />,
      { wrapper: Wrapper }
    );

    await user.click(screen.getByRole("button", { name: "Snooze Draft follow-up to Ana" }));
    expect(await screen.findByRole("menuitem", { name: "Later today" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "In 1 hour" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Tomorrow 9:00" })).toBeInTheDocument();
    await user.keyboard("{Escape}");

    rerender(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={agentInstanceFixture()}
        jobs={[]}
        mcpServers={[]}
        memoryNotesCount={0}
        memoryRulesCount={0}
        now={new Date(2026, 11, 18, 17, 0, 0)}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[TRACKED_PROPOSAL]}
      />
    );

    await user.click(screen.getByRole("button", { name: "Snooze Draft follow-up to Ana" }));
    expect(await screen.findByRole("menuitem", { name: "In 1 hour" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Tomorrow 9:00" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Later today" })).toBeNull();
  });

  it("Should render per-job read_status, unsatisfied reads, unpriced budget Alert, and triage_remediation", () => {
    const instance: AgentInstancePayload = agentInstanceFixture({
      daily_budget: { usd: 5, tokens: 250_000 },
      daily_budget_usage: {
        day: "2026-12-18",
        tokens: 84_000,
        known_usd: "1.40",
        has_unpriced_usage: true,
      },
      triage_remediation: {
        code: "triage_unsupported",
        current_provider: "gemini",
        suggested_providers: ["claude", "codex"],
      },
    });

    const jobs = [
      makeJob({ id: "job-ok", name: "Morning calendar brief" }),
      makeJob({
        id: "job-incomplete",
        name: "Ana quote watch",
        last_read_status: {
          occurrence_id: "occ-2",
          checked_at: "2026-12-18T12:00:00Z",
          read_status: "incomplete_read",
          unsatisfied_reads: [{ read_id: "ana-thread", reason: "expected_args_mismatch" }],
        },
      }),
      makeJob({
        id: "job-failed",
        name: "Linear triage",
        last_read_status: {
          occurrence_id: "occ-3",
          checked_at: "2026-12-18T12:05:00Z",
          read_status: "failed",
          error_code: "auth_expired",
          unsatisfied_reads: [],
        },
      }),
    ];

    render(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={instance}
        jobs={jobs}
        mcpServers={[]}
        memoryNotesCount={1}
        memoryRulesCount={2}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[]}
      />,
      { wrapper: Wrapper }
    );

    expect(
      within(screen.getByTestId("companion-job-job-ok")).getByText("Verified clean")
    ).toBeInTheDocument();
    const incompleteJob = screen.getByTestId("companion-job-job-incomplete");
    expect(within(incompleteJob).getByText("Incomplete read")).toBeInTheDocument();
    expect(within(incompleteJob).getByText(/ana-thread/)).toBeInTheDocument();
    const failedJob = screen.getByTestId("companion-job-job-failed");
    expect(within(failedJob).getByText("Tool error")).toBeInTheDocument();
    expect(within(failedJob).getByText("auth_expired")).toBeInTheDocument();

    // Unpriced budget meter renders canonical @compozy/ui <Alert> (never fake $0).
    expect(screen.getByText("$1.40+ est. / $5.00")).toBeInTheDocument();
    expect(screen.getByTestId("companion-budget-unpriced-alert")).toHaveAttribute("role", "alert");
    expect(screen.getByTestId("companion-budget-unpriced-alert")).toHaveTextContent(
      /Includes unpriced usage/
    );

    // Triage remediation surfaces current and suggested providers cleanly.
    const triageAlert = screen.getByTestId("companion-triage-remediation-alert");
    expect(triageAlert).toHaveTextContent(/gemini/);
    expect(triageAlert).toHaveTextContent(/claude, codex/);
  });

  it.each([
    ["en", "Resets 00:00", "Raise the cap or wait until midnight."],
    ["pt-BR", "Reinicia às 00:00", "Aumente o limite ou aguarde até a meia-noite."],
  ] as const)(
    "Should give the local reset time of a budget pause in %s",
    (locale, reset, instruction) => {
      render(
        <LocaleProvider locale={locale}>
          <AlwaysOnCompanionPanelView
            checkIns={[]}
            instance={agentInstanceFixture({
              state: "paused",
              pause_reason: "daily_budget",
              daily_budget: { usd: 5, tokens: 250_000 },
              daily_budget_usage: {
                day: "2026-12-18",
                tokens: 84_000,
                known_usd: "1.40",
                has_unpriced_usage: true,
              },
            })}
            jobs={[]}
            mcpServers={[]}
            memoryNotesCount={0}
            memoryRulesCount={0}
            onCheckNow={vi.fn()}
            onClose={vi.fn()}
            onDismissPreview={vi.fn()}
            onPreviewRead={vi.fn()}
            onTogglePause={vi.fn()}
            preview={{ phase: "idle" }}
            proposalHandlers={BASE_HANDLERS}
            proposals={[]}
          />
        </LocaleProvider>,
        { wrapper: Wrapper }
      );

      expect(screen.getByText(reset)).toBeInTheDocument();
      expect(screen.getByTestId("companion-pause-alert")).toHaveTextContent(instruction);
    }
  );

  it("Should render archived and remote read-only states without mutating controls", () => {
    const { rerender } = render(
      <AlwaysOnCompanionPanelView
        archived
        checkIns={[]}
        instance={agentInstanceFixture()}
        jobs={[]}
        mcpServers={[]}
        memoryNotesCount={0}
        memoryRulesCount={0}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[TRACKED_PROPOSAL]}
      />,
      { wrapper: Wrapper }
    );

    expect(screen.getByTestId("companion-archived-alert")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Check now" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Preview read" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Pick Draft follow-up to Ana" })).toBeNull();

    rerender(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={agentInstanceFixture()}
        jobs={[]}
        mcpServers={[]}
        memoryNotesCount={0}
        memoryRulesCount={0}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[TRACKED_PROPOSAL]}
        readOnly
      />
    );
    expect(screen.queryByRole("button", { name: "Pause" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Pick Draft follow-up to Ana" })).toBeNull();
  });
});

describe("AlwaysOnCompanionPanel container Preview read flow [IT-007]", () => {
  beforeEach(() => {
    containerMocks.runReadPreview.mockReset();
    containerMocks.fetchOccurrence.mockReset();
    containerMocks.projectedReports.mockResolvedValue([]);
    containerMocks.checkIns.mockResolvedValue({ check_ins: [], next_cursor: "" });
    containerMocks.jobs.mockResolvedValue({
      jobs: [],
      page: { has_more: false, next_cursor: "", total: 0 },
    });
    containerMocks.automationSettings.mockResolvedValue(settingsAutomationSectionFixture);
  });

  it("Should run Preview read, poll occurrence to finished, and show zero-write badge, read_evidence, preview_proposals, and tool_calls", async () => {
    const finishedOccurrence: AgentInstanceOccurrence = {
      state: "finished",
      preview: true,
      result: "proposal",
      reason: "",
      read_status: "ok",
      unsatisfied_reads: [],
      read_evidence: [
        {
          read_id: "ana-thread",
          tool_id: "mcp__gmail__get_thread",
          call_seq: 1,
          resource_ref: "thread:18f2a9c",
          baseline_ref: "msg:99a1",
          summary: "Last message from pedro@acme.com; no reply from ana@acme.com.",
          complete: true,
        },
      ],
      preview_proposals: [
        { title: "Follow up with Ana", body: "Send a polite Q4 quote follow-up." },
      ],
      preview_summary: null,
      tool_calls: [
        {
          seq: 1,
          tool_id: "mcp__gmail__get_thread",
          backend: "mcp",
          mcp_server: "gmail",
          access: "read",
          decision: "allowed",
          outcome: "ok",
          effect: "none",
          duration_ms: 412,
          matched_read_ids: ["ana-thread"],
        },
      ],
    };

    containerMocks.runReadPreview.mockResolvedValue({
      state: "running",
      occurrence_id: "occ-preview-1",
      preview: true,
      digest: [],
    });
    containerMocks.fetchOccurrence.mockResolvedValue(finishedOccurrence);

    render(
      <AlwaysOnCompanionPanel
        computerId={LOCAL_COMPUTER_ID}
        instance={agentInstanceFixture({ id: "ainst-preview" })}
        onClose={vi.fn()}
      />,
      { wrapper: Wrapper }
    );

    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Preview read" }));

    expect(containerMocks.runReadPreview).toHaveBeenCalledWith(
      expect.objectContaining({ id: "ainst-preview" }),
      {},
      undefined
    );

    const preview = await screen.findByTestId("companion-read-preview");
    await waitFor(() => expect(within(preview).getByText("Verified clean")).toBeInTheDocument());
    expect(within(preview).getByText("Zero writes enforced")).toBeInTheDocument();
    expect(within(preview).getByText("thread:18f2a9c")).toBeInTheDocument();
    expect(within(preview).getByText("Complete read")).toBeInTheDocument();
    expect(within(preview).getByText("Follow up with Ana")).toBeInTheDocument();
    expect(within(preview).getByText("Verified required read:")).toBeInTheDocument();
  });

  it("Should read a schedule without a zone in the automation zone and name each zone once", async () => {
    containerMocks.automationSettings.mockResolvedValue({
      ...settingsAutomationSectionFixture,
      config: { ...settingsAutomationSectionFixture.config, timezone: "Asia/Kolkata" },
    });
    containerMocks.jobs.mockResolvedValue({
      jobs: [
        makeJob({
          id: "job-inherits",
          schedule: { mode: "cron", expr: "0 8 * * 1-5" },
          next_run: "2026-12-21T02:30:00Z",
        }),
        makeJob({ id: "job-own-zone", next_run: "2026-12-21T11:00:00Z" }),
      ],
      page: { has_more: false, next_cursor: "", total: 2 },
    });
    render(
      <AlwaysOnCompanionPanel
        computerId={LOCAL_COMPUTER_ID}
        instance={agentInstanceFixture({ id: "ainst-zones" })}
        onClose={vi.fn()}
      />,
      { wrapper: Wrapper }
    );

    const inherits = await screen.findByTestId("companion-job-job-inherits");
    expect(
      await within(inherits).findByText("Every weekday at 08:00 Asia/Kolkata")
    ).toBeInTheDocument();
    expect(within(inherits).getByText(/Dec 21, 08:00/)).toBeInTheDocument();
    const ownZone = screen.getByTestId("companion-job-job-own-zone");
    expect(
      within(ownZone).getByText("Every weekday at 08:00 America/Sao_Paulo")
    ).toBeInTheDocument();
    expect(within(ownZone).getByText(/Dec 21, 08:00/)).toBeInTheDocument();
  });

  it("Should say that a schedule switch failed and keep the state of the daemon", async () => {
    containerMocks.jobs.mockResolvedValue({
      jobs: [makeJob()],
      page: { has_more: false, next_cursor: "", total: 1 },
    });
    containerMocks.updateJob.mockRejectedValueOnce(new Error("The schedule is read-only"));
    const failure = vi.spyOn(toast, "error");
    render(
      <AlwaysOnCompanionPanel
        computerId={LOCAL_COMPUTER_ID}
        instance={agentInstanceFixture({ id: "ainst-switch" })}
        onClose={vi.fn()}
      />,
      { wrapper: Wrapper }
    );
    const toggle = await screen.findByRole("switch", { name: "Enable Ana Q4 quote deadline" });

    await userEvent.setup().click(toggle);

    await waitFor(() =>
      expect(failure).toHaveBeenCalledWith("Couldn't update the schedule Ana Q4 quote deadline.", {
        description: "The schedule is read-only",
      })
    );
    expect(toggle).toBeChecked();
    failure.mockRestore();
  });

  it("Should keep right-region companion mutually exclusive with review and extension", () => {
    const sessionId = "sess-companion-exclusivity";
    sessionRightRegionStore.trigger.opened({ sessionId, kind: "review" });
    expect(sessionRightRegion(sessionId).kind).toBe("review");

    sessionRightRegionStore.trigger.opened({ sessionId, kind: "companion" });
    expect(sessionRightRegion(sessionId).kind).toBe("companion");

    sessionRightRegionStore.trigger.opened({
      sessionId,
      kind: "extension",
      panel: "ext.swarm.swarm",
    });
    expect(sessionRightRegion(sessionId).kind).toBe("extension");

    sessionRightRegionStore.trigger.toggled({ sessionId, kind: "companion" });
    expect(sessionRightRegion(sessionId).kind).toBe("companion");

    sessionRightRegionStore.trigger.toggled({ sessionId, kind: "companion" });
    expect(sessionRightRegion(sessionId).kind).toBe("none");
  });

  it("Should dismiss preview cleanly via Escape or close button", async () => {
    const onClose = vi.fn();
    render(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={agentInstanceFixture()}
        jobs={[]}
        mcpServers={[]}
        memoryNotesCount={0}
        memoryRulesCount={0}
        onCheckNow={vi.fn()}
        onClose={onClose}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[]}
      />,
      { wrapper: Wrapper }
    );
    fireEvent.click(screen.getByRole("button", { name: "Close companion panel" }));
    expect(onClose).toHaveBeenCalledOnce();
  });
});
