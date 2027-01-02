// Suite: Automation detail page hook
// Invariants: one projection serves jobs and triggers; workspace boundaries and 404s map to
// explicit states; Run now, On/Off and Delete report through toasts without optimistic state;
// a delete that finds nothing is success; Back restores the listing search; the one-shot
// `edit=options` deep link opens the editor once and leaves the URL; only a linked action reads
// the heartbeat of its agent.
// Owning layer: useAutomationDetailPage, which binds the panel to TanStack Query and routing.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { toast } from "@compozy/ui";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  AutomationApiError,
  automationDetailSearchFrom,
  validateAutomationDetailSearch,
} from "@/systems/automation";
import { LoopsApiError } from "@/systems/loops";
import { lateOrdersJob } from "@/systems/automation/mocks/check-fixtures";
import {
  dependencyReviewJob,
  makeDetailJob,
  makeDetailRun,
  morningDigestJob,
  rerunDeliveryTrigger,
} from "@/systems/automation/mocks/detail-fixtures";
import {
  heartbeatActionsFixture,
  linkedActionJob,
} from "@/systems/automation/mocks/linked-action-fixtures";

beforeEach(() => {
  vi.spyOn(toast, "error").mockReturnValue("toast");
  vi.spyOn(toast, "success").mockReturnValue("toast");
});

const state = vi.hoisted(() => ({
  activeWorkspaceId: "ws_checkout_api" as string | null,
  navigate: vi.fn(),
  readJob: vi.fn(),
  readJobRuns: vi.fn(),
  job: { data: undefined as unknown, error: null as unknown, isLoading: false, isPending: false },
  trigger: {
    data: undefined as unknown,
    error: null as unknown,
    isLoading: false,
    isPending: false,
  },
  runs: [] as unknown[],
  loopError: null as unknown,
  useLoop: vi.fn(),
  update: vi.fn(),
  remove: vi.fn(),
  runNow: vi.fn(),
  openEdit: vi.fn(),
  checkTest: vi.fn(),
  discarded: vi.fn(),
  fetchHeartbeat: vi.fn(),
}));

vi.mock("@tanstack/react-router", () => ({ useNavigate: () => state.navigate }));
vi.mock("@/systems/os/hooks/use-window-live-data-enabled", () => ({
  useCurrentWindowLiveDataEnabled: () => true,
}));
vi.mock("@/systems/settings", () => ({
  useSettingsAutomation: () => ({
    data: { config: { timezone: "UTC" }, runtime: { available: true } },
  }),
}));
vi.mock("@/systems/workspace", async () => {
  const scope = () =>
    state.activeWorkspaceId
      ? { kind: "project", workspaceId: state.activeWorkspaceId }
      : { kind: "all" };
  return {
    ...(await import("@/systems/workspace/lib/destination")),
    ...(await import("@/systems/workspace/lib/workspace-scope-copy")),
    ...(await import("@/systems/workspace/lib/workspace-badge-identity")),
    toWorkspaceCommandSelectOptions: () => [],
    useActiveWorkspace: () => ({
      activeWorkspaceId: state.activeWorkspaceId,
      breadthMode: state.activeWorkspaceId ? "focused" : "all",
      dataScope: scope(),
      isLoading: false,
      workspaces: [{ id: "ws_checkout_api", name: "checkout-api" }],
    }),
    useWindowDataWorkspace: scope,
  };
});
vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useProfileReadScope: () => ({ destination: "default" }),
}));
vi.mock("@/systems/agent/adapters/agent-heartbeat-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-heartbeat-api")>()),
  fetchAgentHeartbeat: (...args: unknown[]) => state.fetchHeartbeat(...args),
}));
vi.mock("@/systems/loops", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/loops")>()),
  useLoop: (...args: unknown[]) => {
    state.useLoop(...args);
    return { error: state.loopError };
  },
}));
vi.mock("@/systems/automation", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/automation")>();
  const mutation = (fn: typeof state.update) => ({ isPending: false, mutateAsync: fn });
  const runsQuery = () => ({ data: state.runs, error: null, isLoading: false, refetch: vi.fn() });
  return {
    ...actual,
    useAutomationJob: (...args: unknown[]) => {
      state.readJob(...args);
      return state.job;
    },
    useAutomationTrigger: () => state.trigger,
    useAutomationJobRuns: (...args: unknown[]) => {
      state.readJobRuns(...args);
      return runsQuery();
    },
    useAutomationTriggerRuns: runsQuery,
    useAutomationCheckTest: (...args: unknown[]) => {
      state.checkTest(...args);
      return { outcome: null, pending: false, run: vi.fn() };
    },
    useAutomationDiscarded: (...args: unknown[]) => state.discarded(...args),
    useAutomationEditor: () => ({ editorDialogProps: {}, openEdit: state.openEdit }),
    useUpdateAutomationJob: () => mutation(state.update),
    useUpdateAutomationTrigger: () => mutation(state.update),
    useDeleteAutomationJob: () => mutation(state.remove),
    useDeleteAutomationTrigger: () => mutation(state.remove),
    useTriggerAutomationJob: () => mutation(state.runNow),
  };
});

