import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { createElement, type ReactNode } from "react";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import {
  useCreateAutomationJob,
  useCreateAutomationTrigger,
  useDeleteAutomationJob,
  useDeleteAutomationTrigger,
  useTriggerAutomationJob,
  useUpdateAutomationJob,
  useUpdateAutomationTrigger,
} from "@/systems/automation/hooks/use-automation-actions";
import {
  useAutomationCheckTest,
  useAutomationDiscarded,
} from "@/systems/automation/hooks/use-automation-checks";
import {
  useAcceptAutomationSuggestion,
  useDismissAutomationSuggestion,
} from "@/systems/automation/hooks/use-automation-suggestion-actions";

const actionMocks = vi.hoisted(() => ({
  notifyUser: vi.fn(),
  profileScope: { aggregate: false, destination: "default" },
}));

vi.mock("@/lib/user-feedback", () => ({ notifyUser: actionMocks.notifyUser }));

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({
      aggregate: actionMocks.profileScope.aggregate,
      destination: actionMocks.profileScope.destination,
      params: actionMocks.profileScope.aggregate
        ? { all_profiles: true as const }
        : { profile: actionMocks.profileScope.destination },
    }),
  };
});

vi.mock("@/systems/automation/adapters/automation-api", () => ({
  createAutomationJob: vi.fn(),
  updateAutomationJob: vi.fn(),
  deleteAutomationJob: vi.fn(),
  triggerAutomationJob: vi.fn(),
  createAutomationTrigger: vi.fn(),
  updateAutomationTrigger: vi.fn(),
  deleteAutomationTrigger: vi.fn(),
}));

vi.mock("@/systems/automation/adapters/automation-checks-api", () => ({
  getAutomationRun: vi.fn(),
  listAutomationDiscardedEvents: vi.fn(),
  listAutomationTriggerTemplates: vi.fn(),
  replayAutomationDiscardedEvent: vi.fn(),
  testAutomationPrecheck: vi.fn(),
}));

vi.mock("@/systems/automation/adapters/automation-suggestions-api", () => ({
  acceptAutomationSuggestion: vi.fn(),
  dismissAutomationSuggestion: vi.fn(),
}));

import {
  createAutomationJob,
  createAutomationTrigger,
  deleteAutomationJob,
  deleteAutomationTrigger,
  triggerAutomationJob,
  updateAutomationJob,
  updateAutomationTrigger,
} from "@/systems/automation/adapters/automation-api";
import { AutomationApiError } from "@/systems/automation/adapters/automation-api-error";
import {
  getAutomationRun,
  listAutomationDiscardedEvents,
  replayAutomationDiscardedEvent,
  testAutomationPrecheck,
} from "@/systems/automation/adapters/automation-checks-api";
import {
  acceptAutomationSuggestion,
  dismissAutomationSuggestion,
} from "@/systems/automation/adapters/automation-suggestions-api";
import {
  checkTestFixture,
  discardedEventFixtures,
  lateOrdersJob,
  removedPricesTrigger,
  replayedRun,
} from "@/systems/automation/mocks/check-fixtures";

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
}

