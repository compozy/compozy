// Suite: Automations listing model
// Invariant: two list loads (minus `start`) merge into one sorted, honestly counted listing,
//   and row actions wait for the daemon (never optimistic). The window's data scope sets breadth:
//   a project lists only its own automations (8A), User only those without a project
//   (`scope=global`), and All projects every one (`all_workspaces`), with project badges and the
//   transient Project filter that only All projects shows.
// Boundary IN: route search + automation HTTP adapter responses.
// Boundary OUT: rendering (row/card suites) and editor internals (editor slice).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { automationStoryJobs, automationStoryTriggers } from "@/systems/automation/mocks";
import {
  automationSentenceText,
  toAutomationView,
  type AutomationJob,
  type AutomationTrigger,
} from "@/systems/automation";

const mocks = vi.hoisted(() => ({
  navigate: vi.fn(),
  listJobs: vi.fn(),
  listTriggers: vi.fn(),
  updateJob: vi.fn(),
  updateTrigger: vi.fn(),
  triggerJob: vi.fn(),
  runtime: { available: true } as { available: boolean },
  timeZone: undefined as string | undefined,
  aggregate: false,
  activeWorkspaceId: "ws_launch_hq" as string | null,
  dataScope: { kind: "project", workspaceId: "ws_launch_hq" } as
    | { kind: "project"; workspaceId: string }
    | { kind: "user" }
    | { kind: "all" },
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() },
}));

vi.mock("sonner", () => ({ toast: mocks.toast }));

vi.mock("@tanstack/react-router", () => ({
  useNavigate: () => mocks.navigate,
}));

vi.mock("@/systems/automation/adapters/automation-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/automation/adapters/automation-api")>()),
  listAutomationJobs: mocks.listJobs,
  listAutomationTriggers: mocks.listTriggers,
  updateAutomationJob: mocks.updateJob,
  updateAutomationTrigger: mocks.updateTrigger,
  triggerAutomationJob: mocks.triggerJob,
}));

vi.mock("@/systems/profiles/hooks/use-profile-read-scope", () => ({
  useProfileReadScope: () => ({
    aggregate: mocks.aggregate,
    destination: "default",
    key: "default",
    params: {},
    scopeLabel: "default",
    ownerOf: () => undefined,
  }),
}));

vi.mock("@/systems/settings/hooks/use-settings-sections", () => ({
  useSettingsAutomation: () => ({
    data: { runtime: mocks.runtime, config: { timezone: mocks.timeZone } },
  }),
}));

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useDataScope: () => mocks.dataScope,
  useActiveWorkspace: () => ({
    activeWorkspace: mocks.activeWorkspaceId ? { id: "ws_launch_hq", name: "checkout-api" } : null,
    activeWorkspaceId: mocks.activeWorkspaceId,
    dataScope: mocks.dataScope,
    isLoading: false,
    pending: false,
    workspaces: [{ id: "ws_launch_hq", name: "checkout-api", root_dir: "/tmp" }],
  }),
}));

const { mergeAutomationViews, soonestNextRun, useAutomationsPage } =
  await import("@/systems/os/apps/automation/use-automations-page");
const { AutomationApiError } = await import("@/systems/automation");

function page<T>(key: "jobs" | "triggers", items: T[], more = false) {
  return {
    [key]: items,
    page: {
      has_more: more,
      limit: 50,
      total: items.length + (more ? 1 : 0),
      ...(more ? { next_cursor: `${key}-2` } : {}),
    },
  };
}

function wrapper() {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
}

const toView = (entity: AutomationJob | AutomationTrigger) => toAutomationView(entity);

function createDeferred<T>() {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>(next => {
    resolve = next;
  });
  return { promise, resolve };
}

