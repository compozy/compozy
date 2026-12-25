// Suite: home dashboard loading shapes
// Invariant: a Home zone whose read has not answered shows its loading shape under one named busy
// region and never claims a zero or an empty list; a read that already has data keeps the loaded
// zone through a refetch.
// Boundary IN: the overview's loading and error branches, first-run CTAs, and the zones that read
// on their own.
// Boundary OUT: query composition and scope isolation (use-home-dashboard.test.tsx).
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { statusFixture } from "@/systems/status/mocks";

import type { HomeDashboardModel } from "../hooks/use-home-dashboard";
import { buildHomeSystemModel } from "../lib/home-system";
import type { HomeActivityEvent, HomeRunCardModel } from "../types";

vi.mock("@tanstack/react-router", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-router")>();
  return {
    ...actual,
    Link: ({
      to,
      params: _params,
      search: _search,
      children,
      ...props
    }: Record<string, unknown>) => (
      <a href={typeof to === "string" ? to : "#"} {...(props as Record<string, unknown>)}>
        {children as React.ReactNode}
      </a>
    ),
  };
});

vi.mock("@/systems/session/hooks/use-session-create", async importOriginal => {
  const actual =
    await importOriginal<typeof import("@/systems/session/hooks/use-session-create")>();
  return {
    ...actual,
    useSessionCreateActions: () => ({ openForAgent: vi.fn() }),
  };
});

const dashboardModel = vi.hoisted(() => ({ current: null as unknown }));
vi.mock("../hooks/use-home-dashboard", () => ({
  useHomeDashboard: () => dashboardModel.current,
}));

const { DashboardWindowSkeleton } = await import("../components/dashboard-window-skeleton");
const { HomeActivityFeed } = await import("../components/home-activity-feed");
const { HomeAgentsPanel } = await import("../components/home-agents-panel");
const { HomeDashboard } = await import("../components/home-dashboard");
const { HomeFirstRun } = await import("../components/home-first-run");
const { HomeKpiStrip } = await import("../components/home-kpi-strip");
const { HomeOutcomesChart } = await import("../components/home-outcomes-chart");
const { HomeSystemPanel } = await import("../components/home-system-panel");
const { HomeWorkingNow } = await import("../components/home-working-now");
const { homeWorkingNowDetail, homeWorkingNowTotal } = await import("../lib/home-working-now");
const { makeHomeOverview } = await import("../mocks/fixtures");

const AGENT_ROW = {
  name: "writer",
  active: 1,
  sessions: 12,
  failed: 0,
  runtimeSeconds: 7200,
  runtimeShare: 1,
};
const ACTIVITY_EVENT: HomeActivityEvent = {
  id: "evt-1",
  type: "session.started",
  summary: "started a session",
  agent_name: "writer",
  timestamp: "2026-07-23T11:30:00Z",
} as HomeActivityEvent;
const RUN_CARD: HomeRunCardModel = {
  key: "session:one",
  kind: "session",
  agentName: "writer",
  title: "Draft the launch post",
  subtitle: "Working on the current turn",
  elapsedBaseSeconds: 60,
  baseAtMs: Date.parse("2026-07-23T12:00:00Z"),
  sessionLink: { agentName: "writer", sessionId: "sess-1" },
};
const SYSTEM = buildHomeSystemModel(statusFixture, {
  hookRunsToday: 4,
  hookFailuresToday: 0,
  retentionDays: 30,
});

