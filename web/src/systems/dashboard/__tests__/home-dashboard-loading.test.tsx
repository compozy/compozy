// Suite: home dashboard loading shapes
// Invariant: a Home zone whose read has not answered shows its loading shape under one named busy
// region and never claims a zero or an empty list; a read that already has data keeps the loaded
// zone through a refetch. A first task starts only after the person confirms what it reads, and
// one confirmation gives one run (UT-035).
// Boundary IN: the overview's loading and error branches, first-run CTAs, the first task against
// its daemon routes, and the zones that read on their own.
// Boundary OUT: query composition and scope isolation (use-home-dashboard.test.tsx), and the
// automation editor that reviews a routine.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { statusFixture } from "@/systems/status/mocks";

import type { HomeDashboardModel } from "../hooks/use-home-dashboard";
import { buildHomeSystemModel } from "../lib/home-system";
import type {
  FirstTaskCatalog,
  FirstTaskRun,
  HomeActivityEvent,
  HomeRunCardModel,
  StartFirstTaskRequest,
} from "../types";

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

const openForAgent = vi.hoisted(() => vi.fn());
vi.mock("@/systems/session/hooks/use-session-create", async importOriginal => {
  const actual =
    await importOriginal<typeof import("@/systems/session/hooks/use-session-create")>();
  return {
    ...actual,
    useSessionCreateActions: () => ({ openForAgent }),
  };
});

vi.mock("../components/first-run/first-task-routine-editor", () => ({
  FirstTaskRoutineEditor: ({ suggestion }: { suggestion: { payload: { name: string } } }) => (
    <div role="dialog">{suggestion.payload.name}</div>
  ),
}));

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
const { firstProjectTaskFixtures, firstTextTaskFixtures, makeFirstTaskCatalog, makeFirstTaskRun } =
  await import("../mocks/first-task-fixtures");
const { automationSuggestionFixtures } = await import("@/systems/automation/mocks");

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
    showsFirstRun: false,
    firstRunTarget: null,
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
    const { container } = render(<HomeFirstRun target={null} workspaceName="compozy" />);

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

const server = setupServer();

let projects = 0;

/** The daemon routes of first tasks, and what Home sent to them. Each case has its own project. */
function firstTaskDaemon(
  catalogFor: (provider: string | null) => FirstTaskCatalog | Response = () =>
    makeFirstTaskCatalog()
) {
  projects += 1;
  const workspace = `ws-first-${projects}`;
  const starts: StartFirstTaskRequest[] = [];
  const daemon = {
    workspace,
    starts,
    /** What the run reads answer. A start answers the same run in progress. */
    run: makeFirstTaskRun({ workspace_id: workspace }) as FirstTaskRun,
    refuse: null as (() => Response) | null,
  };
  server.use(
    http.get("*/api/providers", () =>
      HttpResponse.json({
        providers: [
          { name: "claude", display_name: "Claude Code", auth_status: { state: "authenticated" } },
          { name: "codex", display_name: "Codex", auth_status: { state: "authenticated" } },
        ],
      })
    ),
    http.get("*/api/first-tasks", ({ request }) => {
      const answer = catalogFor(new URL(request.url).searchParams.get("provider"));
      return answer instanceof Response ? answer : HttpResponse.json(answer);
    }),
    http.post("*/api/first-tasks/runs", async ({ request }) => {
      const body = (await request.json()) as StartFirstTaskRequest;
      starts.push(body);
      if (daemon.refuse) return daemon.refuse();
      const { result: _result, ...run } = daemon.run;
      return HttpResponse.json({ ...run, state: "running" }, { status: 202 });
    }),
    http.get("*/api/first-tasks/runs/:id", () => HttpResponse.json(daemon.run))
  );
  return daemon;
}