describe("useAutomationsPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.runtime = { available: true };
    mocks.timeZone = undefined;
    mocks.aggregate = false;
    mocks.activeWorkspaceId = "ws_launch_hq";
    mocks.dataScope = { kind: "project", workspaceId: "ws_launch_hq" };
    mocks.listJobs.mockResolvedValue(page("jobs", automationStoryJobs));
    mocks.listTriggers.mockResolvedValue(page("triggers", automationStoryTriggers));
  });

  it("Should translate loaded sentences without another list request", async () => {
    const original = getLocalePreference();
    try {
      setLocalePreference("en");
      const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
      await waitFor(() => expect(result.current.items).toHaveLength(7));
      const detail = () => {
        const item = result.current.items.find(row => row.name === "rerun-delivery");
        return item && automationSentenceText(item.sentence);
      };
      expect(detail()).toContain("a session stops");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(detail()).toContain("uma sessão termina");
      expect(detail()).toContain("software-delivery");
      expect(mocks.listJobs).toHaveBeenCalledTimes(1);
      expect(mocks.listTriggers).toHaveBeenCalledTimes(1);
    } finally {
      act(() => {
        setLocalePreference(original);
      });
    }
  });

  it("Should merge both lists by name with totals, on count and soonest next run", async () => {
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));

    expect(result.current.items.map(item => item.name)).toEqual([
      "dependency-review",
      "deploy-webhook",
      "morning-digest",
      "nightly-delivery",
      "release-checklist",
      "rerun-delivery",
      "summarize-failures",
    ]);
    expect(result.current.total).toBe(7);
    expect(result.current.counts).toEqual({ all: 7, schedule: 4, event: 3 });
    expect(result.current.enabledCount).toBe(6);
    expect(result.current.nextRunAt).toBe(
      automationStoryJobs.find(job => job.id === "release-checklist")?.next_run
    );
  });

  it("Should count zero events when only schedules exist", async () => {
    mocks.listTriggers.mockResolvedValue(page("triggers", []));
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(4));
    expect(result.current.counts.event).toBe(0);
  });

  it("Should render only the viewed kind in a Start view", async () => {
    const { result, rerender } = renderHook(
      ({ start }: { start: "schedule" | "event" }) => useAutomationsPage({ start }),
      { initialProps: { start: "schedule" }, wrapper: wrapper() }
    );
    await waitFor(() => expect(result.current.items).toHaveLength(4));
    expect(result.current.items.every(item => item.kind === "job")).toBe(true);

    rerender({ start: "event" });
    await waitFor(() => expect(result.current.items).toHaveLength(3));
    expect(result.current.items.every(item => item.kind === "trigger")).toBe(true);
    expect(mocks.listJobs).toHaveBeenCalledTimes(1);
    expect(mocks.listTriggers).toHaveBeenCalledTimes(1);
  });

  it("Should count both kinds on a direct Start-view load", async () => {
    const { result } = renderHook(() => useAutomationsPage({ start: "schedule" }), {
      wrapper: wrapper(),
    });
    await waitFor(() => expect(result.current.counts).toEqual({ all: 7, schedule: 4, event: 3 }));
    expect(result.current.total).toBe(7);
    expect(result.current.items).toHaveLength(4);
    expect(result.current.enabledCount).toBe(6);
  });

  it("Should read every row sentence in the global automation time zone", async () => {
    mocks.timeZone = "America/Sao_Paulo";
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));
    const digest = result.current.items.find(item => item.id === "morning-digest");
    expect(digest?.sentence.map(segment => segment.text).join("")).toBe(
      "Every weekday at 09:00 America/Sao_Paulo, ask Summarizer to summarize yesterday's sessions."
    );
  });

  it("Should send target and enabled facets to both automation lists", async () => {
    const { result } = renderHook(() => useAutomationsPage({ target: "loop", enabled: true }), {
      wrapper: wrapper(),
    });
    await waitFor(() => expect(result.current.isLoading).toBe(false));
    expect(mocks.listJobs.mock.calls[0]?.[0]).toMatchObject({ target: "loop", enabled: true });
    expect(mocks.listTriggers.mock.calls[0]?.[0]).toMatchObject({ target: "loop", enabled: true });

    vi.clearAllMocks();
    const agents = renderHook(() => useAutomationsPage({ target: "agent", start: "event" }), {
      wrapper: wrapper(),
    });
    await waitFor(() => expect(agents.result.current.counts.schedule).toBe(4));
    expect(mocks.listJobs.mock.calls[0]?.[0]).toMatchObject({ target: "agent" });
    expect(mocks.listTriggers.mock.calls[0]?.[0]).toMatchObject({ target: "agent" });
    expect(agents.result.current.counts.event).toBe(3);
  });

  it("W-19 lists only the selected project's automations in project mode", async () => {
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.isLoading).toBe(false));

    for (const list of [mocks.listJobs, mocks.listTriggers]) {
      expect(list.mock.calls[0]?.[0]).toMatchObject({
        scope: "workspace",
        workspace_id: "ws_launch_hq",
      });
      expect(list.mock.calls[0]?.[0].all_workspaces).toBeUndefined();
    }
    expect(result.current.projectFilterField).toBeNull();
    expect(result.current.items.every(item => item.project === undefined)).toBe(true);
  });

  it("Should list every project with badges and narrow by the Project filter under All projects", async () => {
    mocks.activeWorkspaceId = null;
    mocks.dataScope = { kind: "all" };
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));

    for (const list of [mocks.listJobs, mocks.listTriggers]) {
      expect(list.mock.calls[0]?.[0]).toMatchObject({ all_workspaces: true });
      expect(list.mock.calls[0]?.[0].scope).toBeUndefined();
      expect(list.mock.calls[0]?.[0].workspace_ids).toBeUndefined();
    }
    expect(result.current.projectFilterField?.label).toBe("Project");
    expect(result.current.items.every(item => item.project !== undefined)).toBe(true);

    act(() => result.current.setProjectFilter(["ws_launch_hq", "@user"]));
    await waitFor(() =>
      expect(mocks.listJobs.mock.lastCall?.[0]).toMatchObject({
        all_workspaces: true,
        workspace_ids: ["@user", "ws_launch_hq"],
      })
    );
    expect(result.current.hasActiveFilters).toBe(true);

    // Leaving All projects resets the transient filter.
    mocks.dataScope = { kind: "project", workspaceId: "ws_launch_hq" };
    mocks.activeWorkspaceId = "ws_launch_hq";
    const { result: project } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    expect(project.current.projectFilter).toEqual([]);
  });

  it("Should list only automations without a project under User focus", async () => {
    mocks.activeWorkspaceId = null;
    mocks.dataScope = { kind: "user" };
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.isLoading).toBe(false));

    for (const list of [mocks.listJobs, mocks.listTriggers]) {
      expect(list.mock.calls[0]?.[0]).toMatchObject({ scope: "global" });
      expect(list.mock.calls[0]?.[0].workspace_id).toBeUndefined();
    }
  });

  it("Should load more only from the list that has more", async () => {
    mocks.listJobs.mockResolvedValueOnce(page("jobs", automationStoryJobs, true));
    mocks.listJobs.mockResolvedValueOnce(page("jobs", []));
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.canLoadMore).toBe(true));

    // Greptile P2: the loaded page can't speak for the whole list yet.
    expect(result.current.enabledCount).toBeNull();
    expect(result.current.nextRunAt).toBeNull();
    expect(result.current.loadedCount).toBe(7);

    act(() => result.current.loadMore());
    await waitFor(() => expect(mocks.listJobs).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(result.current.enabledCount).toBe(6));
    expect(mocks.listJobs.mock.calls[1]?.[0]).toMatchObject({ cursor: "jobs-2" });
    expect(mocks.listTriggers).toHaveBeenCalledTimes(1);
  });

  it("Should keep the previous rows while an edited search loads and offer no next page for them", async () => {
    mocks.listJobs.mockResolvedValueOnce(page("jobs", automationStoryJobs, true));
    const { result, rerender } = renderHook(({ q }: { q?: string }) => useAutomationsPage({ q }), {
      initialProps: {} as { q?: string },
      wrapper: wrapper(),
    });
    await waitFor(() => expect(result.current.canLoadMore).toBe(true));

    const jobsRead = createDeferred<ReturnType<typeof page>>();
    mocks.listJobs.mockReturnValueOnce(jobsRead.promise);
    mocks.listTriggers.mockResolvedValueOnce(page("triggers", []));
    rerender({ q: "digest" });
    await waitFor(() => expect(mocks.listJobs).toHaveBeenCalledTimes(2));

    // The search is in flight: the listing keeps its rows (no skeleton, no topbar churn), and the
    // cursor those rows hold is not the new search's, so there is nothing to load more of yet.
    expect(result.current.items).toHaveLength(7);
    expect(result.current.isLoading).toBe(false);
    expect(result.current.canLoadMore).toBe(false);

    const digest = automationStoryJobs.filter(job => job.id === "morning-digest");
    jobsRead.resolve(page("jobs", digest));
    await waitFor(() =>
      expect(result.current.items.map(item => item.id)).toEqual(["morning-digest"])
    );
  });

  it("Should read an empty previous search as loading, not as no matches, while the next loads", async () => {
    mocks.listJobs.mockResolvedValueOnce(page("jobs", []));
    mocks.listTriggers.mockResolvedValueOnce(page("triggers", []));
    const { result, rerender } = renderHook(({ q }: { q: string }) => useAutomationsPage({ q }), {
      initialProps: { q: "zzzz" },
      wrapper: wrapper(),
    });
    await waitFor(() => expect(result.current.isLoading).toBe(false));
    expect(result.current.items).toEqual([]);

    const jobsRead = createDeferred<ReturnType<typeof page>>();
    mocks.listJobs.mockReturnValueOnce(jobsRead.promise);
    rerender({ q: "digest" });
    await waitFor(() => expect(mocks.listJobs).toHaveBeenCalledTimes(2));

    expect(result.current.isLoading).toBe(true);
    jobsRead.resolve(page("jobs", automationStoryJobs.slice(0, 1)));
    await waitFor(() => expect(result.current.isLoading).toBe(false));
  });

  it("Should keep loaded rows under a partial failure and blank that view count", async () => {
    mocks.listTriggers.mockRejectedValue(new AutomationApiError("boom", 500));
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.partialFailure).toBe("event"));
    expect(result.current.items).toHaveLength(4);
    expect(result.current.loadError).toBeNull();
    expect(result.current.counts.event).toBeNull();
    expect(result.current.counts.all).toBeNull();
  });

  it("Should not read as first run when one list failed and the other is empty", async () => {
    mocks.listJobs.mockRejectedValue(new AutomationApiError("boom", 500));
    mocks.listTriggers.mockResolvedValue(page("triggers", []));
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.partialFailure).toBe("schedule"));
    expect(result.current.firstRun).toBe(false);
    expect(result.current.suggestionsSource).toBeNull();
  });

  it("Should fail the listing when both lists fail and name unavailability first", async () => {
    mocks.listJobs.mockRejectedValue(new AutomationApiError("jobs down", 500));
    mocks.listTriggers.mockRejectedValue(new AutomationApiError("triggers down", 500));
    const failed = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(failed.result.current.loadError).not.toBeNull());
    expect(failed.result.current.partialFailure).toBeNull();

    mocks.listJobs.mockRejectedValue(new AutomationApiError("unavailable", 503));
    const unavailable = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() =>
      expect(unavailable.result.current.unavailableMessage).toBe(
        "CompozyOS couldn't load your automations right now. Try again in a moment."
      )
    );
    expect(unavailable.result.current.loadError).toBeNull();
  });

  it("Should wait for the daemon before a switch flips and ignore a second flip", async () => {
    let resolvePatch: (value: unknown) => void = () => undefined;
    mocks.updateJob.mockReturnValue(new Promise(resolve => (resolvePatch = resolve)));
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));
    const digest = result.current.items.find(item => item.id === "morning-digest")!;

    act(() => result.current.toggleEnabled(digest, false));
    act(() => result.current.toggleEnabled(digest, false));
    expect(result.current.isTogglePending(digest)).toBe(true);
    await waitFor(() => expect(mocks.updateJob).toHaveBeenCalledTimes(1));
    expect(result.current.items.find(item => item.id === "morning-digest")?.enabled).toBe(true);

    await act(async () => resolvePatch({ ...automationStoryJobs[0], enabled: false }));
    await waitFor(() => expect(result.current.isTogglePending(digest)).toBe(false));
    expect(mocks.toast.success).toHaveBeenCalledWith("Turned off morning-digest.");
  });

  it("Should toast and keep the state when turning off fails", async () => {
    mocks.updateJob.mockRejectedValue(new AutomationApiError("boom", 500));
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));
    const digest = result.current.items.find(item => item.id === "morning-digest")!;

    await act(async () => result.current.toggleEnabled(digest, false));
    await waitFor(() =>
      expect(mocks.toast.error).toHaveBeenCalledWith(
        "Couldn't turn off morning-digest. Try again.",
        expect.anything()
      )
    );
    expect(result.current.items.find(item => item.id === "morning-digest")?.enabled).toBe(true);
  });

  it("Should block row actions while automations are unavailable", async () => {
    mocks.runtime = { available: false };
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));
    const digest = result.current.items.find(item => item.id === "morning-digest")!;

    act(() => result.current.runNow(digest));
    act(() => result.current.toggleEnabled(digest, false));
    expect(mocks.triggerJob).not.toHaveBeenCalled();
    expect(mocks.updateJob).not.toHaveBeenCalled();
  });

  it("Should refuse Run now and toggle on retired task-target automations", async () => {
    const { result } = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(result.current.items).toHaveLength(7));
    const retired = result.current.items.find(item => item.id === "dependency-review")!;

    expect(retired.retiredNote).toBeDefined();
    expect(retired.canRunNow).toBe(false);
    expect(retired.canEdit).toBe(false);
    act(() => result.current.runNow(retired));
    act(() => result.current.toggleEnabled(retired, true));
    expect(mocks.triggerJob).not.toHaveBeenCalled();
    expect(mocks.updateJob).not.toHaveBeenCalled();
  });

  it("Should open the editor for a create deep link and strip its params when it closes", async () => {
    const { result } = renderHook(() => useAutomationsPage({ create: 1, start: "event" }), {
      wrapper: wrapper(),
    });
    await waitFor(() => expect(result.current.editorDialogProps.editor).not.toBeNull());
    expect(result.current.editorDialogProps.editor?.draft.start).toBe("event");
    expect(mocks.navigate.mock.calls.some(([call]) => call.replace === true)).toBe(false);

    act(() => result.current.editorDialogProps.editor?.onCancel());

    await waitFor(() =>
      expect(mocks.navigate.mock.calls.some(([call]) => call.replace === true)).toBe(true)
    );
    const strip = mocks.navigate.mock.calls.find(([call]) => call.replace === true)?.[0];
    expect(strip.search({ create: 1, start: "event", q: "x" })).toEqual({
      create: undefined,
      loop: undefined,
      start: undefined,
      q: "x",
    });
    expect(result.current.editorDialogProps.editor).toBeNull();
  });

  // F1 (QA walk): main.tsx renders under StrictMode, whose development double
  // mount disposes the editor the first effect opened. That reset is not an
  // operator close, so the link reopens instead of being stripped.
  it("Should keep a cold-loaded create link open under StrictMode", async () => {
    const { result } = renderHook(() => useAutomationsPage({ create: 1, start: "event" }), {
      reactStrictMode: true,
      wrapper: wrapper(),
    });
    await waitFor(() => expect(result.current.editorDialogProps.editor).not.toBeNull());
    expect(result.current.editorDialogProps.editor?.draft.start).toBe("event");
    expect(mocks.navigate.mock.calls.some(([call]) => call.replace === true)).toBe(false);
  });

  // F1 (QA walk): a cold load mounts the page before the lens settles and may
  // remount it while the window hydrates. The link must survive both.
  it("F1 keeps a cold-loaded create link open across a lens change and a remount", async () => {
    const search = { create: "loop", start: "schedule", loop: "software-delivery" } as const;
    const first = renderHook(() => useAutomationsPage(search), { wrapper: wrapper() });
    await waitFor(() => expect(first.result.current.editorDialogProps.editor).not.toBeNull());

    // The desktop's project binds after the first resolution: the editor resets, then reopens.
    mocks.activeWorkspaceId = "ws_other";
    first.rerender();
    await waitFor(() =>
      expect(first.result.current.editorDialogProps.editor?.draft).toMatchObject({
        workspace_id: "ws_other",
        loop_target: expect.objectContaining({ loop_name: "software-delivery" }),
      })
    );

    // The window remounts its page: the URL still carries the link, so it opens again.
    first.unmount();
    const second = renderHook(() => useAutomationsPage(search), { wrapper: wrapper() });
    await waitFor(() => expect(second.result.current.editorDialogProps.editor).not.toBeNull());
    expect(second.result.current.editorDialogProps.editor).toMatchObject({
      lockedLoop: "software-delivery",
      draft: { start: "schedule" },
    });
    expect(mocks.navigate.mock.calls.some(([call]) => call.replace === true)).toBe(false);
  });

  it("Should offer routine reviews with existing jobs only when the listing is unfiltered", async () => {
    const { result, rerender } = renderHook(
      ({ search }: { search: Parameters<typeof useAutomationsPage>[0] }) =>
        useAutomationsPage(search),
      { wrapper: wrapper(), initialProps: { search: {} } }
    );
    await waitFor(() => expect(result.current.items.length).toBeGreaterThan(0));
    expect(result.current.suggestionsSource).toEqual({
      kind: "workspace",
      workspaceID: "ws_launch_hq",
    });
    rerender({ search: { start: "schedule" } });
    expect(result.current.suggestionsSource).toBeNull();
  });

  it("Should offer starters only for an empty unfiltered listing of a project or All projects", async () => {
    mocks.listJobs.mockResolvedValue(page("jobs", []));
    mocks.listTriggers.mockResolvedValue(page("triggers", []));

    const workspace = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(workspace.result.current.firstRun).toBe(true));
    expect(workspace.result.current.suggestionsSource).toEqual({
      kind: "workspace",
      workspaceID: "ws_launch_hq",
    });

    mocks.dataScope = { kind: "all" };
    const all = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(all.result.current.firstRun).toBe(true));
    expect(all.result.current.suggestionsSource).toEqual({ kind: "all", workspaceIDs: [] });

    mocks.dataScope = { kind: "user" };
    const user = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(user.result.current.isLoading).toBe(false));
    expect(user.result.current.suggestionsSource).toBeNull();

    mocks.dataScope = { kind: "project", workspaceId: "ws_launch_hq" };
    mocks.aggregate = true;
    const aggregate = renderHook(() => useAutomationsPage({}), { wrapper: wrapper() });
    await waitFor(() => expect(aggregate.result.current.firstRun).toBe(true));
    expect(aggregate.result.current.suggestionsSource).toBeNull();
  });

  it("UT-106 opens a Loop seed with Does fixed and strips it when the operator closes", async () => {
    const { result, rerender } = renderHook(
      ({ search }: { search: Parameters<typeof useAutomationsPage>[0] }) =>
        useAutomationsPage(search),
      {
        initialProps: {
          search: { create: "loop", start: "event", loop: "software-delivery" } as const,
        },
        wrapper: wrapper(),
      }
    );
    await waitFor(() => expect(result.current.editorDialogProps.editor).not.toBeNull());
    expect(result.current.editorDialogProps.editor).toMatchObject({
      lockedLoop: "software-delivery",
      draft: {
        start: "event",
        target_kind: "loop",
        loop_target: expect.objectContaining({ loop_name: "software-delivery" }),
      },
    });

    // The operator closes it: the params leave the URL, and it stays closed.
    act(() => result.current.editorDialogProps.editor?.onCancel());
    await waitFor(() =>
      expect(mocks.navigate.mock.calls.some(([call]) => call.replace === true)).toBe(true)
    );
    const strip = mocks.navigate.mock.calls.find(([call]) => call.replace === true)?.[0];
    expect(
      strip.search({
        create: "loop",
        start: "event",
        loop: "software-delivery",
        scope: "workspace",
      })
    ).toEqual({ create: undefined, loop: undefined, start: undefined, scope: "workspace" });
    rerender({ search: {} as never });
    expect(result.current.editorDialogProps.editor).toBeNull();
  });

  it("Should open a plain create link in User, and turn a Loop seed there into a notice", async () => {
    mocks.activeWorkspaceId = null;
    const created = renderHook(() => useAutomationsPage({ create: 1, start: "schedule" }), {
      wrapper: wrapper(),
    });
    await waitFor(() => expect(created.result.current.editorDialogProps.editor).not.toBeNull());
    expect(created.result.current.editorDialogProps.editor?.draft).toMatchObject({
      start: "schedule",
      scope: "global",
    });
    created.unmount();
    mocks.navigate.mockClear();

    const seeded = renderHook(
      () => useAutomationsPage({ create: "loop", loop: "software-delivery" }),
      { wrapper: wrapper() }
    );
    await waitFor(() =>
      expect(mocks.toast.info).toHaveBeenCalledWith("Pick a project to automate a Loop.")
    );
    expect(seeded.result.current.editorDialogProps.editor).toBeNull();
    const strip = mocks.navigate.mock.calls.find(([call]) => call.replace === true)?.[0];
    expect(strip.search({ create: "loop", loop: "software-delivery" })).toEqual({
      create: undefined,
      loop: undefined,
      start: undefined,
    });
  });

  it("Should clear search, every facet and the Start view", async () => {
    const { result } = renderHook(
      () => useAutomationsPage({ start: "event", q: "digest", target: "loop", enabled: true }),
      { wrapper: wrapper() }
    );
    act(() => result.current.clearFilters());
    const update = mocks.navigate.mock.lastCall?.[0];
    expect(update.to).toBe("/automations");
    expect(update.search({ start: "event", q: "digest", target: "loop", view: "cards" })).toEqual({
      start: undefined,
      q: undefined,
      enabled: undefined,
      source: undefined,
      target: undefined,
      loop: undefined,
      view: "cards",
    });
  });
});

describe("mergeAutomationViews", () => {
  it("Should keep a job and a trigger with one name apart, schedule first", () => {
    const job = { ...automationStoryJobs[0], id: "digest", name: "digest" };
    const trigger = { ...automationStoryTriggers[0], id: "digest", name: "digest" };
    const merged = mergeAutomationViews([job], [trigger], toView);
    expect(merged.map(view => view.detailPath)).toEqual([
      "/automations/jobs/digest",
      "/automations/triggers/digest",
    ]);
    expect(mergeAutomationViews([], [trigger], toView)[0]?.kind).toBe("trigger");
  });

  it("Should find no next run when no schedule is on", () => {
    const off = automationStoryJobs.map(job => ({ ...job, enabled: false }));
    expect(soonestNextRun(off.map(toView))).toBeNull();
  });
});