function loadingDashboardModel(): HomeDashboardModel {
  return {
    scope: { dataScope: { kind: "all" } },
    activeWorkspaceName: "All projects",
    usageWindow: 7,
    overview: undefined,
    overviewStatus: "loading",
    overviewErrorMessage: null,
    workingNow: {
      sessions: [],
      loops: [],
      cards: [],
      total: 0,
      sessionCount: 0,
      loopCount: 0,
      sessionsKnown: true,
      loopsKnown: true,
      status: "loading",
      errorMessage: null,
      retry: vi.fn(),
    },
    needsYou: {
      items: [],
      total: 0,
      hasMoreTotal: false,
      status: "loading",
      errorMessage: null,
    },
    outcomes: {
      windowDays: 14,
      days: [],
      finished: 0,
      failed: 0,
      canceled: 0,
      replaced: 0,
      successPct: 0,
      hasData: false,
    },
    outcomesStatus: "loading",
    outcomesErrorMessage: null,
    finishedToday: {
      sessions: 0,
      loopSteps: 0,
      failed: 0,
      sessionsKnown: false,
      loopsKnown: false,
      loading: true,
    },
    hasNoWork: false,
    hasSeenWork: false,
    activity: undefined,
    activityStatus: "loading",
    activityErrorMessage: null,
    agents: { rows: [], workspaceId: "", loading: true },
    system: SYSTEM,
    systemLoading: true,
    systemOpen: false,
    setSystemOpen: vi.fn(),
    setUsageWindow: vi.fn(),
  } as unknown as HomeDashboardModel;
}

/** The reads beside the overview have answered, and they report work. */
function workingDashboardModel(): HomeDashboardModel {
  const model = loadingDashboardModel();
  return {
    ...model,
    hasSeenWork: true,
    workingNow: {
      ...model.workingNow,
      sessions: [RUN_CARD],
      cards: [RUN_CARD],
      total: 1,
      sessionCount: 1,
      status: "ready",
    },
    needsYou: { ...model.needsYou, status: "ready" },
    outcomesStatus: "ready",
    activity: [ACTIVITY_EVENT],
    activityStatus: "ready",
    agents: { ...model.agents, rows: [AGENT_ROW], loading: false },
    systemLoading: false,
  };
}

