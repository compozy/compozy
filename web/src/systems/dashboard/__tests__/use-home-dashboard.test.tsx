// Suite: home dashboard model
// Invariant: dashboard sections expose current scoped data without hidden-window refresh work.
// Boundary IN: dashboard query composition, liveness, and derived view state.
// Boundary OUT: card rendering and Loop/session transport behavior, owned by their domain suites.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { StatusPayload } from "@/systems/status";
import { runtimeIdentityFixture, statusFixture } from "@/systems/status/mocks";

import { makeEmptyHomeOverview, makeHomeOverview } from "../mocks/fixtures";
import type { HomeNeedsYouModel, HomeOverview, HomeWorkingNowModel } from "../types";

const liveFreshness = () => ({ ...makeEmptyHomeOverview().freshness, has_live_work: true });
const oneRunCompleted = () => ({ runs_completed: 1, runs_failed: 0, sessions_finished: 0 });
const oneSessionFinished = () => ({ runs_completed: 0, runs_failed: 0, sessions_finished: 1 });
const busyPulse = () => ({
  ...makeEmptyHomeOverview().pulse,
  buckets: [{ weekday: 2, hour: 14, events: 3 }],
});

const emptyWorkingNow = (): HomeWorkingNowModel => ({
  sessions: [],
  loops: [],
  cards: [],
  total: 0,
  sessionCount: 0,
  loopCount: 0,
  sessionsKnown: true,
  loopsKnown: true,
  status: "ready",
  errorMessage: null,
  retry: vi.fn(),
});

const emptyNeedsYou = (): HomeNeedsYouModel => ({
  items: [],
  total: 0,
  hasMoreTotal: false,
  snapshot: "snap-home-1",
  status: "ready",
  errorMessage: null,
});

const getHomeOverview = vi.fn();
const getHomeActivity = vi.fn();
const getHomeLoopExecutionsSummary = vi.fn();
const getHomeFinishedSessionsSummary = vi.fn();
const fetchStatus = vi.fn();
const fetchRuntimeIdentity = vi.fn();
const useHomeLive = vi.fn();
const useHomeWorkingNow = vi.fn();
const useHomeNeedsYou = vi.fn();
const profileScope = vi.hoisted(() => ({
  aggregate: false,
  params: { profile: "default" } as { profile: string } | { all_profiles: true },
}));

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({
      aggregate: profileScope.aggregate,
      destination: "default",
      params: profileScope.params,
    }),
  };
});

vi.mock("../hooks/use-home-live", () => ({
  useHomeLive: (options: unknown) => useHomeLive(options),
}));

vi.mock("../hooks/use-home-working-now", () => ({
  useHomeWorkingNow: (...args: unknown[]) => useHomeWorkingNow(...args),
}));

vi.mock("../hooks/use-home-needs-you", () => ({
  useHomeNeedsYou: (...args: unknown[]) => useHomeNeedsYou(...args),
}));

vi.mock("../adapters/overview-api", async importOriginal => {
  const actual = await importOriginal<typeof import("../adapters/overview-api")>();
  return {
    ...actual,
    getHomeOverview: (...args: Parameters<typeof actual.getHomeOverview>) =>
      getHomeOverview(...args),
    getHomeActivity: (...args: Parameters<typeof actual.getHomeActivity>) =>
      getHomeActivity(...args),
  };
});

vi.mock("../adapters/home-summary-api", async importOriginal => {
  const actual = await importOriginal<typeof import("../adapters/home-summary-api")>();
  return {
    ...actual,
    getHomeLoopExecutionsSummary: (
      ...args: Parameters<typeof actual.getHomeLoopExecutionsSummary>
    ) => getHomeLoopExecutionsSummary(...args),
    getHomeFinishedSessionsSummary: (
      ...args: Parameters<typeof actual.getHomeFinishedSessionsSummary>
    ) => getHomeFinishedSessionsSummary(...args),
  };
});