function renderFirstRun(workspace: string, projectName: string | null = "launch") {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const onAddProject = vi.fn();
  const view = render(
    <QueryClientProvider client={client}>
      <HomeFirstRun
        onAddProject={onAddProject}
        target={{ scope: { profile: "default", workspace }, projectName }}
        workspaceName={projectName}
      />
    </QueryClientProvider>
  );
  return { ...view, onAddProject };
}

async function openTask(user: ReturnType<typeof userEvent.setup>, goal: RegExp, task: RegExp) {
  await user.click(await screen.findByRole("radio", { name: goal }));
  await user.click(screen.getByRole("button", { name: task }));
  return await screen.findByTestId("home-first-task-preview");
}

const runButton = () => screen.getByTestId("home-first-task-run");

describe("First task of Home [UT-035]", () => {
  beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
  beforeEach(() => openForAgent.mockClear());
  afterEach(() => server.resetHandlers());
  afterAll(() => server.close());

  it("Should go from the goal to a result and a routine, and start only after the confirmation", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    daemon.run = makeFirstTaskRun({ state: "done", result: "It sells tickets." });
    server.use(
      http.post("*/api/first-tasks/runs/:id/routine", () =>
        HttpResponse.json({ suggestion: automationSuggestionFixtures[0] })
      )
    );
    renderFirstRun(daemon.workspace);

    await user.click(await screen.findByRole("radio", { name: /Understand a project/ }));
    expect(
      within(screen.getByRole("region", { name: "Understand a project" })).getAllByRole("button")
    ).toHaveLength(3);
    await user.click(screen.getByRole("button", { name: /Project overview/ }));

    const preview = await screen.findByTestId("home-first-task-preview");
    expect(await within(preview).findByText("Claude Code · claude-sonnet-5")).toBeVisible();
    expect(preview).toHaveTextContent(
      "This run uses your provider credits. It cannot change your files."
    );
    await user.click(screen.getByRole("button", { name: "Show the files" }));
    expect(screen.getByText("README.md")).toBeVisible();
    expect(screen.getByText("src/main.ts")).toBeVisible();
    expect(daemon.starts).toHaveLength(0);

    await user.dblClick(runButton());
    expect(await screen.findByText("It sells tickets.")).toBeVisible();
    expect(daemon.starts).toHaveLength(1);
    expect(daemon.starts[0]).toMatchObject({
      workspace: daemon.workspace,
      task_id: "project-overview",
      preview_id: "preview-project-overview",
      provider: "claude",
      model: "claude-sonnet-5",
      locale: "en",
    });
    expect(daemon.starts[0]).not.toHaveProperty("input");

    await user.click(screen.getByRole("button", { name: "Make it a routine" }));
    expect(await screen.findByRole("dialog")).toHaveTextContent(
      automationSuggestionFixtures[0].payload.name
    );
  });

  it("Should continue in a session of the same project", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    daemon.run = makeFirstTaskRun({ state: "done", result: "It sells tickets." });
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Project overview/);
    await user.click(runButton());

    await user.click(await screen.findByRole("button", { name: "Continue in a session" }));
    expect(openForAgent).toHaveBeenCalledWith(
      "",
      expect.objectContaining({ workspaceId: daemon.workspace, profile: "default" })
    );
  });

  it("Should send only the pasted text, and wait for it", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    renderFirstRun(daemon.workspace);
    const preview = await openTask(user, /Organize my work/, /Summarize text/);

    expect(preview).toHaveTextContent("Only the text below. It cannot open any file.");
    expect(runButton()).toBeDisabled();
    await user.type(screen.getByRole("textbox", { name: "Text" }), "Call the printer");
    await user.click(runButton());
    await waitFor(() => expect(daemon.starts).toHaveLength(1));
    expect(daemon.starts[0]).toMatchObject({
      task_id: "text-to-summary",
      input: "Call the printer",
    });
  });

  it("Should show the present starts after a skip, also on the next visit", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    const first = renderFirstRun(daemon.workspace);

    await user.click(await screen.findByRole("button", { name: "Skip" }));
    expect(screen.getByRole("button", { name: "Start a session" })).toBeVisible();
    expect(screen.queryByRole("radiogroup")).not.toBeInTheDocument();
    first.unmount();

    renderFirstRun(daemon.workspace);
    expect(screen.getByText("No agent work yet in launch")).toBeVisible();
    expect(daemon.starts).toHaveLength(0);
  });

  it("Should show an interrupted run and start again only when the person asks", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    daemon.run = makeFirstTaskRun({ state: "interrupted" });
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Project overview/);
    await user.click(runButton());

    expect(await screen.findByText("The task was interrupted")).toBeVisible();
    expect(screen.queryByRole("button", { name: "Make it a routine" })).not.toBeInTheDocument();
    expect(daemon.starts).toHaveLength(1);

    await user.click(screen.getByRole("button", { name: "Try again" }));
    await waitFor(() => expect(daemon.starts).toHaveLength(2));
    expect(daemon.starts[1]?.idempotency_key).not.toBe(daemon.starts[0]?.idempotency_key);
  });

  it("Should offer only tasks with pasted text without a project, and a way to add one", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon(() =>
      makeFirstTaskCatalog({ workspace: "@user", tasks: firstTextTaskFixtures })
    );
    const { onAddProject } = renderFirstRun(daemon.workspace, null);

    expect(await screen.findAllByRole("radio")).toHaveLength(2);
    expect(screen.queryByRole("radio", { name: /Understand a project/ })).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Add a project" }));
    expect(onAddProject).toHaveBeenCalledOnce();
  });

  it("Should refuse a provider without a read-only mode and offer the one that has it", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon(provider =>
      provider === "claude"
        ? makeFirstTaskCatalog()
        : makeFirstTaskCatalog({
            provider: "codex",
            model: "gpt-5.6-sol",
            read_only_supported: false,
            alternate_providers: ["claude"],
          })
    );
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Project overview/);

    expect(await screen.findByText("Codex cannot run in read-only mode")).toBeVisible();
    expect(runButton()).toBeDisabled();

    await user.click(screen.getByRole("button", { name: "Use Claude Code" }));
    await waitFor(() => expect(runButton()).toBeEnabled());
    expect(screen.queryByText("Codex cannot run in read-only mode")).not.toBeInTheDocument();
    expect(daemon.starts).toHaveLength(0);
    await user.click(runButton());
    await waitFor(() => expect(daemon.starts[0]).toMatchObject({ provider: "claude" }));
  });

  it("Should show what changed after a refused preview and ask for a new confirmation", async () => {
    const user = userEvent.setup();
    let changed = false;
    const daemon = firstTaskDaemon(() =>
      changed
        ? makeFirstTaskCatalog({
            tasks: [
              {
                ...firstProjectTaskFixtures[0],
                reads: [...firstProjectTaskFixtures[0].reads, "docs/plan.md"],
                preview_id: "preview-new",
              },
            ],
          })
        : makeFirstTaskCatalog()
    );
    daemon.refuse = () => {
      changed = true;
      return HttpResponse.json(
        { error: "The preview changed", code: "first_task_preview_changed" },
        { status: 409 }
      );
    };
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Project overview/);
    await user.click(runButton());

    expect(await screen.findByText("The preview changed after you opened this task")).toBeVisible();
    expect(screen.getByRole("button", { name: "Hide the files" })).toBeVisible();
    const added = screen.getByText("docs/plan.md").closest("li");
    expect(added).toHaveTextContent("New");
    expect(screen.getByText("README.md").closest("li")).not.toHaveTextContent("New");
    expect(daemon.starts).toHaveLength(1);

    daemon.refuse = null;
    await user.click(runButton());
    await waitFor(() => expect(daemon.starts).toHaveLength(2));
    expect(daemon.starts[1]).toMatchObject({ preview_id: "preview-new" });
  });

  it("Should say why a task without a preview cannot start", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon(() =>
      makeFirstTaskCatalog({
        tasks: [
          {
            ...firstProjectTaskFixtures[2],
            preview_id: "",
            reads: [],
            notice: "No tracked file has an open note.",
          },
        ],
      })
    );
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Open notes in the code/);

    expect(screen.getByText("No tracked file has an open note.")).toBeVisible();
    expect(runButton()).toBeDisabled();
  });

  it("Should show the run in progress when a second start arrives", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    daemon.refuse = () =>
      HttpResponse.json(
        { error: "A task runs", code: "first_task_running", details: { run_id: "first-run-1" } },
        { status: 409 }
      );
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Next steps/);
    await user.click(runButton());

    expect(await screen.findByText("Reading the project files")).toBeVisible();
    expect(screen.getByRole("heading", { name: "Project overview" })).toBeVisible();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled();
  });

  it.each([
    ["a lost answer", () => HttpResponse.error()],
    [
      "an answer of a gateway",
      () => new HttpResponse("<html>Gateway timeout</html>", { status: 504 }),
    ],
    [
      "a gateway answer in JSON without a code of the daemon",
      () => HttpResponse.json({ message: "upstream timed out" }, { status: 408 }),
    ],
    [
      "a timeout of a gateway that has a code",
      () =>
        HttpResponse.json(
          { error: "upstream timed out", code: "upstream_timeout" },
          { status: 408 }
        ),
    ],
    [
      "a refusal with a code that the daemon does not use for a start",
      () => HttpResponse.json({ error: "Slow down", code: "rate_limited" }, { status: 429 }),
    ],
    [
      "a server error that can hide a run in progress",
      () =>
        HttpResponse.json(
          { error: "First tasks are not available", code: "service_unavailable" },
          { status: 503 }
        ),
    ],
  ])("Should repeat the same confirmation after %s", async (_name, answer) => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    daemon.refuse = answer;
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Project overview/);
    await user.click(runButton());
    expect(await screen.findByText("Couldn't start the task")).toBeVisible();

    daemon.refuse = null;
    await waitFor(() => expect(runButton()).toBeEnabled());
    await user.click(runButton());
    await waitFor(() => expect(daemon.starts).toHaveLength(2));
    expect(daemon.starts[1]?.idempotency_key).toBe(daemon.starts[0]?.idempotency_key);
  });

  it("Should ask for a new confirmation after the daemon refuses the start", async () => {
    const user = userEvent.setup();
    const daemon = firstTaskDaemon();
    daemon.refuse = () =>
      HttpResponse.json({ error: "A task runs", code: "first_task_running" }, { status: 409 });
    renderFirstRun(daemon.workspace);
    await openTask(user, /Understand a project/, /Project overview/);
    await user.click(runButton());
    expect(await screen.findByText("Couldn't start the task")).toBeVisible();

    daemon.refuse = null;
    await waitFor(() => expect(runButton()).toBeEnabled());
    await user.click(runButton());
    await waitFor(() => expect(daemon.starts).toHaveLength(2));
    expect(daemon.starts[1]?.idempotency_key).not.toBe(daemon.starts[0]?.idempotency_key);
  });

  it("Should offer Retry and the present starts when the tasks cannot load", async () => {
    const user = userEvent.setup();
    let fails = true;
    const daemon = firstTaskDaemon(() =>
      fails
        ? HttpResponse.json({ error: "First tasks are off", code: "internal" }, { status: 500 })
        : makeFirstTaskCatalog()
    );
    renderFirstRun(daemon.workspace);

    expect(await screen.findByRole("alert")).toHaveTextContent("Couldn't load the first tasks");
    expect(screen.getByRole("button", { name: "Start a session" })).toBeVisible();
    fails = false;
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("radio", { name: /Understand a project/ })).toBeVisible();
  });
});