const { useAutomationDetailPage } = await import("../use-automation-detail-page");

function renderPage<Result>(page: () => Result) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderHook(page, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

describe("useAutomationDetailPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    state.activeWorkspaceId = "ws_checkout_api";
    state.job = { data: morningDigestJob, error: null, isLoading: false, isPending: false };
    state.trigger = { data: rerunDeliveryTrigger, error: null, isLoading: false, isPending: false };
    state.runs = [];
    state.loopError = null;
  });

  it("Should read the automation and runs across profiles when opened from the bell", () => {
    const search = validateAutomationDetailSearch({ from_bell: true });
    renderPage(() => useAutomationDetailPage("job", "morning-digest", search));

    const options = { enabled: true, profileScope: { all_profiles: true } };
    expect(state.readJob).toHaveBeenCalledWith("morning-digest", options);
    expect(state.readJobRuns).toHaveBeenCalledWith("morning-digest", { limit: 10 }, options);
  });

  it("Should project a job into one ready view with its sentence and next run", () => {
    const { result } = renderPage(() => useAutomationDetailPage("job", "morning-digest"));

    expect(result.current.panel.status).toBe("ready");
    expect(result.current.panel.view).toMatchObject({
      kind: "job",
      canRunNow: true,
      nextRunAt: "2026-10-08T09:00:00Z",
      workspaceName: "checkout-api",
    });
  });

  it("Should test the saved check in the automation's own profile (US-012)", () => {
    state.job = {
      data: { ...lateOrdersJob, profile_name: "marketing" },
      error: null,
      isLoading: false,
      isPending: false,
    };
    renderPage(() => useAutomationDetailPage("job", "late-orders"));

    expect(state.checkTest).toHaveBeenCalledWith({
      id: "late-orders",
      profile: "marketing",
      check: lateOrdersJob.precheck,
    });
  });

  it("Should read the agent's heartbeat only for a linked action and name it (US-011)", async () => {
    state.fetchHeartbeat.mockResolvedValue(heartbeatActionsFixture());
    const unlinked = renderPage(() => useAutomationDetailPage("job", "morning-digest"));
    expect(unlinked.result.current.panel.linkedAction).toBeNull();
    expect(state.fetchHeartbeat).not.toHaveBeenCalled();
    unlinked.unmount();

    state.job = { data: linkedActionJob, error: null, isLoading: false, isPending: false };
    const linked = renderPage(() => useAutomationDetailPage("job", "customer-replies"));
    await waitFor(() =>
      expect(linked.result.current.panel.linkedAction).toMatchObject({
        title: "Draft replies",
        block: null,
      })
    );

    expect(state.fetchHeartbeat).toHaveBeenCalledOnce();
    expect(state.fetchHeartbeat.mock.calls[0]?.[0]).toBe("triage");
  });

  it("Should name each run's attributed project only under All projects", () => {
    state.runs = [
      makeDetailRun({ id: "run_a", attribution: "recorded", workspace_id: "ws_checkout_api" }),
      makeDetailRun({ id: "run_unknown", attribution: "unknown", workspace_id: undefined }),
    ];
    const project = renderPage(() => useAutomationDetailPage("job", "morning-digest"));
    expect(project.result.current.panel.runProject).toBeUndefined();

    state.activeWorkspaceId = null;
    const all = renderPage(() => useAutomationDetailPage("job", "morning-digest"));
    const runProject = all.result.current.panel.runProject!;
    expect(runProject(state.runs[0] as never).name).toBe("checkout-api");
    expect(runProject(state.runs[1] as never).name).toBe("Unknown project");
  });

  it("Should map another project, a 404 and other failures to their own states (UT-080)", () => {
    state.activeWorkspaceId = "ws_other";
    const elsewhere = renderPage(() => useAutomationDetailPage("trigger", "rerun-delivery"));
    expect(elsewhere.result.current.panel.status).toBe("elsewhere");
    expect(elsewhere.result.current.panel.statusMessage).toBe(
      "This automation belongs to another project. Switch to it to open this page."
    );
    expect(elsewhere.result.current.panel.runs).toEqual([]);

    state.activeWorkspaceId = "ws_checkout_api";
    state.job = {
      data: undefined,
      error: new AutomationApiError("not found", 404),
      isLoading: false,
      isPending: false,
    };
    const missing = renderPage(() => useAutomationDetailPage("job", "ghost"));
    expect(missing.result.current.panel.status).toBe("missing");
    expect(missing.result.current.panel.statusMessage).toBe(
      "This automation is no longer available."
    );

    state.job = {
      data: undefined,
      error: new AutomationApiError("boom", 500),
      isLoading: false,
      isPending: false,
    };
    const failed = renderPage(() => useAutomationDetailPage("job", "morning-digest"));
    expect(failed.result.current.panel.status).toBe("error");
    expect(failed.result.current.panel.statusMessage).toBe("boom");

    state.job = { data: undefined, error: null, isLoading: true, isPending: true };
    const loading = renderPage(() => useAutomationDetailPage("job", "morning-digest"));
    expect(loading.result.current.panel.status).toBe("loading");
  });

  // Invariant: an unfetched detail remains loading while its window lease is disabled.
  it("Should keep a pending disabled detail in the loading state", () => {
    state.job = { data: undefined, error: null, isLoading: false, isPending: true };
    const { result } = renderPage(() => useAutomationDetailPage("job", "morning-digest"));
    expect(result.current.panel.status).toBe("loading");
  });

  it("Should return to the listing with its previous search on Back (UT-062)", () => {
    const { result } = renderPage(() =>
      useAutomationDetailPage("job", "morning-digest", {
        start: "schedule",
        q: "digest",
        target: "agent",
        view: "cards",
      })
    );

    act(() => result.current.panel.onBack());

    expect(state.navigate).toHaveBeenCalledWith({
      to: "/automations",
      search: { start: "schedule", q: "digest", target: "agent", view: "cards" },
    });
  });

  it("Should toast the new state after the daemon answers, and the failure otherwise (UT-061, UT-047)", async () => {
    const { result } = renderPage(() => useAutomationDetailPage("job", "morning-digest"));

    state.update.mockResolvedValueOnce(undefined);
    await act(async () => result.current.panel.onToggleEnabled(false));
    expect(state.update).toHaveBeenCalledWith({
      data: { enabled: false },
      id: "morning-digest",
      profile: "default",
    });
    expect(toast.success).toHaveBeenCalledWith("Turned off morning-digest.");

    state.update.mockRejectedValueOnce(new Error("Automation manager is not configured"));
    await act(async () => result.current.panel.onToggleEnabled(false));
    expect(toast.error).toHaveBeenCalledWith("Couldn't turn off morning-digest. Try again.");
  });

  it("Should queue a Run now even while Off and insert the run first (UT-074)", async () => {
    state.job = {
      data: makeDetailJob({
        enabled: false,
        next_run: null,
        scheduler: { job_id: "morning-digest", registered: false },
      }),
      error: null,
      isLoading: false,
      isPending: false,
    };
    state.runs = [makeDetailRun()];
    state.runNow.mockResolvedValueOnce(makeDetailRun({ id: "run_queued", status: "scheduled" }));
    const { result } = renderPage(() => useAutomationDetailPage("job", "morning-digest"));

    await act(async () => result.current.panel.onRunNow());

    expect(toast.success).toHaveBeenCalledWith("Queued run run_queued.");
    expect(result.current.panel.runs.map(run => run.id)).toEqual(["run_queued", "run_001"]);
  });

  it("Should keep retired task-target jobs read-only and refuse toggle, Run now, and edit", async () => {
    state.job = { data: dependencyReviewJob, error: null, isLoading: false, isPending: false };
    const { result } = renderPage(() => useAutomationDetailPage("job", "dependency-review"));

    expect(result.current.panel.view).toMatchObject({
      does: "retired",
      enabled: false,
      canRunNow: false,
      canEdit: false,
    });
    expect(result.current.panel.state.isRunNowDisabled).toBe(true);

    await act(async () => {
      result.current.panel.onToggleEnabled(true);
      result.current.panel.onRunNow();
      result.current.panel.onEdit();
    });
    expect(state.update).not.toHaveBeenCalled();
    expect(state.runNow).not.toHaveBeenCalled();
    expect(state.openEdit).not.toHaveBeenCalled();
  });

  it("Should show the daemon's refusal and add no run (UT-075)", async () => {
    state.runNow.mockRejectedValueOnce(new AutomationApiError("fire limit reached", 429));
    const { result } = renderPage(() => useAutomationDetailPage("job", "morning-digest"));

    await act(async () => result.current.panel.onRunNow());

    expect(toast.error).toHaveBeenCalledWith("fire limit reached");
    expect(result.current.panel.runs).toEqual([]);
  });

  it("Should treat an already-deleted automation as deleted and replace to the listing (UT-079)", async () => {
    state.remove.mockRejectedValueOnce(new AutomationApiError("not found", 404));
    const { result } = renderPage(() =>
      useAutomationDetailPage("trigger", "rerun-delivery", { start: "event" })
    );

    await act(async () => result.current.panel.onDelete());

    expect(toast.success).toHaveBeenCalledWith("Deleted rerun-delivery.");
    expect(state.navigate).toHaveBeenCalledWith({
      to: "/automations",
      search: { start: "event" },
      replace: true,
    });
  });

  it("Should keep a failed delete as an error for the dialog (UT-079)", async () => {
    state.remove.mockRejectedValueOnce(new AutomationApiError("Internal server error", 500));
    const { result } = renderPage(() => useAutomationDetailPage("trigger", "rerun-delivery"));

    await expect(result.current.panel.onDelete()).rejects.toThrow("Internal server error");
    expect(state.navigate).not.toHaveBeenCalled();
  });

  it("Should flag a Loop target that no longer exists and forward the entity profile (UT-069)", () => {
    state.trigger = {
      data: { ...rerunDeliveryTrigger, profile_name: "marketing" },
      error: null,
      isLoading: false,
      isPending: false,
    };
    state.loopError = new LoopsApiError("Loop not found: software-delivery", 404);
    const { result } = renderPage(() => useAutomationDetailPage("trigger", "rerun-delivery"));

    expect(result.current.panel.loopMissing).toBe(true);
    expect(result.current.panel.loopWorkspaceName).toBe("checkout-api");
    expect(state.useLoop).toHaveBeenCalledWith("ws_checkout_api", "software-delivery", true, {
      profile: "marketing",
    });
  });

  it("Should open the editor once from edit=options and drop the param (UT-071)", () => {
    const search = { start: "schedule" as const, edit: "options" as const };
    const { rerender } = renderPage(() => useAutomationDetailPage("job", "morning-digest", search));
    rerender();

    expect(state.openEdit).toHaveBeenCalledOnce();
    expect(state.openEdit).toHaveBeenCalledWith(morningDigestJob, { section: "options" });
    expect(state.navigate).toHaveBeenCalledWith({
      to: "/automations/jobs/$jobId",
      params: { jobId: "morning-digest" },
      search: { start: "schedule", edit: undefined },
      replace: true,
    });
  });

  it("Should open the editor at Options in place when Set up retries is chosen (no history entry)", () => {
    const { result } = renderPage(() =>
      useAutomationDetailPage("trigger", "rerun-delivery", { q: "delivery" })
    );

    act(() => result.current.panel.onSetUpRetries());

    expect(state.openEdit).toHaveBeenCalledWith(rerunDeliveryTrigger, { section: "options" });
    expect(state.navigate).not.toHaveBeenCalled();
  });

  it("Should keep the list at the run limit when Run now prepends a run (n-9)", async () => {
    state.runs = Array.from({ length: 10 }, (_, index) => makeDetailRun({ id: `run_${index}` }));
    state.runNow.mockResolvedValueOnce(makeDetailRun({ id: "run_queued", status: "scheduled" }));
    const { result } = renderPage(() => useAutomationDetailPage("job", "morning-digest"));

    await act(async () => result.current.panel.onRunNow());

    expect(result.current.panel.runs).toHaveLength(10);
    expect(result.current.panel.runs[0]?.id).toBe("run_queued");
  });
});

describe("validateAutomationDetailSearch", () => {
  it("Should keep the listing state Back restores, accept the edit deep link and drop the rest", () => {
    expect(
      validateAutomationDetailSearch({
        start: "event",
        q: " digest ",
        view: "cards",
        edit: "options",
        create: "1",
        bogus: "x",
      })
    ).toEqual({ start: "event", q: "digest", view: "cards", edit: "options" });
    expect(validateAutomationDetailSearch({ edit: "everything" })).toEqual({});
  });

  it("Should carry the listing filters into a detail link but never the one-shot create seed (UT-062)", () => {
    expect(
      automationDetailSearchFrom({ start: "schedule", q: "digest", target: "agent", view: "cards" })
    ).toEqual({ start: "schedule", q: "digest", target: "agent", view: "cards" });
    expect(automationDetailSearchFrom({ create: "loop", loop: "software-delivery" })).toEqual({});
    expect(automationDetailSearchFrom({ loop: "software-delivery" })).toEqual({
      loop: "software-delivery",
    });
  });
});