// The home dir now flows from the awaited daemon status query, not a client store,
// so drive it through the real status adapter.
vi.mock("@/systems/status/adapters/daemon-api", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/status/adapters/daemon-api")>();
  return {
    ...actual,
    fetchStatus: (...args: Parameters<typeof actual.fetchStatus>) => fetchStatus(...args),
    fetchRuntimeIdentity: (...args: Parameters<typeof actual.fetchRuntimeIdentity>) =>
      fetchRuntimeIdentity(...args),
  };
});

const activeWorkspaceState = {
  activeWorkspace: { id: "ws-home", root_dir: "/Users/tester", name: "home" } as unknown,
  activeWorkspaceId: "ws-home",
  runtimeWorkspaceId: "ws-home",
  dataScope: { kind: "all" } as
    | { kind: "all" }
    | { kind: "user" }
    | { kind: "project"; workspaceId: string },
  focus: { kind: "project", workspaceId: "ws-home" },
  pending: false,
  rememberedWorkspace: { id: "ws-home", root_dir: "/Users/tester", name: "home" },
  registeredWorkspaces: [
    { id: "ws-home", root_dir: "/Users/tester", name: "home" },
    { id: "ws-proj", root_dir: "/Users/tester/dev/proj", name: "proj" },
  ],
  isLoading: false,
};

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: () => activeWorkspaceState,
}));

import { firstRunProgressStore, firstRunScopeKey } from "../hooks/first-run-progress-store";
import { homePrefsStore } from "../hooks/use-home-prefs-store";
import { useHomeDashboard } from "../hooks/use-home-dashboard";
import { localDayKey, localTimeZone } from "../lib/home-summaries";
import { buildHomeSystemModel } from "../lib/home-system";

function wrapper() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

