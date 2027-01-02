// Invariant [IT-007]: Always-on Companion Panel separates Action Proposals from Pending Skill
// Reviews (with HelpTip; skill reviews never offer Pick/Snooze/Dismiss), hides "Later today"
// snooze at/after 17:00 local, preserves legacy untracked proposals without broken disposition
// buttons, surfaces truthful per-job read status, unpriced budget Alert, triage remediation,
// live zero-write Preview read polling, archived/remote read-only states, Escape composer focus
// return, and narrow <900px drawer collapse.
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { toast, TooltipProvider, UIProvider } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import type {
  AgentInstanceOccurrence,
  AgentInstancePayload,
  AgentInstanceReport,
} from "@/systems/agent";
import { agentInstanceFixture } from "@/systems/agent/mocks";
import type { AutomationJob } from "@/systems/automation";
import { sessionRightRegion, sessionRightRegionStore } from "@/systems/session-panels/right-region";
import { settingsAutomationSectionFixture } from "@/systems/settings/mocks";
import { personAtScreen } from "@/test/person-at-screen";

import { agentMoveNotice, agentMoveRow } from "../../../lib/agent-move-copy";
import {
  AGENT_MOVE_DONE,
  AGENT_MOVE_NAME,
  AGENT_MOVE_NO_ANSWER,
} from "../../../mocks/agent-move-fixtures";
import { companionPanelFixture, companionPanelState } from "../../../mocks/companion-panel";
import * as budgetApi from "../../../adapters/companion-budget-api";
import { useCompanionBudget } from "../../../hooks/use-companion-budget";
import { companionBudgetFixture } from "../../../mocks/companion-budget";
import { CompanionBudgetSection } from "../companion/always-on-companion-budget";
import {
  companionStateBadge,
  extractCompanionBudget,
} from "../companion/always-on-companion-types";
import { UncertainActionDock, UncertainActionRow } from "../../uncertain-action-row";
import { companionUncertainFixture, uncertainMail } from "../../../mocks/companion-uncertain";
import { CompanionFollowUpsSection } from "../companion/always-on-companion-follow-ups";
import { FollowUpRow } from "../companion/follow-up-row";
import {
  companionFollowUpsFixture,
  companionWaitsFixture,
} from "../../../mocks/companion-follow-ups";
import {
  followUpDate,
  partitionFollowUps,
  type CompanionFollowUps,
} from "../../../lib/companion-follow-ups";
import { companionNeedsFixture } from "../../../mocks/companion-needs";
import {
  companionTodayFixture,
  dayCardFixture,
  incompleteDayCardFixture,
  noticesDayCardFixture,
  quietDayCardFixture,
} from "../../../mocks/companion-day-card";
import { useCompanionToday } from "../../../hooks/use-companion-today";
import { presentDayCard } from "../../../lib/day-card";
import { reportClock } from "../../../lib/session-away";
import { CompanionTodaySection } from "../companion/companion-today";
import { CompanionNeedsYouSection } from "../companion/always-on-companion-needs-you";
import { extractCompanionProposals } from "../companion/always-on-companion-types";
import * as decisionTransport from "@/systems/agent/adapters/agent-decision-api";
import { agentInstanceProjectedReportsOptions } from "@/systems/agent";
import type { SessionTranscriptData } from "../../../lib/session-transcript-query";
import { sessionTranscriptOptions } from "../../../lib/query-options";
import { useCompanionActivity } from "../../../hooks/use-companion-activity";
import {
  requestDeliveries,
  withRequestQuotes,
  reviewInProgress,
} from "../../../lib/companion-activity";
import {
  commandDecisionFixture,
  companionActivityFixture,
} from "../../../mocks/companion-activity";
import { CompanionActivitySection } from "../companion/always-on-companion-sections";
import { AlwaysOnCompanionPanel } from "../companion/always-on-companion-panel";
import { AlwaysOnCompanionPanelView } from "../companion/always-on-companion-panel-view";
import type {
  CompanionProposalItem,
  CompanionSkillReviewSummary,
} from "../companion/always-on-companion-types";