describe("automation mutation hooks", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    actionMocks.profileScope.aggregate = false;
    actionMocks.profileScope.destination = "default";
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("invalidates job and run queries after triggering a job", async () => {
    vi.mocked(triggerAutomationJob).mockResolvedValue({
      profile_id: "00000000000000000000000000",
      profile_name: "default",
      attribution: "recorded",
      id: "run_queued",
      attempt: 1,
      status: "running",
    });

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useTriggerAutomationJob(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ id: "job_1", profile: "marketing" });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(triggerAutomationJob).toHaveBeenCalledWith("job_1", "marketing");
    expect(invalidateSpy).toHaveBeenNthCalledWith(1, {
      queryKey: ["computer", "local", "automation", "jobs"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(2, {
      queryKey: ["computer", "local", "automation", "runs"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(3, {
      queryKey: ["computer", "local", "automation", "jobs", "detail", "job_1"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(4, {
      queryKey: ["computer", "local", "automation", "jobs", "runs", "job_1"],
    });
  });

  it("invalidates job list and run list queries after creating a job", async () => {
    vi.mocked(createAutomationJob).mockResolvedValue({
      id: "job_created",
      name: "nightly-docs",
    } as never);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useCreateAutomationJob(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({
        name: "nightly-docs",
        agent_name: "writer",
        prompt: "Summarize docs",
        scope: "workspace",
        workspace_id: "ws_1",
        enabled: true,
        schedule: { mode: "cron", expr: "0 9 * * *" },
        retry: { strategy: "none", max_retries: 3, base_delay: "2s" },
        fire_limit: { max: 12, window: "1h" },
      });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    // The acting profile rides the create call; omitting it would file every
    // web-created job into `default` whatever profile the operator is in.
    expect(createAutomationJob).toHaveBeenCalledWith(
      expect.objectContaining({ name: "nightly-docs" }),
      "default"
    );
    expect(invalidateSpy).toHaveBeenNthCalledWith(1, {
      queryKey: ["computer", "local", "automation", "jobs"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(2, {
      queryKey: ["computer", "local", "automation", "runs"],
    });
  });

  it("invalidates job detail and run queries after updating a job", async () => {
    vi.mocked(updateAutomationJob).mockResolvedValue({ id: "job_1", enabled: false } as never);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useUpdateAutomationJob(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ id: "job_1", data: { enabled: false }, profile: "marketing" });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(updateAutomationJob).toHaveBeenCalledWith("job_1", { enabled: false }, "marketing");
    expect(invalidateSpy).toHaveBeenNthCalledWith(3, {
      queryKey: ["computer", "local", "automation", "jobs", "detail", "job_1"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(4, {
      queryKey: ["computer", "local", "automation", "jobs", "runs", "job_1"],
    });
  });

  it("invalidates job detail and run queries after deleting a job", async () => {
    vi.mocked(deleteAutomationJob).mockResolvedValue(undefined);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useDeleteAutomationJob(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ id: "job_1", profile: "marketing" });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(deleteAutomationJob).toHaveBeenCalledWith("job_1", "marketing");
    expect(invalidateSpy).toHaveBeenNthCalledWith(3, {
      queryKey: ["computer", "local", "automation", "jobs", "detail", "job_1"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(4, {
      queryKey: ["computer", "local", "automation", "jobs", "runs", "job_1"],
    });
  });

  it("invalidates trigger and run queries after deleting a trigger", async () => {
    vi.mocked(deleteAutomationTrigger).mockResolvedValue(undefined);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useDeleteAutomationTrigger(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ id: "trg_1", profile: "marketing" });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(deleteAutomationTrigger).toHaveBeenCalledWith("trg_1", "marketing");
    expect(invalidateSpy).toHaveBeenNthCalledWith(1, {
      queryKey: ["computer", "local", "automation", "triggers"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(2, {
      queryKey: ["computer", "local", "automation", "runs"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(3, {
      queryKey: ["computer", "local", "automation", "triggers", "detail", "trg_1"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(4, {
      queryKey: ["computer", "local", "automation", "triggers", "runs", "trg_1"],
    });
  });

  it("invalidates trigger list and run queries after creating a trigger", async () => {
    vi.mocked(createAutomationTrigger).mockResolvedValue({ id: "trg_1" } as never);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useCreateAutomationTrigger(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({
        name: "push-review",
        agent_name: "reviewer",
        prompt: "Review push",
        event: "webhook",
        filter: {},
        scope: "workspace",
        workspace_id: "ws_1",
        enabled: true,
        retry: { strategy: "none", max_retries: 3, base_delay: "2s" },
        fire_limit: { max: 12, window: "1h" },
      });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(createAutomationTrigger).toHaveBeenCalledWith(
      expect.objectContaining({ name: "push-review" }),
      "default"
    );
    expect(invalidateSpy).toHaveBeenNthCalledWith(1, {
      queryKey: ["computer", "local", "automation", "triggers"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(2, {
      queryKey: ["computer", "local", "automation", "runs"],
    });
  });

  it("Should name the returned owner after aggregate job and trigger creation", async () => {
    actionMocks.profileScope.aggregate = true;
    vi.mocked(createAutomationJob).mockResolvedValue({
      id: "job_created",
      profile_name: "default",
    } as never);
    vi.mocked(createAutomationTrigger).mockResolvedValue({
      id: "trigger_created",
      profile_name: "marketing",
    } as never);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const wrapper = createWrapper(queryClient);
    const job = renderHook(() => useCreateAutomationJob(), { wrapper });
    const trigger = renderHook(() => useCreateAutomationTrigger(), { wrapper });

    act(() => {
      job.result.current.mutate({ name: "job" } as never);
      trigger.result.current.mutate({ name: "trigger" } as never);
    });

    await waitFor(() => {
      expect(job.result.current.isSuccess).toBe(true);
      expect(trigger.result.current.isSuccess).toBe(true);
    });
    expect(actionMocks.notifyUser).toHaveBeenCalledWith({
      message: "Created in default.",
      tone: "success",
    });
    expect(actionMocks.notifyUser).toHaveBeenCalledWith({
      message: "Created in marketing.",
      tone: "success",
    });
  });

  it("invalidates trigger detail and run queries after updating a trigger", async () => {
    vi.mocked(updateAutomationTrigger).mockResolvedValue({ id: "trg_1", enabled: false } as never);

    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(() => useUpdateAutomationTrigger(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ id: "trg_1", data: { enabled: false }, profile: "marketing" });
    });

    await waitFor(() => {
      expect(result.current.isSuccess).toBe(true);
    });

    expect(updateAutomationTrigger).toHaveBeenCalledWith("trg_1", { enabled: false }, "marketing");
    expect(invalidateSpy).toHaveBeenNthCalledWith(3, {
      queryKey: ["computer", "local", "automation", "triggers", "detail", "trg_1"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(4, {
      queryKey: ["computer", "local", "automation", "triggers", "runs", "trg_1"],
    });
  });

  it("invalidates the exact pending list, the All projects lists and job lists after acceptance", async () => {
    vi.mocked(acceptAutomationSuggestion).mockResolvedValue({} as never);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => useAcceptAutomationSuggestion(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ workspaceID: "ws_alpha", suggestionID: "suggestion_1" });
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    expect(acceptAutomationSuggestion).toHaveBeenCalledWith("ws_alpha", "suggestion_1");
    expect(invalidateSpy).toHaveBeenNthCalledWith(1, {
      exact: true,
      queryKey: ["computer", "local", "automation", "suggestions", "list", "ws_alpha", "pending"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(2, {
      queryKey: ["computer", "local", "automation", "suggestions", "list", "all"],
    });
    expect(invalidateSpy).toHaveBeenNthCalledWith(3, {
      queryKey: ["computer", "local", "automation", "jobs", "list"],
    });
  });

  it("forwards the edited routine with its project and suggestion identity", async () => {
    vi.mocked(acceptAutomationSuggestion).mockResolvedValue({} as never);
    const client = new QueryClient();
    const { result } = renderHook(() => useAcceptAutomationSuggestion(), {
      wrapper: createWrapper(client),
    });
    const job = {
      name: "Report",
      scope: "workspace" as const,
      workspace_id: "ws_alpha",
      agent_name: "coder",
      target_kind: "agent_instance",
      delivery_mode: "act",
      prompt: "Compile the report.",
      schedule: { mode: "cron" as const, expr: "0 9 * * 3" },
    };
    await act(async () => {
      await result.current.mutateAsync({ workspaceID: "ws_alpha", suggestionID: "routine", job });
    });
    expect(acceptAutomationSuggestion).toHaveBeenCalledWith("ws_alpha", "routine", job);
  });

  it("keeps suggestion and job caches untouched when acceptance fails", async () => {
    vi.mocked(acceptAutomationSuggestion).mockRejectedValue(new Error("accept failed"));
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => useAcceptAutomationSuggestion(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ workspaceID: "ws_alpha", suggestionID: "suggestion_1" });
    });
    await waitFor(() => expect(result.current.isError).toBe(true));

    expect(invalidateSpy).not.toHaveBeenCalled();
  });

  it("invalidates the exact pending list and the All projects lists after dismissal", async () => {
    vi.mocked(dismissAutomationSuggestion).mockResolvedValue({} as never);
    const queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const { result } = renderHook(() => useDismissAutomationSuggestion(), {
      wrapper: createWrapper(queryClient),
    });

    act(() => {
      result.current.mutate({ workspaceID: "ws_alpha", suggestionID: "suggestion_1" });
    });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));

    expect(invalidateSpy).toHaveBeenCalledTimes(2);
    expect(invalidateSpy).toHaveBeenCalledWith({
      exact: true,
      queryKey: ["computer", "local", "automation", "suggestions", "list", "ws_alpha", "pending"],
    });
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "automation", "suggestions", "list", "all"],
    });
  });

  it("Should test a saved check without a change to a cached state (US-012)", async () => {
    vi.mocked(testAutomationPrecheck).mockResolvedValue(checkTestFixture);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");
    const check = lateOrdersJob.precheck ?? null;

    const { result, rerender } = renderHook(
      ({ saved }) =>
        useAutomationCheckTest({ id: "late-orders", profile: "default", check: saved }),
      { initialProps: { saved: check }, wrapper: createWrapper(queryClient) }
    );
    act(() => result.current.run());

    await waitFor(() => expect(result.current.outcome?.kind).toBe("start"));
    expect(invalidateSpy).not.toHaveBeenCalled();
    expect(queryClient.getQueryCache().getAll()).toEqual([]);

    // The result is for the check that was tested, not for the one that replaced it.
    rerender({ saved: { kind: "http", with: { url: "https://status.example.com/late" } } });
    expect(result.current.outcome).toBeNull();
  });

  it("Should replay a discarded event and read its automation again (US-013)", async () => {
    vi.mocked(listAutomationDiscardedEvents).mockResolvedValue(discardedEventFixtures);
    vi.mocked(getAutomationRun).mockResolvedValue(replayedRun);
    vi.mocked(replayAutomationDiscardedEvent).mockResolvedValue(replayedRun);
    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const invalidateSpy = vi.spyOn(queryClient, "invalidateQueries");

    const { result } = renderHook(
      () => useAutomationDiscarded(removedPricesTrigger, [], { enabled: true }),
      { wrapper: createWrapper(queryClient) }
    );
    // The run of an older event is not in the list of runs, so the hook reads it for the link.
    await waitFor(() =>
      expect(result.current?.rows.map(row => row.link?.id ?? null)).toEqual([null, "sess_replayed"])
    );

    act(() => result.current?.onRun("dsc_2"));

    await waitFor(() =>
      expect(invalidateSpy).toHaveBeenCalledWith({
        queryKey: ["computer", "local", "automation", "triggers"],
      })
    );
    expect(invalidateSpy).toHaveBeenCalledWith({
      queryKey: ["computer", "local", "automation", "runs", "list"],
    });
    expect(vi.mocked(replayAutomationDiscardedEvent).mock.calls).toEqual([
      ["dsc_2", removedPricesTrigger.profile_name],
    ]);
  });

  describe("discarded events of an automation without a filter (US-013)", () => {
    const server = setupServer();
    const noFilter = { ...removedPricesTrigger, filter: undefined, filter_rules: undefined };
    const path = "*/api/automation/triggers/:id/discarded";

    beforeAll(() => server.listen({ onUnhandledRequest: "error" }));
    beforeEach(async () => {
      // These cases go through the real adapter to the route of the daemon.
      const adapter = await vi.importActual<
        typeof import("@/systems/automation/adapters/automation-checks-api")
      >("@/systems/automation/adapters/automation-checks-api");
      vi.mocked(listAutomationDiscardedEvents).mockImplementation(
        adapter.listAutomationDiscardedEvents
      );
      vi.mocked(replayAutomationDiscardedEvent).mockImplementation(
        adapter.replayAutomationDiscardedEvent
      );
      vi.mocked(getAutomationRun).mockImplementation(adapter.getAutomationRun);
    });
    afterEach(() => server.resetHandlers());
    afterAll(() => server.close());

    function renderDiscarded(trigger: typeof removedPricesTrigger) {
      const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const view = renderHook(() => useAutomationDiscarded(trigger, [], { enabled: true }), {
        wrapper: createWrapper(queryClient),
      });
      const settled = () =>
        waitFor(() => {
          expect(queryClient.isFetching()).toBe(0);
          expect(queryClient.getQueryCache().getAll()[0]?.state.fetchStatus).toBe("idle");
          expect(queryClient.getQueryCache().getAll()[0]?.state.status).not.toBe("pending");
        });
      return { ...view, settled };
    }

    it("Should keep the events after the last filter is removed, and run one of them", async () => {
      const started: string[] = [];
      server.use(
        http.get(path, () => HttpResponse.json({ events: discardedEventFixtures })),
        http.get("*/api/automation/runs/:id", () => HttpResponse.json({ run: replayedRun })),
        http.post("*/api/automation/discarded/:event/run", ({ params }) => {
          started.push(String(params.event));
          return HttpResponse.json({ run: replayedRun });
        })
      );
      const { result } = renderDiscarded(noFilter);

      await waitFor(() =>
        expect(result.current?.rows.map(row => [row.id, row.started])).toEqual([
          ["dsc_2", false],
          ["dsc_1", true],
        ])
      );
      act(() => result.current?.onRun("dsc_2"));
      await waitFor(() => expect(started).toEqual(["dsc_2"]));
    });

    it("Should show nothing when there is no filter and no event", async () => {
      server.use(http.get(path, () => HttpResponse.json({ events: [] })));
      const { result, settled } = renderDiscarded(noFilter);

      expect(result.current).toBeUndefined();
      await settled();
      expect(result.current).toBeUndefined();
    });

    it("Should say that the events did not load", async () => {
      server.use(http.get(path, () => HttpResponse.json({ error: "disk" }, { status: 500 })));
      const { result } = renderDiscarded(noFilter);

      await waitFor(() => expect(result.current?.error).toBeInstanceOf(AutomationApiError));
    });

    it.each([404, 405])("Should show nothing when the route answers %i", async status => {
      server.use(http.get(path, () => HttpResponse.json({ error: "no route" }, { status })));
      const { result, settled } = renderDiscarded(removedPricesTrigger);

      await settled();
      expect(result.current).toBeUndefined();
    });
  });
});