describe("useHomeDashboard", () => {
  beforeEach(() => {
    homePrefsStore.trigger.usageWindowSelected({ usageWindow: 30 });
    homePrefsStore.trigger.systemPanelClosed();
    getHomeOverview.mockReset();
    getHomeActivity.mockReset();
    getHomeLoopExecutionsSummary.mockReset();
    getHomeFinishedSessionsSummary.mockReset();
    useHomeLive.mockReset();
    useHomeWorkingNow.mockReset();
    useHomeNeedsYou.mockReset();
    getHomeActivity.mockResolvedValue([]);
    getHomeLoopExecutionsSummary.mockResolvedValue({ days: [] });
    getHomeFinishedSessionsSummary.mockResolvedValue({ days: [] });
    useHomeWorkingNow.mockReturnValue(emptyWorkingNow());
    useHomeNeedsYou.mockReturnValue(emptyNeedsYou());
    fetchRuntimeIdentity.mockReset();
    fetchRuntimeIdentity.mockResolvedValue(runtimeIdentityFixture);
    fetchStatus.mockReset();
    fetchStatus.mockResolvedValue({
      ...statusFixture,
      daemon: { ...statusFixture.daemon, user_home_dir: "/Users/tester" },
    });
    activeWorkspaceState.activeWorkspace = {
      id: "ws-home",
      root_dir: "/Users/tester",
      name: "home",
    };
    activeWorkspaceState.activeWorkspaceId = "ws-home";
    activeWorkspaceState.runtimeWorkspaceId = "ws-home";
    activeWorkspaceState.dataScope = { kind: "all" };
    activeWorkspaceState.isLoading = false;
    profileScope.aggregate = false;
    profileScope.params = { profile: "default" };
  });

  it("Should read User-scope Home through @user, never the whole-system aggregate", async () => {
    activeWorkspaceState.activeWorkspace = undefined;
    activeWorkspaceState.activeWorkspaceId = "";
    activeWorkspaceState.runtimeWorkspaceId = "";
    activeWorkspaceState.dataScope = { kind: "user" };
    getHomeOverview.mockResolvedValue(makeHomeOverview());

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));

    expect(result.current.scope.workspaceParam).toBe("@user");
    expect(result.current.scope.loopTarget).toEqual({ kind: "workspace", workspaceId: "@user" });
    expect(result.current.scope.summaryScope).toEqual({ workspace_id: ["@user"] });
    expect(result.current.activeWorkspaceName).toBe("User");
    for (const [filter] of getHomeOverview.mock.calls) {
      expect(filter).toMatchObject({ workspace: "@user" });
    }
    for (const [filter] of getHomeActivity.mock.calls) {
      expect(filter).toMatchObject({ workspace_id: "@user" });
    }
    const expectedTz = localTimeZone();
    expect(getHomeLoopExecutionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({
        scope: { workspace_id: ["@user"] },
        tz: expectedTz,
      }),
      expect.anything()
    );
    expect(getHomeFinishedSessionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({
        scope: { workspace_id: ["@user"] },
        tz: expectedTz,
      }),
      expect.anything()
    );
  });

  // W-22: Home under All projects reads the explicit overview, Loop, and summary aggregates,
  // never the omission (which is User-only), and its header names All projects.
  it("Should read every project under All projects through the explicit aggregates", async () => {
    getHomeOverview.mockResolvedValue(makeHomeOverview());

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    expect(result.current.overviewStatus).toBe("loading");

    await waitFor(() => {
      expect(result.current.overviewStatus).toBe("ready");
    });
    expect(result.current.scope.workspaceParam).toBe("");
    expect(result.current.scope.loopTarget).toEqual({
      kind: "aggregate",
      params: { all_workspaces: true },
    });
    expect(result.current.scope.summaryScope).toEqual({ all_workspaces: true });
    expect(result.current.activeWorkspaceName).toBe("All projects");
    expect(result.current.agents.workspaceId).toBe("ws-home");
    expect(getHomeOverview).toHaveBeenCalledWith(
      expect.objectContaining({ allWorkspaces: true, usageWindow: 30 }),
      expect.anything()
    );
    expect(getHomeLoopExecutionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({ scope: { all_workspaces: true } }),
      expect.anything()
    );
    expect(getHomeFinishedSessionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({ scope: { all_workspaces: true } }),
      expect.anything()
    );
    for (const [filter] of getHomeOverview.mock.calls) {
      expect(filter).not.toHaveProperty("workspace");
    }
    expect(result.current.notificationScope).toEqual({
      profile: "default",
      receipt_profile: "default",
      surface: "bell",
    });
    // Working-now and Needs-you cards name their projects from the registered catalog.
    const expectedNames = new Map([
      ["ws-home", "home"],
      ["ws-proj", "proj"],
    ]);
    const [, , workingNowNames] = useHomeWorkingNow.mock.calls.at(-1) ?? [];
    const [, , needsYouNames] = useHomeNeedsYou.mock.calls.at(-1) ?? [];
    expect(workingNowNames).toEqual(expectedNames);
    expect(needsYouNames).toEqual(expectedNames);
  });

  it.each([false, true])(
    "Should pass liveEnabled=%s to the Home subscription and live hooks after scope settles",
    async liveEnabled => {
      getHomeOverview.mockResolvedValue(makeHomeOverview());

      const { result, rerender } = renderHook(
        (live: boolean) => useHomeDashboard({ liveEnabled: live }),
        {
          wrapper: wrapper(),
          initialProps: liveEnabled,
        }
      );
      if (!liveEnabled) {
        expect(getHomeOverview).not.toHaveBeenCalled();
        expect(getHomeActivity).not.toHaveBeenCalled();
        expect(getHomeLoopExecutionsSummary).not.toHaveBeenCalled();
        expect(getHomeFinishedSessionsSummary).not.toHaveBeenCalled();
        rerender(true);
      }
      await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));
      rerender(liveEnabled);
      expect(result.current.overviewStatus).toBe("ready");

      // The stream carries the same lens as the reads beside it, so the feed and
      // the list can never disagree about which owners are in view.
      expect(useHomeLive).toHaveBeenLastCalledWith({
        workspaceId: "",
        scope: { profile: "default" },
        enabled: liveEnabled,
      });
      expect(useHomeWorkingNow).toHaveBeenLastCalledWith(
        expect.objectContaining({ workspaceParam: "" }),
        liveEnabled,
        expect.any(Map)
      );
      expect(useHomeNeedsYou).toHaveBeenLastCalledWith(
        expect.objectContaining({ workspaceParam: "" }),
        liveEnabled,
        expect.any(Map)
      );
    }
  );

  it("Should carry the aggregate profile lens through every dashboard read", async () => {
    profileScope.aggregate = true;
    profileScope.params = { all_profiles: true };
    getHomeOverview.mockResolvedValue(makeHomeOverview());

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));

    expect(getHomeOverview).toHaveBeenCalledWith(
      expect.objectContaining({ allProfiles: true }),
      expect.anything()
    );
    expect(getHomeActivity).toHaveBeenCalledWith(
      expect.objectContaining({ all_profiles: true }),
      expect.anything()
    );
    expect(getHomeLoopExecutionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({ profileScope: { all_profiles: true } }),
      expect.anything()
    );
    expect(getHomeFinishedSessionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({ profileScope: { all_profiles: true } }),
      expect.anything()
    );
    expect(useHomeLive).toHaveBeenLastCalledWith({
      workspaceId: "",
      scope: { all_profiles: true },
      enabled: true,
    });
    expect(result.current.profileAggregate).toBe(true);
  });

  it("Should never issue a global overview, activity, or summary read for a project workspace on first mount", async () => {
    // Workspace-isolation guard: the queries stay scoped to the selected project so
    // the daemon never sees an undefined-workspace read during mount.
    activeWorkspaceState.activeWorkspace = {
      id: "ws-proj",
      root_dir: "/Users/tester/dev/proj",
      name: "proj",
    };
    activeWorkspaceState.activeWorkspaceId = "ws-proj";
    activeWorkspaceState.runtimeWorkspaceId = "ws-proj";
    activeWorkspaceState.dataScope = { kind: "project", workspaceId: "ws-proj" };
    getHomeOverview.mockResolvedValue(makeHomeOverview());

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => {
      expect(result.current.overviewStatus).toBe("ready");
    });

    for (const [filter] of getHomeOverview.mock.calls) {
      expect(filter).toMatchObject({ workspace: "ws-proj" });
    }
    for (const [filter] of getHomeActivity.mock.calls) {
      expect(filter).toMatchObject({ workspace_id: "ws-proj", profile: "default" });
    }
    expect(getHomeLoopExecutionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({ scope: { workspace_id: ["ws-proj"] } }),
      expect.anything()
    );
    expect(getHomeFinishedSessionsSummary).toHaveBeenCalledWith(
      expect.objectContaining({ scope: { workspace_id: ["ws-proj"] } }),
      expect.anything()
    );
    expect(getHomeOverview).not.toHaveBeenCalledWith(
      expect.objectContaining({ workspace: undefined }),
      expect.anything()
    );
    expect(getHomeActivity).not.toHaveBeenCalledWith(
      expect.objectContaining({ workspace_id: undefined }),
      expect.anything()
    );
    expect(result.current.scope.workspaceParam).toBe("ws-proj");
  });

  it("Should report no work only when every overview, live, Needs you, and summary counter is zero", async () => {
    getHomeOverview.mockResolvedValue(makeEmptyHomeOverview());

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    expect(result.current.hasNoWork).toBe(false);

    await waitFor(() => {
      expect(result.current.overviewStatus).toBe("ready");
      expect(result.current.outcomesStatus).toBe("ready");
      expect(result.current.finishedToday.loading).toBe(false);
    });
    expect(result.current.hasNoWork).toBe(true);
    expect(result.current.showsFirstRun).toBe(true);
  });

  // The telemetry counts a first task, and its result must not give way to the zones.
  it("Should keep the first run while the person has a first task, even when the overview has work", async () => {
    getHomeOverview.mockResolvedValue(makeHomeOverview());
    const scopeKey = firstRunScopeKey({ profile: "default", workspace: "ws-home" });

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));
    expect(result.current.firstRunTarget?.scope).toEqual({
      profile: "default",
      workspace: "ws-home",
    });
    expect(result.current.showsFirstRun).toBe(false);

    act(() => firstRunProgressStore.trigger.runStarted({ scopeKey, run: { id: "first-run-1" } }));
    expect(result.current.showsFirstRun).toBe(true);

    act(() => firstRunProgressStore.trigger.completed({ scopeKey }));
    expect(result.current.showsFirstRun).toBe(false);
  });

  it.each([
    ["live work is flagged on overview", makeEmptyHomeOverview({ freshness: liveFreshness() })],
    ["a Loop step closed today", makeEmptyHomeOverview({ today: oneRunCompleted() })],
    ["a session finished today", makeEmptyHomeOverview({ today: oneSessionFinished() })],
    ["the pulse recorded events outside today", makeEmptyHomeOverview({ pulse: busyPulse() })],
  ])("Should keep the dashboard when %s", async (_case, overview) => {
    getHomeOverview.mockResolvedValue(overview);

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));
    expect(result.current.hasNoWork).toBe(false);
  });

  it("Should keep the dashboard when Needs you or Working now has live items", async () => {
    getHomeOverview.mockResolvedValue(makeEmptyHomeOverview());
    useHomeNeedsYou.mockReturnValue({ ...emptyNeedsYou(), total: 1 });

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => {
      expect(result.current.overviewStatus).toBe("ready");
      expect(result.current.outcomesStatus).toBe("ready");
    });
    expect(result.current.hasNoWork).toBe(false);
  });

  // Home shows its zones on this answer, so the slow overview does not hold them back. A fresh
  // install gives no such answer and keeps one loading shape until the overview names it.
  it.each([
    {
      source: "Needs you",
      arrange: () => useHomeNeedsYou.mockReturnValue({ ...emptyNeedsYou(), total: 1 }),
      seen: true,
    },
    {
      source: "Working now",
      arrange: () => useHomeWorkingNow.mockReturnValue({ ...emptyWorkingNow(), total: 1 }),
      seen: true,
    },
    {
      source: "the sessions finished today",
      arrange: () =>
        getHomeFinishedSessionsSummary.mockResolvedValue({
          days: [{ date: localDayKey(new Date()), finished: 2 }],
        }),
      seen: true,
    },
    { source: "no other read", arrange: () => undefined, seen: false },
  ])(
    "Should report work from $source while the overview is still out",
    async ({ arrange, seen }) => {
      getHomeOverview.mockReturnValue(new Promise<HomeOverview>(() => {}));
      arrange();

      const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
      await waitFor(() => {
        expect(result.current.outcomesStatus).toBe("ready");
        expect(result.current.finishedToday.loading).toBe(false);
      });

      expect(result.current.overviewStatus).toBe("loading");
      expect(result.current.hasNoWork).toBe(false);
      expect(result.current.hasSeenWork).toBe(seen);
    }
  );

  it("Should surface an error status with the adapter message", async () => {
    getHomeOverview.mockRejectedValue(new Error("daemon unavailable"));

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => {
      expect(result.current.overviewStatus).toBe("error");
    });
    expect(result.current.overviewErrorMessage).toBe("daemon unavailable");
  });

  // Switching the usage window re-keys the overview read; the page keeps what it shows rather
  // than blanking into its loading shape for a change that only moves one chart.
  it("Should keep the last overview on screen while another usage window loads", async () => {
    const thirtyDays = makeHomeOverview();
    getHomeOverview.mockResolvedValueOnce(thirtyDays);

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));

    let finishSevenDays: (overview: HomeOverview) => void = () => {};
    getHomeOverview.mockReturnValueOnce(
      new Promise<HomeOverview>(resolve => {
        finishSevenDays = resolve;
      })
    );
    act(() => homePrefsStore.trigger.usageWindowSelected({ usageWindow: 7 }));

    await waitFor(() => expect(getHomeOverview).toHaveBeenCalledTimes(2));
    expect(result.current.overviewStatus).toBe("ready");
    expect(result.current.overview).toBe(thirtyDays);

    const sevenDays = makeHomeOverview({ usage: { ...thirtyDays.usage, window_days: 7 } });
    await act(async () => finishSevenDays(sevenDays));
    await waitFor(() => expect(result.current.overview).toBe(sevenDays));
  });

  it("Should not carry an overview into another project while its read loads", async () => {
    getHomeOverview.mockResolvedValueOnce(makeHomeOverview());

    const { result, rerender } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.overviewStatus).toBe("ready"));

    getHomeOverview.mockReturnValueOnce(new Promise<HomeOverview>(() => {}));
    activeWorkspaceState.activeWorkspace = {
      id: "ws-proj",
      root_dir: "/Users/tester/dev/proj",
      name: "proj",
    };
    activeWorkspaceState.runtimeWorkspaceId = "ws-proj";
    activeWorkspaceState.dataScope = { kind: "project", workspaceId: "ws-proj" };
    rerender();

    await waitFor(() => expect(getHomeOverview).toHaveBeenCalledTimes(2));
    expect(result.current.overviewStatus).toBe("loading");
    expect(result.current.overview).toBeUndefined();
  });

  it("Should hold the system row loading until the daemon status answers", async () => {
    getHomeOverview.mockResolvedValue(makeHomeOverview());

    const { result } = renderHook(() => useHomeDashboard(), { wrapper: wrapper() });
    expect(result.current.systemLoading).toBe(true);

    await waitFor(() => expect(result.current.systemLoading).toBe(false));
    expect(result.current.system.tiles.length).toBeGreaterThan(0);
  });
});