const containerMocks = vi.hoisted(() => ({
  sections: vi.fn(),
  navigate: vi.fn(),
  runReadPreview: vi.fn(),
  fetchOccurrence: vi.fn(),
  projectedReports: vi.fn(async (): Promise<AgentInstanceReport[]> => []),
  checkIns: vi.fn(async () => ({ check_ins: [], next_cursor: "" })),
  jobs: vi.fn(async () => ({
    jobs: [] as AutomationJob[],
    page: { has_more: false, next_cursor: "", total: 0 },
  })),
  updateJob: vi.fn(),
  automationSettings: vi.fn(),
  dayCards: vi.fn(),
  noticeSeen: vi.fn(async () => "sent" as const),
  proposalKinds: vi.fn(),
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

// The preview tests exercise the panel with its original adapters. Each new source owns its HTTP suite.
vi.mock("../../../hooks/use-companion-sections", () => ({
  useCompanionSections: (scope: unknown) => {
    containerMocks.sections(scope);
    return {
      needs: {
        held: [],
        heldKinds: [],
        suspicious: [],
        loading: false,
        pendingCount: 0,
        onRetry: vi.fn(),
      },
    };
  },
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

vi.mock("@/systems/agent/adapters/agent-day-card-api", () => ({
  fetchAgentDayCards: containerMocks.dayCards,
}));

vi.mock("@/systems/session/adapters/session-notice-seen-api", () => ({
  markSessionNoticeSeen: containerMocks.noticeSeen,
}));
vi.mock("@/systems/agent/adapters/agent-check-in-controls", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-check-in-controls")>()),
  fetchProposalKinds: containerMocks.proposalKinds,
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

  // Invariant: the panel shows the open team of the agent and why it stands still; no team, no row.
  it("Should show the team with its count and open the Swarm panel", async () => {
    const onOpenTeam = vi.fn();
    const { rerender } = render(
      <AlwaysOnCompanionPanelView {...companionPanelState("team")} onOpenTeam={onOpenTeam} />,
      { wrapper: Wrapper }
    );
    const team = screen.getByTestId("companion-team");
    expect(team).toHaveTextContent("Team: 3 of 4 working");
    await userEvent.click(within(team).getByRole("button", { name: "Open team" }));
    expect(onOpenTeam).toHaveBeenCalledOnce();

    rerender(<AlwaysOnCompanionPanelView {...companionPanelState("team-limit")} />);
    expect(screen.getByTestId("companion-team")).toHaveTextContent(
      "Paused. This agent reached its daily limit."
    );

    rerender(<AlwaysOnCompanionPanelView {...companionPanelState("empty")} />);
    expect(screen.queryByTestId("companion-team")).not.toBeInTheDocument();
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
      makeJob({ id: "job-new", delivery_mode: "act", name: "Plan the release" }),
      makeJob({
        id: "job-act",
        delivery_mode: "act",
        name: "Report retry results",
        last_run: { id: "run-1", status: "completed" },
      }),
      makeJob({
        id: "job-error",
        delivery_mode: "act",
        name: "Update release notes",
        last_run: { id: "run-2", status: "failed" },
      }),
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
    const completed = within(screen.getByTestId("companion-job-job-act"));
    expect(completed.getByText("Last run completed")).toBeVisible();
    expect(completed.queryByText("Verified clean")).not.toBeInTheDocument();
    expect(screen.getByTestId("companion-job-job-new")).toHaveTextContent("No runs yet");
    expect(screen.getByTestId("companion-job-job-error")).toHaveTextContent("Last run failed");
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

describe("Companion of an agent that a move holds [UT-043]", () => {
  it.each([
    { move: AGENT_MOVE_DONE, badge: "Moved", title: "Assistant moved to devbox", help: false },
    { move: AGENT_MOVE_NO_ANSWER, badge: "Stopped", title: "Assistant is stopped", help: true },
  ])("Should read $badge, say where the agent is and start no work", ({ move, ...expected }) => {
    const row = agentMoveRow(move, AGENT_MOVE_NAME, "en");
    render(
      <AlwaysOnCompanionPanelView
        checkIns={[]}
        instance={agentInstanceFixture({ state: "paused", pause_reason: "moving" })}
        jobs={[]}
        mcpServers={[]}
        memoryNotesCount={0}
        memoryRulesCount={0}
        moveNotice={row && agentMoveNotice(row, AGENT_MOVE_NAME, "en")}
        onCheckNow={vi.fn()}
        onClose={vi.fn()}
        onDismissPreview={vi.fn()}
        onPreviewRead={vi.fn()}
        onTogglePause={vi.fn()}
        preview={{ phase: "idle" }}
        proposalHandlers={BASE_HANDLERS}
        proposals={[TRACKED_PROPOSAL]}
        readOnly
      />,
      { wrapper: Wrapper }
    );
    expect(screen.getByText(expected.badge)).toBeInTheDocument();
    expect(screen.getByTestId("companion-move-alert")).toHaveTextContent(expected.title);
    expect(screen.queryByRole("button", { name: "About the stop" }) !== null).toBe(expected.help);
    for (const name of ["Check now", "Resume", "Pick Draft follow-up to Ana"]) {
      expect(screen.queryByRole("button", { name })).toBeNull();
    }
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

describe("Companion panel composition [UT-024]", () => {
  it("Should keep one row per decision in priority order and exclude held kinds from the count", () => {
    render(<AlwaysOnCompanionPanelView {...companionPanelFixture} />, { wrapper: Wrapper });
    const needs = screen.getByRole("region", { name: "Needs you" });
    const groups = [
      "uncertain-action-row",
      "companion-held-actions",
      "companion-follow-up-overdue",
      "companion-action-proposals",
      "companion-suspicious",
      "companion-skill-reviews",
      "companion-held-kinds",
    ].map(id => within(needs).getByTestId(id));
    expect(within(needs).getByText("6")).toBeVisible();
    expect(screen.getAllByTestId("companion-follow-up-overdue")).toHaveLength(1);
    const ordered = [
      ...groups,
      screen.getByTestId("companion-today"),
      screen.getByTestId("companion-follow-ups"),
      screen.getByRole("region", { name: "Schedules and watches" }),
    ];
    for (const [index, row] of ordered.entries()) {
      const next = ordered[index + 1];
      if (next)
        expect(row.compareDocumentPosition(next) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    }
  });

  it("Should count pending rows beyond the visible group and omit untracked proposals", () => {
    const panel = companionPanelState("many");
    render(
      <AlwaysOnCompanionPanelView {...panel} proposals={[...panel.proposals, LEGACY_PROPOSAL]} />,
      { wrapper: Wrapper }
    );
    const needs = screen.getByRole("region", { name: "Needs you" });
    expect(within(needs).getByText("9")).toBeVisible();
    expect(within(needs).getByText("Draft the release notes")).toBeVisible();
    expect(within(needs).queryByText("Review the open issues")).toBeNull();
  });

  it("Should keep independent decisions visible if reports fail", () => {
    render(<AlwaysOnCompanionPanelView {...companionPanelState("partial")} />, {
      wrapper: Wrapper,
    });
    expect(screen.getByTestId("companion-needs-error")).toBeVisible();
    expect(screen.getByTestId("uncertain-action-row")).toBeVisible();
    expect(screen.getByTestId("companion-follow-up-overdue")).toBeVisible();
    expect(screen.queryByText(/All clear/)).toBeNull();
  });

  it("Should show all clear only after reports load", () => {
    const view = render(<AlwaysOnCompanionPanelView {...companionPanelState("loading")} />, {
      wrapper: Wrapper,
    });
    expect(screen.getByTestId("companion-needs-loading")).toBeVisible();
    expect(screen.queryByText(/All clear/)).toBeNull();
    view.rerender(<AlwaysOnCompanionPanelView {...companionPanelState("empty")} />);
    expect(screen.queryByTestId("companion-needs-loading")).toBeNull();
    expect(screen.getByText(/All clear/)).toBeVisible();
  });

  it("Should retry failed reports and count a repeated proposal once", async () => {
    const user = userEvent.setup();
    const report: AgentInstanceReport = {
      id: TRACKED_PROPOSAL.reportId,
      created_at: TRACKED_PROPOSAL.createdAt,
      kind: "proposal",
      state: "delivered",
      picks_tracked: true,
      proposals: [{ title: TRACKED_PROPOSAL.title, body: TRACKED_PROPOSAL.body }],
    };
    containerMocks.automationSettings.mockResolvedValue(settingsAutomationSectionFixture);
    containerMocks.projectedReports
      .mockRejectedValueOnce(new Error("offline"))
      .mockResolvedValueOnce([report, report]);
    render(
      <AlwaysOnCompanionPanel
        instance={agentInstanceFixture()}
        computerId={LOCAL_COMPUTER_ID}
        onClose={vi.fn()}
      />,
      { wrapper: Wrapper }
    );
    const error = await screen.findByTestId("companion-needs-error");
    await user.click(within(error).getByRole("button", { name: "Retry" }));
    const needs = screen.getByRole("region", { name: "Needs you" });
    expect(await within(needs).findByText(TRACKED_PROPOSAL.title)).toBeVisible();
    expect(within(needs).getByText("1")).toBeVisible();
    expect(screen.queryByTestId("companion-needs-error")).toBeNull();
  });

  it("Should pass a read-only scope to every source when an instance is archived", () => {
    const instance = agentInstanceFixture();
    containerMocks.automationSettings.mockResolvedValue(settingsAutomationSectionFixture);
    render(
      <AlwaysOnCompanionPanel
        archived
        instance={instance}
        computerId={LOCAL_COMPUTER_ID}
        onClose={vi.fn()}
      />,
      { wrapper: Wrapper }
    );
    expect(containerMocks.sections).toHaveBeenLastCalledWith(
      expect.objectContaining({
        archived: true,
        readOnly: true,
        computerId: LOCAL_COMPUTER_ID,
        instance,
      })
    );
    expect(screen.queryByRole("button", { name: "Check now" })).toBeNull();
  });
});

function CompanionBudgetHarness({
  instance,
  readOnly = false,
  archived = false,
}: {
  instance: AgentInstancePayload;
  readOnly?: boolean;
  archived?: boolean;
}) {
  const monthlyBudget = useCompanionBudget({
    instance,
    computerId: LOCAL_COMPUTER_ID,
    readOnly,
    archived,
  });
  return (
    <CompanionBudgetSection
      budget={extractCompanionBudget(instance)}
      budgetAlertShownInHeader={false}
      canOpenSettings={false}
      monthlyBudget={monthlyBudget}
      readOnly={readOnly || archived}
    />
  );
}

describe("Companion budget", () => {
  const month = companionBudgetFixture.local;
  const capped = agentInstanceFixture({
    daily_budget: { usd: 5, tokens: 0 },
    daily_budget_usage: {
      day: "2026-12-18",
      tokens: 300,
      known_usd: "1.00",
      has_unpriced_usage: false,
    },
    monthly_budget: month,
  });
  const shared = { ...month, usd: 0, tokens: month.used_tokens, paused: true };
  const held = { ...capped, profile_name: "sales", global_monthly_budget: shared };

  it("Should show daily and monthly usage without pausing for missing prices", () => {
    render(<CompanionBudgetHarness instance={capped} />, { wrapper: Wrapper });
    expect(screen.getByText("Today")).toBeInTheDocument();
    expect(screen.getByText("This month")).toBeInTheDocument();
    expect(screen.getAllByRole("progressbar")).toHaveLength(2);
    expect(screen.getByRole("progressbar", { name: /Daily budget/ })).toHaveAttribute(
      "aria-valuenow",
      "20"
    );
    expect(screen.getByRole("progressbar", { name: /Monthly budget/ })).toHaveAttribute(
      "aria-valuenow",
      "82"
    );
    expect(screen.getByText("at least $12.40 / $15.00")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Resume/ })).not.toBeInTheDocument();
  });

  it("Should use the server hold at the monthly limit and preserve a manual pause", () => {
    const instance = {
      ...capped,
      monthly_budget: { ...month, has_unpriced_usage: false, used_usd: month.usd, paused: true },
    };
    for (const paused of [instance, held]) {
      expect(companionStateBadge(paused, 0, false, "en")).toEqual({
        label: "Budget paused",
        tone: "warning",
        avatarState: "paused",
      });
    }
    expect(
      companionStateBadge({ ...instance, state: "paused", pause_reason: "manual" }, 0, false, "en")
        .tone
    ).toBe("neutral");
    expect(
      companionStateBadge({ ...held, monthly_budget: { ...month, resumed: true } }, 0, false, "en")
        .avatarState
    ).not.toBe("paused");
    const { rerender } = render(<CompanionBudgetHarness instance={instance} />, {
      wrapper: Wrapper,
    });
    expect(screen.getByRole("progressbar", { name: /Monthly budget/ })).toHaveAttribute(
      "aria-valuenow",
      "100"
    );
    expect(screen.getByRole("button", { name: "Resume" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Resume all" })).not.toBeInTheDocument();
    rerender(
      <CompanionBudgetHarness instance={{ ...instance, state: "paused", pause_reason: "manual" }} />
    );
    expect(screen.queryByRole("button", { name: "Resume" })).not.toBeInTheDocument();
  });

  it("Should hide a month without limits and retain an existing hold after rollover", async () => {
    containerMocks.resume.mockClear();
    const instance = {
      ...capped,
      monthly_budget: {
        ...month,
        month: "2027-01",
        usd: 0,
        used_usd: 0,
        used_tokens: 0,
        paused: true,
      },
    };
    render(<CompanionBudgetHarness instance={instance} />, { wrapper: Wrapper });
    expect(screen.getAllByRole("progressbar")).toHaveLength(1);
    expect(screen.queryByText("This month")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Resume" }));
    await waitFor(() =>
      expect(containerMocks.resume).toHaveBeenCalledWith(instance, LOCAL_COMPUTER_ID)
    );
  });

  it("Should resume the shared token limit for the current profile without resuming individual agents", async () => {
    containerMocks.resume.mockClear();
    const resume = vi
      .spyOn(budgetApi, "resumeGlobalMonthlyBudget")
      .mockResolvedValue({ ...shared, paused: false, resumed: true });
    try {
      render(<CompanionBudgetHarness instance={held} />, { wrapper: Wrapper });
      expect(screen.getAllByRole("progressbar")).toHaveLength(2);
      expect(screen.getByRole("progressbar", { name: /All agents/ })).toHaveAttribute(
        "aria-valuenow",
        "100"
      );
      expect(screen.getByRole("button", { name: "Resume" })).toBeEnabled();
      fireEvent.click(screen.getByRole("button", { name: "Resume all" }));
      await waitFor(() =>
        expect(resume.mock.calls[0]?.[0]).toEqual({
          computerId: LOCAL_COMPUTER_ID,
          profile: "sales",
        })
      );
      expect(containerMocks.resume).not.toHaveBeenCalled();
    } finally {
      resume.mockRestore();
    }
  });

  it("Should retain the individual exception when shared resume fails", async () => {
    const resume = vi
      .spyOn(budgetApi, "resumeGlobalMonthlyBudget")
      .mockRejectedValue(new Error("offline"));
    try {
      render(
        <LocaleProvider locale="pt-BR">
          <CompanionBudgetHarness
            instance={{ ...held, monthly_budget: { ...month, resumed: true } }}
          />
        </LocaleProvider>,
        { wrapper: Wrapper }
      );
      expect(screen.getByText("Este mês")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Retomar" })).not.toBeInTheDocument();
      fireEvent.click(screen.getByRole("button", { name: "Retomar todos" }));
      expect(await screen.findByRole("alert")).toHaveTextContent(
        "Não foi possível retomar o trabalho."
      );
      expect(screen.getByRole("button", { name: "Retomar todos" })).toBeEnabled();
    } finally {
      resume.mockRestore();
    }
  });

  it.each([
    { readOnly: true, archived: false },
    { readOnly: false, archived: true },
  ])("Should keep shared usage visible without resume controls for %o", scope => {
    render(<CompanionBudgetHarness instance={held} {...scope} />, { wrapper: Wrapper });
    expect(screen.getByText("All agents")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Resume/ })).not.toBeInTheDocument();
  });
});

describe("Uncertain operations in the companion and the dock [UT-024]", () => {
  it.each([
    { surface: "the panel", Component: UncertainActionRow },
    { surface: "the dock", Component: UncertainActionDock },
  ])("Should offer both answers without sending the action again in $surface", ({ Component }) => {
    const resolve = vi.fn();
    const model = { ...companionUncertainFixture, onResolve: resolve };
    const { rerender } = render(<Component item={uncertainMail} model={model} />, {
      wrapper: Wrapper,
    });
    expect(screen.getByText("Was this sent?")).toBeVisible();
    expect(screen.getByText(uncertainMail.target)).toBeVisible();
    expect(screen.getByText(uncertainMail.content)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "It was sent" }));
    expect(resolve).toHaveBeenCalledWith(uncertainMail, true);
    rerender(<Component item={uncertainMail} model={{ ...model, busyId: uncertainMail.id }} />);
    expect(screen.getByRole("button", { name: "It was not sent" })).toBeDisabled();
    rerender(<Component item={uncertainMail} model={{ ...model, failureId: uncertainMail.id }} />);
    expect(screen.getByRole("status")).toHaveTextContent("Could not save your answer");
    fireEvent.click(screen.getByRole("button", { name: "It was not sent" }));
    expect(resolve).toHaveBeenLastCalledWith(uncertainMail, false);
  });

  it("Should retain the facts but hide both answers for a read-only operator", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <UncertainActionRow
          item={uncertainMail}
          model={{ ...companionUncertainFixture, onResolve: undefined }}
        />
      </LocaleProvider>,
      { wrapper: Wrapper }
    );
    expect(screen.getByText("Isto foi enviado?")).toBeVisible();
    expect(screen.getByText(uncertainMail.target)).toBeVisible();
    expect(screen.queryAllByRole("button")).toHaveLength(0);
  });
});

describe("Companion day card [UT-031]", () => {
  it("Should count the new items, lead with them and fold the finished ones", async () => {
    const user = userEvent.setup();
    render(<CompanionTodaySection today={companionTodayFixture} />, { wrapper: Wrapper });
    const today = within(screen.getByRole("region", { name: "Today" }));
    expect(today.getByText("1 new")).toBeVisible();
    expect(today.getAllByRole("heading").map(heading => heading.textContent)).toEqual([
      "Inbox and calendar",
      "Morning brief",
    ]);
    const inbox = within(today.getByRole("region", { name: "Inbox and calendar" }));
    expect(inbox.getAllByRole("listitem").map(item => item.textContent?.trim())).toEqual([
      "Lucas moved the roadmap call to 16:30 and asks you to confirm New",
      "Two support threads from Northwind have no answer since Friday",
    ]);
    expect(today.getByRole("link", { name: /purchase order 1182/ })).toHaveAttribute(
      "href",
      "https://example.com/orders/1182"
    );
    expect(today.queryByText("Confirm the room for Wednesday")).toBeNull();
    await user.click(today.getByRole("button", { name: "2 done" }));
    expect(today.getByText("Confirm the room for Wednesday")).toBeVisible();
    expect(today.getByText(`Checked at ${reportClock(dayCardFixture.checked_at)}`)).toBeVisible();
  });

  it("Should keep the items of a schedule that missed a source and mark only that schedule", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <UIProvider reducedMotion="never" skipAnimations>
          <CompanionTodaySection
            today={{ ...companionTodayFixture, card: incompleteDayCardFixture }}
          />
        </UIProvider>
      </LocaleProvider>
    );
    const warning = "A última verificação ficou incompleta. Isto é da última verificação completa.";
    expect(screen.getAllByText(warning)).toHaveLength(1);
    const inbox = within(screen.getByRole("region", { name: "Inbox and calendar" }));
    expect(inbox.getByText(warning)).toBeVisible();
    expect(inbox.getAllByRole("listitem")).toHaveLength(2);
  });

  it.each([
    ["day-unread", "No check was complete yet today."],
    ["day-quiet", "Nothing to report so far."],
    ["empty", "No card yet today. The first scheduled briefing opens it."],
  ])("Should say what the day has without items: %s", (state, text) => {
    render(<AlwaysOnCompanionPanelView {...companionPanelState(state)} />, { wrapper: Wrapper });
    const today = within(screen.getByTestId("companion-today"));
    expect(today.getByText(text)).toBeVisible();
    expect(today.queryByText("No items matched for this briefing.")).toBeNull();
    expect(today.queryByText(/ new$/)).toBeNull();
  });

  it("Should say that nothing is open after a day that had items", () => {
    const card = { ...quietDayCardFixture, revision: 2 };
    render(<CompanionTodaySection today={{ ...companionTodayFixture, card }} />, {
      wrapper: Wrapper,
    });
    expect(screen.getByText("Nothing is open at the moment.")).toBeVisible();
    expect(screen.queryByText("No items matched for this briefing.")).toBeNull();
    expect(screen.queryByText("Nothing to report so far.")).toBeNull();
  });

  it("Should offer another try after a failed read and keep a card that it has", async () => {
    const onRetry = vi.fn();
    const view = render(
      <CompanionTodaySection
        today={{ ...companionTodayFixture, card: null, failed: true, onRetry }}
      />,
      { wrapper: Wrapper }
    );
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
    expect(screen.queryByText(/No card yet/)).toBeNull();
    view.rerender(<CompanionTodaySection today={{ ...companionTodayFixture, failed: true }} />);
    expect(screen.getByRole("alert")).toBeVisible();
    expect(screen.getByText("Inbox and calendar")).toBeVisible();
  });

  it("Should read the day in the zone of the computer and never show an earlier day as today", () => {
    const lastMinute = Date.parse("2026-12-29T02:59:00Z");
    expect(presentDayCard({ day_cards: [dayCardFixture] }, lastMinute)).toBe(dayCardFixture);
    expect(presentDayCard({ day_cards: [dayCardFixture] }, lastMinute + 60_000)).toBeNull();
    const noon = new Date(2026, 11, 28, 12).getTime();
    const local = { ...dayCardFixture, time_zone: "Local" };
    expect(presentDayCard({ day_cards: [local] }, noon)).toBe(local);
  });

  it("Should show the day that the computer gives, also after a change of the time zone", async () => {
    vi.useFakeTimers({ now: new Date("2026-12-28T20:40:00Z") });
    try {
      const earlier = { ...dayCardFixture, time_zone: "Asia/Tokyo" };
      const next = { ...dayCardFixture, day: "2026-12-29", anchor_report_id: "arpt-day-2" };
      containerMocks.proposalKinds.mockResolvedValue({ kinds: [] });
      containerMocks.dayCards.mockResolvedValue({ today: "2026-12-28", day_cards: [earlier] });
      const instance = agentInstanceFixture();
      const scope = { instance, computerId: LOCAL_COMPUTER_ID, readOnly: false, archived: false };
      const { result } = renderHook(() => useCompanionToday(scope), { wrapper: Wrapper });
      await act(() => vi.advanceTimersByTimeAsync(100));
      // In Tokyo it is already December 29, but the agent now has its own zone.
      expect(result.current?.card).toEqual(earlier);

      // The day of the computer ends at 20:45 here, and nothing else tells this window.
      containerMocks.dayCards.mockResolvedValue({ today: "2026-12-29", day_cards: [earlier] });
      await act(() => vi.advanceTimersByTimeAsync(5 * 60_000 + 1_000));
      expect(result.current?.card).toBeNull();

      containerMocks.dayCards.mockResolvedValue({
        today: "2026-12-29",
        day_cards: [next, earlier],
      });
      await act(() => vi.advanceTimersByTimeAsync(15 * 60_000));
      expect(result.current?.card).toEqual(next);
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should stop the phone alert of the card when the person sees it in the panel", async () => {
    vi.useFakeTimers({ toFake: ["Date"], now: new Date(dayCardFixture.updated_at) });
    const person = personAtScreen();
    try {
      containerMocks.dayCards.mockResolvedValue({ day_cards: [dayCardFixture] });
      containerMocks.proposalKinds.mockResolvedValue({ kinds: [] });
      const instance = agentInstanceFixture();
      const scope = { instance, computerId: LOCAL_COMPUTER_ID, readOnly: false, archived: false };
      function Today() {
        const today = useCompanionToday(scope);
        return today ? <CompanionTodaySection today={today} /> : null;
      }
      render(<Today />, { wrapper: Wrapper });
      const shown = await screen.findByRole("region", { name: "Inbox and calendar" });
      person.show(shown);
      expect(containerMocks.noticeSeen).not.toHaveBeenCalled();
      person.input(shown, new MouseEvent("pointerdown", { bubbles: true }));
      expect(containerMocks.noticeSeen).toHaveBeenCalledExactlyOnceWith({
        workspaceId: instance.workspace_id,
        sessionId: instance.main_session_id,
        noticeId: "card:arpt-day-1:2",
        computerId: LOCAL_COMPUTER_ID,
      });
    } finally {
      person.leave();
      vi.useRealTimers();
    }
  });

  it("Should leave the block out for a computer that has no day cards", async () => {
    containerMocks.dayCards.mockResolvedValue(null);
    containerMocks.proposalKinds.mockResolvedValue({
      kinds: [],
      notices_today: 1,
      notices_per_day: 6,
    });
    const instance = agentInstanceFixture();
    const { result } = renderHook(
      () =>
        useCompanionToday({
          instance,
          computerId: LOCAL_COMPUTER_ID,
          readOnly: false,
          archived: false,
        }),
      { wrapper: Wrapper }
    );
    expect(result.current?.loading).toBe(true);
    await waitFor(() => expect(result.current).toBeUndefined());
  });

  it("Should show the notices above the limit on a day without a report", async () => {
    const onChangeLimit = vi.fn();
    const noon = Date.parse("2026-12-28T15:00:00Z");
    const card = presentDayCard({ day_cards: [noticesDayCardFixture] }, noon);
    expect(card).toBe(noticesDayCardFixture);
    render(
      <CompanionTodaySection
        today={{ ...companionTodayFixture, card, notices: { used: 6, limit: 6, onChangeLimit } }}
      />,
      { wrapper: Wrapper }
    );
    const notices = within(screen.getByRole("region", { name: "Notices without an alert" }));
    expect(notices.getByRole("heading")).toHaveTextContent("Notices without an alert");
    expect(notices.getAllByRole("listitem").map(item => item.textContent?.trim())).toEqual([
      "The staging build is ready",
      "Bruno answered the checkout thread",
    ]);
    expect(screen.getByText("6 of 6 notices today")).toBeVisible();
    expect(screen.getByText(/stay here, without an alert, until tomorrow/)).toBeVisible();
    await userEvent.click(screen.getByRole("button", { name: "Change limit" }));
    expect(onChangeLimit).toHaveBeenCalledTimes(1);
  });

  it.each([
    [{ used: 4, limit: 6 }, "4 de 6 avisos hoje"],
    [{ used: 1, limit: 0 }, "1 aviso hoje"],
    [{ used: 9, limit: 0 }, "9 avisos hoje"],
  ])("Should count the notices below the limit or without one: %o", (notices, text) => {
    render(
      <LocaleProvider locale="pt-BR">
        <UIProvider reducedMotion="never" skipAnimations>
          <CompanionTodaySection today={{ ...companionTodayFixture, card: null, notices }} />
        </UIProvider>
      </LocaleProvider>
    );
    expect(screen.getByText(text)).toBeVisible();
    expect(screen.queryByText(/até amanhã/)).toBeNull();
  });

  it.each([
    ["this computer", LOCAL_COMPUTER_ID, { notices_today: 2, notices_per_day: 6 }, [2, 6, true]],
    ["another computer", "cmp_studio", { notices_today: 2, notices_per_day: 6 }, [2, 6, false]],
    ["an older computer", "cmp_studio", {}, null],
  ])("Should read the daily count of %s", async (_, computerId, counts, expected) => {
    containerMocks.dayCards.mockResolvedValue({ day_cards: [] });
    containerMocks.proposalKinds.mockReset().mockResolvedValue({ kinds: [], ...counts });
    const instance = agentInstanceFixture();
    const { result } = renderHook(
      () => useCompanionToday({ instance, computerId, readOnly: false, archived: false }),
      { wrapper: Wrapper }
    );
    await waitFor(() => expect(result.current?.loading).toBe(false));
    if (!expected) {
      await waitFor(() => expect(containerMocks.proposalKinds).toHaveBeenCalled());
      expect(result.current?.notices).toBeUndefined();
      return;
    }
    await waitFor(() => expect(result.current?.notices).toBeDefined());
    const { used, limit, onChangeLimit } = result.current!.notices!;
    expect([used, limit, onChangeLimit !== undefined]).toEqual(expected);
  });
});

describe("Companion check that missed a source [UT-031]", () => {
  it("Should name the source in words, once, with the next check and no claim of silence", () => {
    render(<AlwaysOnCompanionPanelView {...companionPanelState("incomplete")} />, {
      wrapper: Wrapper,
    });
    expect(screen.getByText("I could not read sentry.")).toBeVisible();
    expect(screen.queryByText(/mcp__sentry/)).not.toBeInTheDocument();
    expect(screen.getByText(/^The next check at \d\d:\d\d tries again\.$/)).toBeVisible();
    for (const alert of screen.getAllByTestId("incomplete-read-alert")) {
      expect(alert).toHaveTextContent("This check is incomplete");
      expect(within(alert).getAllByRole("listitem")).toHaveLength(1);
      expect(alert).toHaveTextContent("search issues sentry — The tool did not finish the call");
    }
    expect(screen.queryByText(/All clear/i)).not.toBeInTheDocument();
  });
});

describe("Companion follow-ups (UT-024)", () => {
  function show(overrides: Partial<CompanionFollowUps> = {}) {
    const onAction = vi.fn<CompanionFollowUps["onAction"]>().mockResolvedValue(true);
    const followUps = { ...companionFollowUpsFixture, onAction, ...overrides };
    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <TooltipProvider>
          {followUps.due.map(item => (
            <FollowUpRow key={item.id} item={item} followUps={followUps} />
          ))}
          <CompanionFollowUpsSection followUps={followUps} readOnly={followUps.readOnly} />
        </TooltipProvider>
      </UIProvider>
    );
    return onAction;
  }

  it("Should show a deadline once, outside the list of snoozed and future items", () => {
    const row = companionFollowUpsFixture.due[0]!;
    const snoozed = {
      ...row,
      id: "snoozed",
      state: "snoozed",
      snoozed_until: "2026-12-22T09:00:00Z",
    };
    const grouped = partitionFollowUps(
      [
        row,
        row,
        snoozed,
        { ...row, id: "done", state: "done" },
        { ...row, id: "other", instance_id: "other" },
        ...companionFollowUpsFixture.items,
      ],
      "ainst-1",
      Date.parse("2026-12-18T15:00:00Z")
    );
    expect(grouped.due).toEqual([row]);
    expect(grouped.pendingCount).toBe(1);
    expect(grouped.items).toEqual([snoozed, ...companionFollowUpsFixture.items]);
  });

  it("Should keep a date open through the last local minute of a short day", () => {
    const row = {
      ...companionFollowUpsFixture.items[0]!,
      timezone: "America/New_York",
      due_date_only: true,
      due_at: "2026-03-08T05:00:00Z",
    };
    const group = (now: string) => partitionFollowUps([row], row.instance_id, Date.parse(now));
    expect(group("2026-03-09T03:59:59Z").items).toEqual([row]);
    expect(group("2026-03-09T04:00:00Z").due).toEqual([row]);
  });

  it("Should keep the local hour for a legacy Local zone", () => {
    const at = "2026-12-21T01:00:00Z";
    expect(followUpDate(at, "en", false, "Local")).toBe(
      new Intl.DateTimeFormat("en", {
        dateStyle: "long",
        timeStyle: "short",
        hourCycle: "h23",
      }).format(new Date(at))
    );
  });

  it("Should open the source through the router and omit an empty query", () => {
    const onOpenMessage = vi.fn();
    const item = { ...companionFollowUpsFixture.due[0]!, source_turn_id: undefined };
    show({ due: [item], onOpenMessage });
    const row = within(screen.getByTestId("companion-follow-up-overdue"));
    const link = row.getByRole("link", { name: "Open message" });
    expect(link).toHaveAttribute("href", "/session/session-1");
    expect(fireEvent.click(link)).toBe(false);
    expect(onOpenMessage).toHaveBeenCalledWith("session-1", {});
  });

  it("Should retain the remote computer and source turn for a follow-up", () => {
    const onOpenMessage = vi.fn();
    show({ remoteComputer: "cmp_studio", onOpenMessage });
    const row = within(screen.getByTestId("companion-follow-up-contract"));
    const link = row.getByRole("link", { name: "Open message" });
    expect(link).toHaveAttribute("href", "/session/session-1?turn=turn-2&computer=cmp_studio");
    fireEvent.click(link);
    expect(onOpenMessage).toHaveBeenCalledWith("session-1", {
      turn: "turn-2",
      computer: "cmp_studio",
    });
  });

  it.each([
    ["en", "unverified_read", "I could not verify this automatically."],
    ["pt-BR", "expected_args_mismatch", "Não consegui verificar este item automaticamente."],
  ] as const)(
    "Should distinguish missing proof from a failed source in %s",
    (locale, error, message) => {
      const item = { ...companionFollowUpsFixture.items[0]!, last_check_error: error };
      render(
        <LocaleProvider locale={locale}>
          <UIProvider reducedMotion="never" skipAnimations>
            <CompanionFollowUpsSection
              readOnly
              followUps={{ ...companionFollowUpsFixture, items: [item] }}
            />
          </UIProvider>
        </LocaleProvider>
      );
      expect(screen.getByText(message)).toBeVisible();
      expect(
        screen.queryByText(/I could not read Gmail|Não consegui ler Gmail/u)
      ).not.toBeInTheDocument();
    }
  );

  it("Should show the source failure, a local date without a time, and the quoted message", async () => {
    const user = userEvent.setup();
    show();
    const reply = within(screen.getByTestId("companion-follow-up-contract"));
    expect(reply.getByText("Reply from Bruno")).toBeVisible();
    expect(reply.getByText("December 21, 2026")).toBeVisible();
    expect(reply.getByText(/I could not read Gmail. I will try again at \d\d:\d\d/)).toBeVisible();
    expect(reply.getByRole("link", { name: "Open message" })).toHaveAttribute(
      "href",
      "/session/session-1?turn=turn-2"
    );
    const quote = reply.getByRole("button", { name: "Quote for Review the signed contract" });
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();
    await user.click(quote);
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "I am waiting for the contract from Bruno until Monday."
    );
  });

  it("Should offer Done and Snooze with no source and send the selected disposition", async () => {
    const user = userEvent.setup();
    const onAction = show();
    const row = within(screen.getByTestId("companion-follow-up-overdue"));
    expect(row.getByText("I cannot check this one")).toBeVisible();
    await user.click(row.getByRole("button", { name: "Done" }));
    expect(onAction).toHaveBeenCalledWith({
      type: "update",
      id: "overdue",
      body: { state: "done" },
    });
    await user.click(row.getByRole("button", { name: /Snooze Send/ }));
    await user.click(await screen.findByRole("menuitem", { name: "In 1 hour" }));
    expect(onAction).toHaveBeenCalledWith({
      type: "update",
      id: "overdue",
      body: { state: "snoozed", snoozed_until: expect.any(String) },
    });
  });

  it("Should change a deadline or dismiss the selected item", async () => {
    const user = userEvent.setup();
    const onAction = show();
    const options = screen.getByRole("button", { name: /Options for Send/ });
    await user.click(options);
    await user.click(await screen.findByRole("menuitem", { name: "Change" }));
    await user.click(await screen.findByRole("switch", { name: "Date without a time" }));
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(onAction).toHaveBeenCalledWith({
      type: "update",
      id: "overdue",
      body: expect.objectContaining({ due_date_only: true }),
    });
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await user.click(screen.getByRole("button", { name: /Dismiss Send/ }));
    expect(onAction).toHaveBeenCalledWith({
      type: "update",
      id: "overdue",
      body: { state: "dismissed" },
    });
  });

  it.each([
    ["acknowledged", "Ana wrote “Got it, thanks”. This is not a clear approval."],
    ["refused", "Marta wrote “I cannot approve this price”."],
    ["unreadable", "Jonas answered, but this connection does not give the text of the answer."],
    ["missingFile", "Bruno answered, but the expected file is not in the message."],
  ] as const)(
    "Should show the last message of a wait that stays open: %s [UT-031]",
    (state, message) => {
      const item = companionWaitsFixture[state];
      show({ items: [item], due: [] });
      const row = within(screen.getByTestId(`companion-follow-up-${item.id}`));
      expect(row.getByText(message)).toBeVisible();
      expect(row.getByText("Still waiting")).toBeVisible();
      expect(row.queryAllByText("Refused")).toHaveLength(state === "refused" ? 1 : 0);
      expect(row.queryByText(/I could not read/)).not.toBeInTheDocument();
      expect(row.queryByText("No answer yet")).not.toBeInTheDocument();
    }
  );

  it("Should say why an unnamed approval closes none of two waits, and keep its text plain [UT-031]", () => {
    const first = {
      ...companionWaitsFixture.acknowledged,
      answer_text: '<a href="https://example.org">Approved</a>',
    };
    const second = { ...companionWaitsFixture.acknowledged, id: "banner", subject: "Banner" };
    show({ items: [first], due: [second] });
    const row = within(screen.getByTestId("companion-follow-up-order"));
    expect(row.getByText(/The answer must name one of them/)).toHaveTextContent(first.answer_text);
    expect(row.getAllByRole("link")).toHaveLength(1);
  });

  it("Should separate a wait without an answer from a failed source [UT-031]", () => {
    show({ items: [companionWaitsFixture.unanswered], due: [] });
    const row = within(screen.getByTestId("companion-follow-up-interview"));
    expect(row.getByText("Reply from Clara")).toBeVisible();
    expect(row.getByText("No answer yet")).toBeVisible();
    expect(row.queryByTestId("companion-follow-up-answer")).not.toBeInTheDocument();
  });

  it("Should let a person approve by hand or change the wait to a weaker type [UT-031]", async () => {
    const user = userEvent.setup();
    const onAction = show({ items: [companionWaitsFixture.acknowledged], due: [] });
    const row = within(screen.getByTestId("companion-follow-up-order"));
    expect(row.getByText("Approval from Ana")).toBeVisible();
    expect(row.queryByRole("button", { name: "Done" })).not.toBeInTheDocument();
    await user.click(row.getByRole("button", { name: "Mark as approved" }));
    expect(onAction).toHaveBeenLastCalledWith({
      type: "update",
      id: "order",
      body: { state: "done" },
    });
    await user.click(row.getByRole("button", { name: /Options for Purchase order/ }));
    await user.click(await screen.findByRole("menuitem", { name: "Change" }));
    const dialog = within(await screen.findByRole("dialog"));
    expect(dialog.getByRole("button", { name: "Approval" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(dialog.getByRole("button", { name: "Save" })).toBeDisabled();
    await user.click(dialog.getByRole("button", { name: "Reply" }));
    await user.click(dialog.getByRole("button", { name: "Save" }));
    expect(onAction).toHaveBeenLastCalledWith({
      type: "update",
      id: "order",
      body: { expects: "reply" },
    });
  });

  it("Should add an approval with the person and the subject that it needs", async () => {
    const user = userEvent.setup();
    const onAction = show({ items: [], due: [], pendingCount: 0 });
    await user.click(screen.getByRole("button", { name: "Follow-up options" }));
    await user.click(await screen.findByRole("menuitem", { name: "Add" }));
    const dialog = within(await screen.findByRole("dialog"));
    await user.type(dialog.getByRole("textbox", { name: "Title" }), "Budget");
    await user.click(dialog.getByRole("button", { name: "Approval" }));
    expect(dialog.getByRole("button", { name: "Add" })).toBeDisabled();
    await user.type(dialog.getByRole("textbox", { name: "Person" }), "Ana");
    await user.type(dialog.getByRole("textbox", { name: "Subject" }), "Budget 2027");
    await user.click(dialog.getByRole("button", { name: "Add" }));
    expect(onAction).toHaveBeenCalledWith({
      type: "add",
      body: {
        title: "Budget",
        kind: "reply",
        owner: "third_party",
        person: "Ana",
        subject: "Budget 2027",
        expects: "approval",
      },
    });
  });

  it("Should add an undated commitment and switch automatic recording off", async () => {
    const user = userEvent.setup();
    const onAction = show({ items: [], due: [], pendingCount: 0 });
    expect(
      screen.getByText("I will list here what you promise and what you wait for.")
    ).toBeVisible();
    const menu = screen.getByRole("button", { name: "Follow-up options" });
    await user.click(menu);
    await user.click(await screen.findByRole("switch", { name: "Follow-ups on" }));
    expect(onAction).toHaveBeenCalledWith({ type: "toggle", enabled: false });
    await user.click(screen.getByRole("menuitem", { name: "Add" }));
    await user.type(await screen.findByRole("textbox", { name: "Title" }), "Call Ana");
    await user.click(screen.getByRole("button", { name: "Add" }));
    expect(onAction).toHaveBeenCalledWith({ type: "add", body: { title: "Call Ana" } });
  });

  it("Should preserve existing items in Portuguese while automatic recording is off and access is read-only", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <UIProvider reducedMotion="never" skipAnimations>
          <CompanionFollowUpsSection
            readOnly
            followUps={{ ...companionFollowUpsFixture, enabled: false, nextCheckAt: undefined }}
          />
        </UIProvider>
      </LocaleProvider>
    );
    expect(screen.getByText("Os acompanhamentos automáticos estão desativados.")).toBeVisible();
    expect(screen.getByText("Não consegui ler Gmail.")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Concluir" })).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Opções de acompanhamento" })
    ).not.toBeInTheDocument();
  });
});

describe("Needs you decisions [UT-024]", () => {
  function requests() {
    return {
      needs: {
        ...companionNeedsFixture,
        onDecideSuspicious: vi.fn(),
        onReleaseKind: vi.fn(),
        onSeen: vi.fn(),
      },
      handlers: { onPick: vi.fn(), onSnooze: vi.fn(), onUnsnooze: vi.fn(), onDismiss: vi.fn() },
      readOnly: false,
      skillReviews: [],
      unsatisfiedReads: [],
      proposals: [],
    };
  }

  it("Should require confirmation and show external text without HTML before release", async () => {
    const props = requests();
    const view = render(<CompanionNeedsYouSection {...props} />, { wrapper: Wrapper });
    const item = companionNeedsFixture.suspicious[0]!;
    expect(screen.getByText("Mail · Weekly update")).toBeVisible();
    expect(screen.getByText(/asks the agent to ignore instructions/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: "Give it to the agent" }));
    const dialog = await screen.findByRole("dialog");
    expect(within(dialog).getByText(item.content_redacted!)).toBeVisible();
    expect(dialog.querySelector("b")).toBeNull();
    expect(props.needs.onDecideSuspicious).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole("button", { name: "Give it to the agent" }));
    expect(props.needs.onDecideSuspicious).toHaveBeenCalledWith(item.id, "release");
    view.unmount();
  });

  it("Should discard without release and let the operator resume one held kind", () => {
    const props = requests();
    const view = render(<CompanionNeedsYouSection {...props} />, { wrapper: Wrapper });
    fireEvent.click(screen.getByRole("button", { name: "Discard" }));
    expect(props.needs.onDecideSuspicious).toHaveBeenCalledWith("mail-28", "dismiss");
    expect(screen.getByText("Stale sessions")).toBeVisible();
    expect(
      screen.getByText(/^Slower, because you did not answer the last 2\. Until/)
    ).toBeVisible();
    expect(screen.getByTestId("companion-held-kinds").querySelector("time")).toHaveAttribute(
      "datetime",
      "2027-01-01T12:00:00Z"
    );
    fireEvent.click(screen.getByRole("button", { name: "Return to normal pace" }));
    expect(props.needs.onReleaseKind).toHaveBeenCalledWith("stale_sessions");
    view.rerender(
      <LocaleProvider locale="pt-BR">
        <CompanionNeedsYouSection {...props} readOnly />
      </LocaleProvider>
    );
    expect(screen.getByText("Sessões inativas")).toBeVisible();
    expect(
      screen.getByText(/^Mais devagar, porque você não respondeu às últimas 2\. Até/)
    ).toBeVisible();
    expect(screen.queryByRole("button", { name: "Descartar" })).toBeNull();
  });

  it("Should keep the original pick index and group released proposals with safe sources", () => {
    const props = requests();
    const row: AgentInstanceReport = {
      id: "mixed",
      kind: "proposal",
      state: "delivered",
      picks_tracked: true,
      created_at: TRACKED_PROPOSAL.createdAt,
      proposals: [
        { title: "Hidden", body: "", held_until: "2026-12-19T15:00:00Z" },
        {
          title: "Quote",
          body: "",
          fact: "Ana wrote yesterday.",
          action_text: "Draft the reply",
          group_key: "mail:1",
          sources: [
            {
              kind: "mail",
              event_id: "event",
              run_id: "run",
              trigger_id: "trigger",
              received_at: TRACKED_PROPOSAL.createdAt,
              url: "https://example.org/mail",
              source_ref: "Inbox",
            },
          ],
        },
        {
          title: "Review",
          body: "",
          group_key: "mail:1",
          sources: [
            {
              kind: "mail",
              event_id: "event-2",
              run_id: "run",
              trigger_id: "trigger",
              received_at: TRACKED_PROPOSAL.createdAt,
              url: "javascript:alert(1)",
            },
          ],
        },
      ],
    };
    const proposals = extractCompanionProposals(
      [row, row],
      Date.parse(TRACKED_PROPOSAL.createdAt),
      "en"
    );
    render(<CompanionNeedsYouSection {...props} proposals={proposals} />, { wrapper: Wrapper });
    expect(screen.queryByText("Hidden")).toBeNull();
    const group = within(screen.getByTestId("companion-released-group"));
    expect(group.getByText("Ana wrote yesterday.")).toBeVisible();
    expect(group.getByText("Review")).toBeVisible();
    expect(group.getByRole("link")).toHaveAttribute("href", "https://example.org/mail");
    fireEvent.click(group.getByRole("button", { name: "Draft the reply" }));
    expect(props.handlers.onPick).toHaveBeenCalledWith(
      expect.objectContaining({ reportId: "mixed", index: 1 })
    );
  });

  it("Should keep a released group together before limiting the list to three cards", () => {
    const proposals = Array.from({ length: 7 }, (_, index) => ({
      ...TRACKED_PROPOSAL,
      index,
      id: "grouped-" + index,
      groupKey: index < 4 ? "released" : undefined,
    }));
    render(<CompanionNeedsYouSection {...requests()} proposals={proposals} />, {
      wrapper: Wrapper,
    });
    const group = within(screen.getByTestId("companion-released-group"));
    expect(group.getByTestId("companion-proposal-grouped-3")).toBeInTheDocument();
    expect(screen.getByTestId("companion-proposal-grouped-4")).toBeInTheDocument();
    expect(screen.getByTestId("companion-proposal-grouped-5")).toBeInTheDocument();
    expect(screen.queryByTestId("companion-proposal-grouped-6")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Show all" }));
    expect(screen.getByTestId("companion-proposal-grouped-6")).toBeInTheDocument();
  });

  it("Should record only a visible proposal after the operator expands the list", () => {
    const props = requests();
    const observers = new Map<Element, (visible: boolean) => void>();
    class Observer {
      private callback: (entries: Partial<IntersectionObserverEntry>[]) => void;
      constructor(callback: (entries: Partial<IntersectionObserverEntry>[]) => void) {
        this.callback = callback;
      }
      observe(node: Element) {
        observers.set(node, visible =>
          this.callback([{ isIntersecting: visible, intersectionRatio: visible ? 1 : 0 }])
        );
      }
      unobserve(node: Element) {
        observers.delete(node);
      }
      disconnect() {}
    }
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible");
    vi.stubGlobal("IntersectionObserver", Observer);
    try {
      const proposals = Array.from({ length: 4 }, (_, index) => ({
        ...TRACKED_PROPOSAL,
        index,
        id: "visible-" + index,
      }));
      render(<CompanionNeedsYouSection {...props} proposals={proposals} />, { wrapper: Wrapper });
      expect(screen.queryByTestId("companion-proposal-visible-3")).toBeNull();
      fireEvent.click(screen.getByRole("button", { name: "Show all" }));
      const observe = observers.get(screen.getByTestId("companion-proposal-visible-3"))!;
      observe(false);
      expect(props.needs.onSeen).not.toHaveBeenCalled();
      observe(true);
      expect(props.needs.onSeen).toHaveBeenCalledExactlyOnceWith(proposals[3]);
    } finally {
      visibility.mockRestore();
      vi.unstubAllGlobals();
    }
  });
});

describe("Companion activity [UT-024]", () => {
  it("Should show each request once and keep an unchecked delivery neutral", () => {
    const earlier = {
      kind: "activity",
      reason: "delivery_check",
      id: "old",
      state: "delivered",
      request_id: "one",
      origin_session_id: "origin",
      delivery_state: "waiting",
      created_at: "2026-12-18T11:00:00Z",
    } as const;
    const transcript: SessionTranscriptData = {
      pageParams: [undefined],
      pages: [
        {
          epoch: 1,
          generation: 1,
          cursor: 1,
          limit: 200,
          max_sequence: 1,
          has_older: false,
          entries: [
            {
              sequence: 1,
              start_sequence: 1,
              message: {
                id: "one-2",
                role: "user",
                metadata: { message_id: "one" },
                parts: [{ type: "text", text: "Prepare the report" }],
              },
            },
          ],
        },
      ],
    };
    const reports = requestDeliveries([
      { ...earlier, id: "new", delivery_state: "done", created_at: "2026-12-18T12:00:00Z" },
      earlier,
      {
        ...earlier,
        id: "unchecked",
        kind: "delivery_unchecked",
        request_id: "two",
        delivery_state: "unchecked",
      },
      {
        ...earlier,
        id: "other",
        origin_session_id: "other",
        delivery_state: "blocked",
        gap: "No test ran after the change.",
        next_action: "Run the tests.",
      },
      { ...earlier, id: "needs", request_id: "three", delivery_state: "needs_you" },
    ]);
    expect(withRequestQuotes(transcript, reports, "unrelated")).toBe(reports);
    const deliveries = withRequestQuotes(transcript, reports, "origin");
    render(
      <CompanionActivitySection
        activity={{ ...companionActivityFixture, deliveries, reviewing: true }}
        checkIns={[]}
      />,
      { wrapper: Wrapper }
    );
    expect(screen.getAllByText("Prepare the report")).toHaveLength(1);
    expect(screen.getAllByText(/^Request [0-9]/)).toHaveLength(3);
    // The panel has one time format: a 24-hour clock.
    expect(screen.getAllByText(/^\w{3} \d{1,2}, \d{2}:\d{2}$/)).not.toHaveLength(0);
    expect(document.body).not.toHaveTextContent(/\d:\d{2}\s?[AP]M/);
    expect(screen.getByText("Reviewing")).toBeInTheDocument();
    expect(screen.getByText("Done")).toBeInTheDocument();
    fireEvent.click(screen.getByText("Blocked"));
    expect(
      screen.getByText("No test ran after the change. Next: Run the tests.")
    ).toBeInTheDocument();
    expect(screen.getByText("Needs you")).toBeInTheDocument();
    expect(screen.queryByText("Waiting")).not.toBeInTheDocument();
    expect(screen.getByText("Delivery not checked").closest('[role="alert"]')).toBeNull();
  });

  it("Should use only the current turn's review progress until the review ends", async () => {
    function progress(...kinds: string[]) {
      const entries = kinds.map((kind, index) => ({
        sequence: index + 1,
        start_sequence: index + 1,
        message: {
          id: String(index),
          role: "assistant" as const,
          parts: [
            {
              type: "data-compozy-event" as const,
              data: {
                type: "runtime_progress",
                turn_id: "active",
                runtime: { last_activity_kind: kind, elapsed_ms: 2100 },
              },
            },
          ],
        },
      }));
      return {
        pageParams: [undefined],
        pages: [
          {
            entries,
            epoch: 1,
            generation: 1,
            cursor: entries.length,
            limit: 200,
            max_sequence: entries.length,
            has_older: false,
          },
        ],
      };
    }
    expect(reviewInProgress(progress("reviewing"), "active")).toBe(true);
    expect(reviewInProgress(progress("reviewing"), "other")).toBeUndefined();
    expect(reviewInProgress(progress("reviewing", "review_complete"), "active")).toBe(false);

    const instance = agentInstanceFixture({ workspace_id: "", scope: "@user" });
    const client = new QueryClient();
    const key = sessionTranscriptOptions(
      "@user",
      instance.main_session_id,
      LOCAL_COMPUTER_ID
    ).queryKey;
    const reports = agentInstanceProjectedReportsOptions(instance, LOCAL_COMPUTER_ID);
    client.setQueryData(reports.queryKey, [
      {
        kind: "activity",
        reason: "delivery_check",
        id: "delivered",
        state: "delivered",
        request_id: "quote",
        origin_session_id: instance.main_session_id,
        delivery_state: "done",
        created_at: "2026-12-18T11:00:00Z",
      },
    ]);
    const data: SessionTranscriptData = progress("reviewing");
    const first = data.pages[0]!;
    client.setQueryData(key, {
      ...data,
      pages: [
        {
          ...first,
          entries: [
            {
              sequence: 0,
              start_sequence: 0,
              message: {
                id: "quote",
                role: "user",
                parts: [{ type: "text", text: "Prepare the report" }],
              },
            },
            ...first.entries,
          ],
        },
      ],
    });
    const { result } = renderHook(
      () =>
        useCompanionActivity({
          instance,
          computerId: LOCAL_COMPUTER_ID,
          readOnly: false,
          archived: false,
          session: {
            id: instance.main_session_id,
            workspace_id: "",
            effective_permissions: "auto",
            activity: {
              turn_id: "active",
              elapsed_ms: 2100,
              elapsed_seconds: 2,
              idle_seconds: 0,
              iteration_current: 1,
              iteration_max: 1,
            },
          },
        }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    expect(result.current.reviewing).toBe(true);
    expect(result.current.deliveries[0]?.quote).toBe("Prepare the report");
    act(() => {
      client.setQueryData(key, progress("reviewing", "review_complete"));
    });
    await waitFor(() => expect(result.current.reviewing).toBe(false));
  });

  it("Should explain an empty list and disable the menu at Full access", async () => {
    const user = userEvent.setup();
    const { rerender } = render(
      <CompanionActivitySection
        activity={{ ...companionActivityFixture, decisions: [] }}
        checkIns={[]}
      />,
      { wrapper: Wrapper }
    );
    await user.click(screen.getByRole("button", { name: "Without a question" }));
    expect(screen.getByText("No decisions yet.")).toBeInTheDocument();
    rerender(
      <CompanionActivitySection
        activity={{ ...companionActivityFixture, fullAccess: true }}
        checkIns={[]}
      />
    );
    expect(screen.getByText("Full access never asks")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Rule for git push" })).toBeDisabled();
    rerender(
      <CompanionActivitySection activity={companionActivityFixture} readOnly checkIns={[]} />
    );
    expect(screen.queryByRole("button", { name: "Rule for git push" })).not.toBeInTheDocument();
  });

  it("Should expose a rule only for a stable subject and preserve redaction", async () => {
    const user = userEvent.setup();
    const other = {
      ...commandDecisionFixture,
      id: "unstable",
      subject: undefined,
      summary: "Request [REDACTED]",
      raw: { token: "secret-not-for-the-view" },
    };
    const change = vi.fn();
    render(
      <CompanionActivitySection
        checkIns={[]}
        activity={{
          ...companionActivityFixture,
          subjects: [],
          setRule: change,
          decisions: [...companionActivityFixture.decisions, other],
        }}
      />,
      { wrapper: Wrapper }
    );
    await user.click(screen.getByRole("button", { name: "Without a question" }));
    expect(screen.getByText("Search mail · [REDACTED]")).toBeInTheDocument();
    expect(screen.getByText("Request [REDACTED]")).toBeInTheDocument();
    expect(document.body.innerHTML).not.toContain("secret-not-for-the-view");
    expect(screen.getAllByRole("button", { name: /^Rule for/ })).toHaveLength(2);
    await user.click(screen.getByRole("button", { name: "Rule for mcp__mail__search" }));
    await user.click(await screen.findByRole("menuitem", { name: "Always ask for this tool" }));
    expect(change).toHaveBeenCalledWith("mcp__mail__search", true);
  });

  it("Should load the next decision page for the same agent and add and remove a command rule", async () => {
    const instance = agentInstanceFixture();
    const user = userEvent.setup();
    const page = Array.from({ length: 50 }, (_, i) => ({
      ...commandDecisionFixture,
      id: "row-" + i,
      instance_id: instance.id,
      subject: i === 0 ? "command:git push" : undefined,
    }));
    const list = vi
      .spyOn(decisionTransport, "readAutomaticDecisions")
      .mockImplementation(async (_ref, _computer, cursor) =>
        cursor
          ? {
              decisions: [
                {
                  ...commandDecisionFixture,
                  id: "last",
                  instance_id: instance.id,
                  summary: "Final decision",
                  subject: undefined,
                  decided_by: "policy",
                  reason: "permitted",
                },
              ],
              next_cursor: "",
            }
          : { decisions: page, next_cursor: "next-page" }
      );
    let subjects: string[] = [];
    const rules = vi
      .spyOn(decisionTransport, "readAskRules")
      .mockImplementation(async () => ({ subjects }));
    const change = vi
      .spyOn(decisionTransport, "setAgentAskRule")
      .mockImplementation(async (_ref, _computer, subject, enabled) => {
        subjects = enabled ? [subject] : [];
        return { subjects };
      });
    function LiveActivity() {
      const activity = useCompanionActivity({
        instance,
        session: {
          id: instance.main_session_id,
          effective_permissions: "auto",
          workspace_id: instance.workspace_id,
        },
        computerId: LOCAL_COMPUTER_ID,
        readOnly: false,
        archived: false,
      });
      return <CompanionActivitySection checkIns={[]} activity={activity} />;
    }
    try {
      render(<LiveActivity />, { wrapper: Wrapper });
      await user.click(screen.getByRole("button", { name: "Without a question" }));
      await user.click(await screen.findByRole("button", { name: "Load more decisions" }));
      expect(await screen.findByText("Final decision")).toBeInTheDocument();
      expect(screen.getAllByText("Reviewer")).toHaveLength(50);
      expect(screen.getByText("Rule")).toBeInTheDocument();
      expect(list).toHaveBeenLastCalledWith(
        instance,
        LOCAL_COMPUTER_ID,
        "next-page",
        expect.any(AbortSignal)
      );
      expect(screen.queryByRole("button", { name: "Load more decisions" })).not.toBeInTheDocument();
      const trigger = () => screen.getByRole("button", { name: "Rule for git push" });
      for (const [enabled, name] of [
        [true, "Always ask for git push"],
        [false, "Stop asking always"],
      ] as const) {
        await waitFor(() => expect(trigger()).toBeEnabled());
        await user.click(trigger());
        await user.click(await screen.findByRole("menuitem", { name }));
        await waitFor(() =>
          expect(change).toHaveBeenLastCalledWith(
            instance,
            LOCAL_COMPUTER_ID,
            "command:git push",
            enabled
          )
        );
      }
      expect(subjects).toEqual([]);
    } finally {
      list.mockRestore();
      rules.mockRestore();
      change.mockRestore();
    }
  });
});