describe("Home dashboard loading shapes", () => {
  it("Should name an unnamed session's agent by label, never by slug", () => {
    const card = { ...RUN_CARD, agentName: "night-scout", title: "night-scout" };
    render(<HomeWorkingNow cards={[card]} status="ready" total={1} />);
    expect(screen.getByText("Night Scout")).toBeInTheDocument();
    expect(screen.queryByText("night-scout")).not.toBeInTheDocument();
  });

  beforeEach(() => {
    dashboardModel.current = loadingDashboardModel();
  });

  it("Should hold the whole dashboard under one named busy region that keeps the page meta", () => {
    const { container } = render(<HomeDashboard />);

    expect(screen.getAllByRole("status")).toHaveLength(1);
    expect(screen.getByRole("status")).toHaveTextContent("Loading home dashboard");
    expect(container.querySelector('[data-slot="home-page-meta"]')).not.toBeNull();
    // The usage tile follows the window the person picked, not a default.
    expect(screen.getByText("Usage, last 7 days")).toBeInTheDocument();
    // Nothing that waits for a loaded zone can mistake a placeholder for it.
    expect(container.querySelector('[data-slot="home-kpi-strip"]')).toBeNull();
    expect(container.querySelector('[data-slot="home-pulse"]')).toBeNull();
  });

  it("Should show each zone that has its data while the overview is still counting", () => {
    dashboardModel.current = workingDashboardModel();
    const { container, rerender } = render(<HomeDashboard />);

    expect(screen.getByText("Draft the launch post")).toBeInTheDocument();
    expect(screen.getByText("started a session", { exact: false })).toBeInTheDocument();
    expect(container.querySelector('[data-slot="home-agent-row"]')).not.toBeNull();
    // The zones that read the overview wait under one named region and claim no figure.
    expect(screen.getByText("Loading home dashboard")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="home-kpi-strip"]')).toBeNull();
    expect(container.querySelector('[data-slot="home-pulse"]')).toBeNull();
    expect(container.querySelector('[data-slot="home-usage"]')).toBeNull();
    // The verdict includes today's hook failures, which only the overview knows.
    expect(container.querySelector('[data-slot="home-system"]')).toBeNull();

    dashboardModel.current = {
      ...workingDashboardModel(),
      overview: makeHomeOverview(),
      overviewStatus: "ready",
    };
    rerender(<HomeDashboard />);

    expect(screen.queryByText("Loading home dashboard")).not.toBeInTheDocument();
    expect(container.querySelector('[data-slot="home-kpi-strip"]')).not.toBeNull();
    expect(container.querySelector('[data-slot="home-pulse"]')).not.toBeNull();
    expect(container.querySelector('[data-slot="home-usage"]')).not.toBeNull();
    expect(container.querySelector('[data-slot="home-system"]')).not.toBeNull();
  });

  it("Should show the Home window as one busy region with its date line before any code or data", () => {
    const { container } = render(<DashboardWindowSkeleton />);

    expect(screen.getAllByRole("status")).toHaveLength(1);
    expect(screen.getByRole("status")).toHaveTextContent("Loading home dashboard");
    expect(container.querySelector('[data-slot="home-page-meta"]')).not.toBeNull();
    expect(container.querySelector("a, button, input, [tabindex]")).toBeNull();
  });

  it.each([
    {
      zone: "agents",
      region: "Loading agents",
      claim: "No agents in this project",
      pending: <HomeAgentsPanel loading rows={[]} />,
      refetching: <HomeAgentsPanel loading rows={[AGENT_ROW]} />,
      kept: "writer",
    },
    {
      zone: "activity",
      region: "Loading activity",
      claim: "No recent activity",
      pending: <HomeActivityFeed events={[]} status="loading" />,
      refetching: <HomeActivityFeed events={[ACTIVITY_EVENT]} status="loading" />,
      kept: "started a session",
    },
    {
      zone: "live work",
      region: "Loading live work",
      claim: "No agents working right now.",
      pending: <HomeWorkingNow cards={[]} status="loading" total={0} />,
      refetching: <HomeWorkingNow cards={[RUN_CARD]} status="loading" total={1} />,
      kept: "Draft the launch post",
    },
    {
      zone: "outcomes",
      region: "Loading outcomes",
      claim: "No Loop steps ended in the last 14 days",
      pending: (
        <HomeOutcomesChart
          outcomes={{
            windowDays: 14,
            days: [],
            finished: 0,
            failed: 0,
            canceled: 0,
            replaced: 0,
            successPct: 0,
            hasData: false,
          }}
          status="loading"
        />
      ),
      refetching: (
        <HomeOutcomesChart
          outcomes={{
            windowDays: 14,
            days: [{ date: "2026-07-23", finished: 3, failed: 0, canceled: 0, replaced: 0 }],
            finished: 3,
            failed: 0,
            canceled: 0,
            replaced: 0,
            successPct: 100,
            hasData: true,
          }}
          status="loading"
        />
      ),
      kept: "3 of 3 Loop steps",
    },
  ])(
    "Should wait on its own read in the $zone zone instead of claiming it is empty",
    ({ region, claim, pending, refetching, kept }) => {
      const { rerender } = render(pending);

      expect(screen.getByRole("status")).toHaveTextContent(region);
      expect(screen.queryByText(claim)).not.toBeInTheDocument();

      rerender(refetching);

      expect(screen.queryByRole("status")).not.toBeInTheDocument();
      expect(screen.queryByText(region)).not.toBeInTheDocument();
      expect(screen.getByText(kept, { exact: false })).toBeInTheDocument();
    }
  );

  it("Should wait on the daemon status before judging the system row", () => {
    const props = { onOpenChange: vi.fn(), open: false, system: SYSTEM };
    const { rerender } = render(<HomeSystemPanel {...props} loading />);

    expect(screen.getByRole("status")).toHaveTextContent("Loading system status");
    expect(screen.queryByText("Needs a look")).not.toBeInTheDocument();
    expect(screen.queryByText("All systems normal")).not.toBeInTheDocument();

    rerender(<HomeSystemPanel {...props} />);

    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(
      screen.getByText(SYSTEM.allNormal ? "All systems normal" : "Needs a look")
    ).toBeVisible();
  });

  it("Should not report zero live work while the live-work reads are out", () => {
    const overview = makeHomeOverview();
    const props = { overview, workingNowDetail: "no live work", workingNowTotal: 0 };
    const { rerender } = render(<HomeKpiStrip {...props} workingNowLoading />);

    expect(screen.queryByText("no live work")).not.toBeInTheDocument();
    expect(screen.getByText("Working now")).toBeInTheDocument();

    rerender(<HomeKpiStrip {...props} />);

    expect(screen.getByText("no live work")).toBeInTheDocument();
  });

  it("Should show failed live work as a gap with Retry, never as zero", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    const failed = {
      total: 0,
      sessionCount: 0,
      loopCount: 0,
      sessionsKnown: false,
      loopsKnown: true,
    };
    const strip = render(
      <HomeKpiStrip
        overview={makeHomeOverview()}
        workingNowDetail={homeWorkingNowDetail(failed)}
        workingNowTotal={homeWorkingNowTotal(failed)}
      />
    );

    expect(screen.getByRole("link", { name: /Working now/ })).toHaveTextContent(
      /—.*Couldn't load live work/
    );
    expect(screen.queryByText("no live work")).not.toBeInTheDocument();

    const partial = {
      ...failed,
      total: 2,
      sessionCount: 2,
      sessionsKnown: true,
      loopsKnown: false,
    };
    strip.rerender(
      <HomeKpiStrip
        overview={makeHomeOverview()}
        workingNowDetail={homeWorkingNowDetail(partial)}
        workingNowTotal={homeWorkingNowTotal(partial)}
      />
    );

    expect(screen.getByRole("link", { name: /Working now/ })).toHaveTextContent(
      "2 sessions · Loops unavailable"
    );
    strip.unmount();

    const { container } = render(
      <HomeWorkingNow
        cards={[]}
        errorMessage="sessions endpoint unreachable"
        onRetry={retry}
        status="error"
        total={0}
      />
    );

    expect(screen.getByText("sessions endpoint unreachable")).toBeInTheDocument();
    expect(container).not.toHaveTextContent("0");
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("Should show one error in place of the overview zones and keep the other zones when the overview fails", () => {
    dashboardModel.current = {
      ...workingDashboardModel(),
      overviewStatus: "error",
      overviewErrorMessage: "overview unavailable",
    };

    const { container } = render(<HomeDashboard />);

    expect(
      screen.getByRole("heading", { name: "Unable to load the home overview" })
    ).toBeInTheDocument();
    expect(screen.getByText("overview unavailable")).toBeInTheDocument();
    expect(screen.getByText("Draft the launch post")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="home-kpi-strip"]')).toBeNull();
    expect(container.querySelector('[data-slot="home-system"]')).toBeNull();
    // A failed read leaves no placeholder that would wait forever.
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(screen.queryByText("When agents were busy")).not.toBeInTheDocument();
    expect(screen.queryByText("Usage & cost")).not.toBeInTheDocument();
  });

  it("Should offer session, Loop, and Always-on starts in First run without Task creation", () => {
    const { container } = render(<HomeFirstRun workspaceName="compozy" />);

    expect(screen.getByText("No agent work yet in compozy")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Start a session" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Run a Loop" })).toHaveAttribute("href", "/loops");
    expect(screen.getByRole("link", { name: "Set up an Always-on agent" })).toHaveAttribute(
      "href",
      "/agents"
    );
    expect(container.querySelector('a[href*="/tasks"]')).toBeNull();
    expect(screen.queryByText(/task/i)).not.toBeInTheDocument();
  });
});