describe("buildHomeSystemModel", () => {
  type StatusProvider = NonNullable<StatusPayload["providers"]>[number];
  const provider = (name: string, state: string, facts: Partial<StatusProvider> = {}) =>
    ({ name, state, enabled: true, in_use: true, unverified: false, ...facts }) as StatusProvider;

  it("Should stay not-normal and list no tiles before the daemon status loads", () => {
    const model = buildHomeSystemModel(undefined, {
      hookRunsToday: undefined,
      hookFailuresToday: undefined,
      retentionDays: undefined,
    });

    expect(model).toEqual({ allNormal: false, summary: "", tiles: [] });
  });

  it("Should flag an unready provider or failed hook and list Loop runner alongside daemon health", () => {
    const status: StatusPayload = {
      ...statusFixture,
      providers: [provider("claude", "authenticated"), provider("codex", "needs_login")],
    };
    const quiet = buildHomeSystemModel(
      { ...status, providers: [provider("claude", "authenticated")] },
      { hookRunsToday: 4, hookFailuresToday: 0, retentionDays: 0 }
    );
    const degraded = buildHomeSystemModel(status, {
      hookRunsToday: 4,
      hookFailuresToday: 2,
      retentionDays: 30,
    });

    expect(quiet.allNormal).toBe(true);
    expect(quiet.tiles.find(tile => tile.key === "retention")?.value).toBe("Forever");
    expect(quiet.tiles.find(tile => tile.key === "loop_executions")).toMatchObject({
      label: "Loop runner",
      value: "Ready",
      detail: "Idle",
      tone: "success",
    });
    expect(degraded.allNormal).toBe(false);
    expect(degraded.summary).toBe("Running for 2h 0m · 1 of 2 providers ready");
    expect(degraded.tiles.map(tile => tile.key)).toEqual([
      "daemon",
      "providers",
      "loop_executions",
      "automations",
      "hooks",
      "retention",
    ]);
    expect(degraded.tiles.find(tile => tile.key === "hooks")).toMatchObject({
      detail: "2 failed",
      tone: "warning",
    });
  });

  it("Should count only providers that are set up and warn only about a failed one in use", () => {
    const activity = { hookRunsToday: 0, hookFailuresToday: 0, retentionDays: 30 };
    const healthy = [
      provider("claude", "authenticated"),
      provider("local", "none", { in_use: false }),
      provider("codex", "unknown", { unverified: true }),
      provider("openrouter", "missing_credential", { in_use: false }),
      provider("grok", "missing_cli", { enabled: false }),
    ];

    const quiet = buildHomeSystemModel({ ...statusFixture, providers: healthy }, activity);
    const broken = buildHomeSystemModel(
      { ...statusFixture, providers: [...healthy, provider("vercel", "missing_credential")] },
      activity
    );
    const unchecked = buildHomeSystemModel(
      { ...statusFixture, providers: [provider("codex", "unknown", { unverified: true })] },
      activity
    );

    expect(quiet.allNormal).toBe(true);
    expect(quiet.tiles.find(tile => tile.key === "providers")).toMatchObject({
      value: "2 of 2 ready",
      detail: "claude · local",
      tone: "success",
    });
    expect(broken.allNormal).toBe(false);
    expect(broken.tiles.find(tile => tile.key === "providers")).toMatchObject({
      value: "2 of 3 ready",
      detail: "vercel · claude · local",
      tone: "warning",
    });
    expect(unchecked.allNormal).toBe(true);
    expect(unchecked.tiles.some(tile => tile.key === "providers")).toBe(false);
  });

  it("Should format the next run in the requested locale", () => {
    const nextFire = "2026-12-20T18:05:00Z";
    const model = buildHomeSystemModel(
      { ...statusFixture, automation: { ...statusFixture.automation, next_fire: nextFire } },
      { hookRunsToday: undefined, hookFailuresToday: undefined, retentionDays: undefined },
      "pt-BR"
    );
    const time = new Date(nextFire).toLocaleTimeString("pt-BR", {
      hour: "2-digit",
      minute: "2-digit",
    });

    expect(model.tiles.find(tile => tile.key === "automations")?.detail).toContain(time);
  });

  it("Should flag a paused Loop runner with its reason and summary", () => {
    const paused = buildHomeSystemModel(
      {
        ...statusFixture,
        providers: [provider("claude", "authenticated")],
        scheduler_pause: { paused: true, reason: "Maintenance window" },
      },
      { hookRunsToday: 1, hookFailuresToday: 0, retentionDays: 30 }
    );

    expect(paused.allNormal).toBe(false);
    expect(paused.summary).toContain("Loop runner paused");
    expect(paused.tiles.find(tile => tile.key === "loop_executions")).toMatchObject({
      label: "Loop runner",
      value: "Paused",
      detail: "Maintenance window",
      tone: "warning",
    });
  });

  it("Should flag stuck or orphaned Loop executions as warning tiles", () => {
    const stuck = buildHomeSystemModel(
      {
        ...statusFixture,
        providers: [provider("claude", "authenticated")],
        loop_executions: {
          status: "degraded",
          queue_depth_total: 2,
          oldest_queue_age_ms: 45_000,
          active_executions: 1,
          active_orphan_executions: 0,
          stuck_executions: [
            {
              age_ms: 120_000,
              execution_id: "exec-1",
              kind: "worker",
              loop_run_id: "lr-1",
              status: "running",
            },
          ],
        },
      },
      { hookRunsToday: 0, hookFailuresToday: 0, retentionDays: 30 }
    );

    expect(stuck.allNormal).toBe(false);
    expect(stuck.summary).toContain("1 stuck Loop step");
    expect(stuck.tiles.find(tile => tile.key === "loop_executions")).toMatchObject({
      label: "Loop runner",
      value: "Needs a look",
      detail: "1 stuck step",
      tone: "warning",
    });
  });
});
