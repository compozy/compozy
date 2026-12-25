import {
  QueryClient,
  QueryClientProvider,
  QueryObserver,
  type QueryKey,
} from "@tanstack/react-query";
import { act, renderHook } from "@testing-library/react";
import type { ReactNode } from "react";
import { describe, expect, it } from "vitest";

import { loopsKeys } from "@/systems/loops";
import { notificationKeys } from "@/systems/notifications";
import type { ProfileScopeParams } from "@/systems/profiles";

import { useHomeLive, type HomeLiveEventSource } from "../hooks/use-home-live";
import { dashboardKeys } from "../lib/query-keys";
import { homeActivityOptions, homeOverviewOptions } from "../lib/query-options";
import { makeHomeOverview } from "../mocks/fixtures";
import type { HomeActivityEvent } from "../types";

// Every read the home surface makes states its lens, so the stream states one
// too — there is no unscoped home activity.
const SCOPED: ProfileScopeParams = { profile: "default" };
const AGGREGATE: ProfileScopeParams = { all_profiles: true };

class FakeHomeEventSource implements HomeLiveEventSource {
  onmessage: ((event: MessageEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;
  onopen: ((event: Event) => void) | null = null;
  closed = false;
  constructor(readonly url: string) {}

  close() {
    this.closed = true;
  }

  open() {
    this.onopen?.(new Event("open"));
  }

  emit(payload: unknown) {
    this.onmessage?.(new MessageEvent("message", { data: JSON.stringify(payload) }));
  }
}

function activityEvent(id: string, type: string): HomeActivityEvent {
  return {
    id,
    type,
    agent_name: "coder",
    session_id: "sess-1",
    spawn_depth: 0,
    timestamp: "2026-07-23T12:00:00Z",
  } as HomeActivityEvent;
}

function harness() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const sources: FakeHomeEventSource[] = [];
  const factory = (url: string) => {
    const source = new FakeHomeEventSource(url);
    sources.push(source);
    return source;
  };
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
  );
  return { queryClient, sources, factory, wrapper };
}

function observeAggregateReads(
  queryClient: QueryClient,
  revision: () => number,
  seeded = true,
  additionalKeys: QueryKey[] = []
) {
  const keys: QueryKey[] = [
    homeOverviewOptions({ profile: "default" }).queryKey,
    dashboardKeys.summariesRoot(),
    dashboardKeys.attentionNodesRoot(),
    loopsKeys.runsRoot(),
    loopsKeys.requestsRoot(),
    notificationKeys.attentionRoot(),
    ...additionalKeys,
  ];
  let pending: { index: number; settle: (error?: Error) => void }[] = [];
  let requests = 0;
  let cancellations = 0;
  const requestsByQuery = keys.map(() => 0);
  const observers = keys.map((queryKey, index) => {
    const observer = new QueryObserver(queryClient, {
      queryKey,
      initialData: seeded ? 0 : undefined,
      staleTime: Infinity,
      queryFn: ({ signal }) => {
        requests += 1;
        requestsByQuery[index] += 1;
        const captured = revision();
        signal.addEventListener("abort", () => (cancellations += 1), { once: true });
        return new Promise<number>((resolve, reject) => {
          pending.push({ index, settle: error => (error ? reject(error) : resolve(captured)) });
        });
      },
    });
    return { observer, unsubscribe: observer.subscribe(() => {}) };
  });
  return {
    count: keys.length,
    requests: () => requests,
    requestsByQuery: () => [...requestsByQuery],
    cancellations: () => cancellations,
    values: () => keys.map(key => queryClient.getQueryData(key)),
    invalidated: () => keys.map(key => queryClient.getQueryState(key)?.isInvalidated),
    setEnabled: (enabled: boolean) => {
      observers.forEach(({ observer }) => observer.setOptions({ ...observer.options, enabled }));
    },
    release: (error?: Error) => pending.splice(0).forEach(({ settle }) => settle(error)),
    releaseQuery: (index: number) => {
      const selected = pending.filter(read => read.index === index);
      pending = pending.filter(read => read.index !== index);
      selected.forEach(({ settle }) => settle());
    },
    close: () => {
      observers.forEach(({ unsubscribe }) => unsubscribe());
      queryClient.clear();
    },
  };
}

describe("useHomeLive", () => {
  it("Should refresh settled aggregates while another overview variant remains pending", async () => {
    const { queryClient, sources, factory, wrapper } = harness();
    let revision = 1;
    const reads = observeAggregateReads(queryClient, () => revision, true, [
      homeOverviewOptions({ profile: "default", usageWindow: 7 }).queryKey,
    ]);
    const { unmount } = renderHook(
      () => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }),
      { wrapper }
    );
    act(() => sources[0]?.emit(activityEvent("evt-first", "loop.execution.started")));
    await act(async () => {
      for (let index = 1; index < reads.count; index += 1) reads.releaseQuery(index);
    });
    expect(reads.values()).toEqual([0, ...Array(reads.count - 1).fill(1)]);

    act(() => {
      revision = 2;
      sources[0]?.emit(activityEvent("evt-final", "loop.execution.completed"));
    });
    expect(reads.requestsByQuery()).toEqual([1, ...Array(reads.count - 1).fill(2)]);
    await act(async () => {
      for (let index = 1; index < reads.count; index += 1) reads.releaseQuery(index);
    });
    expect(reads.values()).toEqual([0, ...Array(reads.count - 1).fill(2)]);
    expect(reads.cancellations()).toBe(0);

    await act(async () => reads.releaseQuery(0));
    expect(reads.requestsByQuery()).toEqual(Array(reads.count).fill(2));
    await act(async () => reads.releaseQuery(0));
    expect(reads.values()).toEqual(Array(reads.count).fill(2));
    unmount();
    reads.close();
  });

  it("Should prepend stream events into the activity cache without duplicates", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const key = homeActivityOptions(SCOPED).queryKey;
    queryClient.setQueryData<HomeActivityEvent[]>(key, [activityEvent("evt-1", "message")]);

    renderHook(() => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }), { wrapper });
    expect(sources).toHaveLength(1);
    expect(sources[0]?.url).toBe("/api/logs/stream?profile=default&replay=false");

    act(() => {
      sources[0]?.emit(activityEvent("evt-2", "message"));
      sources[0]?.emit(activityEvent("evt-2", "message"));
    });

    const cached = queryClient.getQueryData<HomeActivityEvent[]>(key);
    expect(cached?.map(event => event.id)).toEqual(["evt-2", "evt-1"]);
  });

  it("Should refresh Loop and Home aggregates immediately on Loop and session lifecycle events", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const overviewKey = homeOverviewOptions({ profile: "default" }).queryKey;
    queryClient.setQueryData(overviewKey, makeHomeOverview());
    queryClient.setQueryData(dashboardKeys.summariesRoot(), { seeded: true });
    queryClient.setQueryData(dashboardKeys.attentionNodesRoot(), { seeded: true });
    queryClient.setQueryData(loopsKeys.runsRoot(), { seeded: true });
    queryClient.setQueryData(loopsKeys.requestsRoot(), { seeded: true });
    queryClient.setQueryData(notificationKeys.attentionRoot(), { seeded: true });

    renderHook(() => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }), { wrapper });
    act(() => {
      sources[0]?.emit(activityEvent("evt-loop", "loop.execution.completed"));
    });

    expect(queryClient.getQueryState(overviewKey)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(dashboardKeys.summariesRoot())?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(dashboardKeys.attentionNodesRoot())?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(loopsKeys.runsRoot())?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(loopsKeys.requestsRoot())?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(notificationKeys.attentionRoot())?.isInvalidated).toBe(true);
  });

  it("Should coalesce in-flight lifecycle changes and preserve the latest aggregate data", async () => {
    const { queryClient, sources, factory, wrapper } = harness();
    let revision = 0;
    const reads = observeAggregateReads(queryClient, () => revision);
    const { unmount } = renderHook(
      () => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }),
      { wrapper }
    );

    act(() => {
      for (revision = 1; revision <= 100; revision += 1) {
        sources[0]?.emit(activityEvent(`evt-${revision}`, "loop.execution.completed"));
      }
      revision = 100;
    });
    expect(reads.requests()).toBe(reads.count);
    expect(reads.cancellations()).toBe(0);

    await act(async () => reads.release());
    expect(reads.requests()).toBe(reads.count * 2);
    expect(reads.cancellations()).toBe(0);
    await act(async () => reads.release());
    expect(reads.values()).toEqual(Array(reads.count).fill(100));
    expect(reads.requests()).toBe(reads.count * 2);

    unmount();
    reads.close();
  });

  it("Should preserve a trailing refresh after the leading request fails", async () => {
    const { queryClient, sources, factory, wrapper } = harness();
    let revision = 1;
    const reads = observeAggregateReads(queryClient, () => revision);
    const { unmount } = renderHook(
      () => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }),
      { wrapper }
    );
    act(() => {
      sources[0]?.emit(activityEvent("evt-first", "session.started"));
      revision = 2;
      sources[0]?.emit(activityEvent("evt-final", "session.completed"));
    });

    await act(async () => reads.release(new Error("transient network failure")));
    expect(reads.requests()).toBe(reads.count * 2);
    expect(reads.cancellations()).toBe(0);
    await act(async () => reads.release());
    expect(reads.values()).toEqual(Array(reads.count).fill(2));

    unmount();
    reads.close();
  });

  it("Should reconcile queued lifecycle changes after the closing stream read settles", async () => {
    const { queryClient, sources, factory, wrapper } = harness();
    let revision = 1;
    const reads = observeAggregateReads(queryClient, () => revision);
    const { unmount } = renderHook(
      () => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }),
      { wrapper }
    );
    act(() => {
      sources[0]?.emit(activityEvent("evt-first", "loop.execution.started"));
      revision = 2;
      sources[0]?.emit(activityEvent("evt-final", "loop.execution.completed"));
    });
    expect(reads.requests()).toBe(reads.count);

    unmount();
    expect(reads.requests()).toBe(reads.count);
    await act(async () => reads.release());
    expect(reads.requests()).toBe(reads.count * 2);
    expect(reads.cancellations()).toBe(0);
    await act(async () => reads.release());
    expect(reads.values()).toEqual(Array(reads.count).fill(2));
    expect(reads.requests()).toBe(reads.count * 2);
    reads.close();
  });

  it.each(["disabled", "initially empty"] as const)(
    "Should preserve pending lifecycle changes when a %s observer outlives the stream",
    async mode => {
      const { queryClient, sources, factory, wrapper } = harness();
      let revision = 0;
      const reads = observeAggregateReads(queryClient, () => revision, mode !== "initially empty");
      const { unmount } = renderHook(
        () => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }),
        { wrapper }
      );
      act(() => {
        revision = 1;
        sources[0]?.emit(activityEvent("evt-first", "loop.execution.started"));
        revision = 2;
        sources[0]?.emit(activityEvent("evt-final", "loop.execution.completed"));
        if (mode === "disabled") reads.setEnabled(false);
      });
      expect(reads.requests()).toBe(reads.count);
      unmount();
      await act(async () => reads.release());
      if (mode === "disabled") {
        expect(reads.values()).toEqual(Array(reads.count).fill(1));
        expect(reads.invalidated()).toEqual(Array(reads.count).fill(true));
        expect(reads.requests()).toBe(reads.count);
        act(() => reads.setEnabled(true));
      }
      expect(reads.requests()).toBe(reads.count * 2);
      await act(async () => reads.release());
      expect(reads.values()).toEqual(Array(reads.count).fill(2));
      expect(reads.invalidated()).toEqual(Array(reads.count).fill(false));
      reads.close();
    }
  );

  it("Should preserve retired refreshes across profile and QueryClient changes", async () => {
    const { queryClient: originalClient, sources, factory } = harness();
    const replacementClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let queryClient = originalClient;
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    );
    let revision = 1;
    let scope: ProfileScopeParams = SCOPED;
    const retiredReads = observeAggregateReads(originalClient, () => revision);
    const currentReads = observeAggregateReads(replacementClient, () => revision);
    const { rerender, unmount } = renderHook(
      () => useHomeLive({ scope, eventSourceFactory: factory }),
      { wrapper }
    );
    act(() => {
      sources[0]?.emit(activityEvent("evt-old", "loop.execution.started"));
      revision = 2;
      sources[0]?.emit(activityEvent("evt-old-final", "loop.execution.completed"));
    });
    scope = AGGREGATE;
    rerender();
    scope = SCOPED;
    queryClient = replacementClient;
    rerender();
    act(() => {
      revision = 3;
      sources[2]?.emit(activityEvent("evt-current", "loop.execution.started"));
      revision = 4;
      sources[2]?.emit(activityEvent("evt-current-final", "loop.execution.completed"));
    });
    expect(retiredReads.requests()).toBe(retiredReads.count);
    expect(currentReads.requests()).toBe(currentReads.count);

    await act(async () => retiredReads.release());
    expect(retiredReads.requests()).toBe(retiredReads.count * 2);
    expect(currentReads.requests()).toBe(currentReads.count);
    await act(async () => currentReads.release());
    expect(currentReads.requests()).toBe(currentReads.count * 2);
    await act(async () => {
      retiredReads.release();
      currentReads.release();
    });
    expect(retiredReads.values()).toEqual(Array(retiredReads.count).fill(4));
    expect(currentReads.values()).toEqual(Array(currentReads.count).fill(4));
    expect(retiredReads.requests()).toBe(retiredReads.count * 2);
    expect(currentReads.requests()).toBe(currentReads.count * 2);
    expect(retiredReads.cancellations()).toBe(0);
    expect(currentReads.cancellations()).toBe(0);

    unmount();
    retiredReads.close();
    currentReads.close();
  });

  it("Should read the events before the stream start and reconcile the aggregates after a reconnect", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const activityKey = homeActivityOptions(SCOPED).queryKey;
    const overviewKey = homeOverviewOptions({ profile: "default" }).queryKey;
    queryClient.setQueryData<HomeActivityEvent[]>(activityKey, [activityEvent("evt-1", "message")]);
    queryClient.setQueryData(overviewKey, makeHomeOverview());

    renderHook(() => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }), { wrapper });
    act(() => sources[0]?.open());
    expect(queryClient.getQueryState(activityKey)?.isInvalidated).toBe(true);
    expect(queryClient.getQueryState(overviewKey)?.isInvalidated).toBe(false);

    act(() => sources[0]?.open());
    expect(queryClient.getQueryState(overviewKey)?.isInvalidated).toBe(true);
  });

  it("Should throttle overview refreshes for non-lifecycle events", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const overviewKey = homeOverviewOptions({ profile: "default" }).queryKey;
    queryClient.setQueryData(
      overviewKey,
      makeHomeOverview({ generated_at: "2026-07-23T12:00:00Z" })
    );

    renderHook(() => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }), { wrapper });
    act(() => {
      sources[0]?.emit(activityEvent("evt-a", "message"));
    });
    expect(queryClient.getQueryState(overviewKey)?.isInvalidated).toBe(true);

    queryClient.setQueryData(
      overviewKey,
      makeHomeOverview({ generated_at: "2026-07-23T12:01:00Z" })
    );
    act(() => {
      sources[0]?.emit(activityEvent("evt-b", "message"));
    });
    expect(queryClient.getQueryState(overviewKey)?.isInvalidated).toBe(false);
  });

  it("Should reject malformed stream payloads before the cache write", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const key = homeActivityOptions(SCOPED).queryKey;
    queryClient.setQueryData<HomeActivityEvent[]>(key, [activityEvent("evt-1", "message")]);
    const errors: unknown[] = [];
    const onError = (error: unknown) => {
      errors.push(error);
    };

    renderHook(() => useHomeLive({ scope: SCOPED, eventSourceFactory: factory, onError }), {
      wrapper,
    });
    act(() => {
      sources[0]?.emit({ type: "message" });
    });

    expect(errors).toHaveLength(1);
    const cached = queryClient.getQueryData<HomeActivityEvent[]>(key);
    expect(cached?.map(event => event.id)).toEqual(["evt-1"]);
  });

  it("Should reject a stream event whose timestamp is not a real ISO instant", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const key = homeActivityOptions(SCOPED).queryKey;
    queryClient.setQueryData<HomeActivityEvent[]>(key, [activityEvent("evt-1", "message")]);
    const errors: unknown[] = [];
    const onError = (error: unknown) => {
      errors.push(error);
    };

    renderHook(() => useHomeLive({ scope: SCOPED, eventSourceFactory: factory, onError }), {
      wrapper,
    });
    act(() => {
      sources[0]?.emit({ id: "evt-bad", type: "message", timestamp: "yesterday" });
    });

    expect(errors).toHaveLength(1);
    const cached = queryClient.getQueryData<HomeActivityEvent[]>(key);
    expect(cached?.map(event => event.id)).toEqual(["evt-1"]);
  });

  it("Should scope the stream url and close the source on unmount", () => {
    const { sources, factory, wrapper } = harness();
    const { unmount } = renderHook(
      () => useHomeLive({ workspaceId: "ws-1", scope: SCOPED, eventSourceFactory: factory }),
      { wrapper }
    );

    expect(sources[0]?.url).toBe("/api/logs/stream?workspace_id=ws-1&profile=default&replay=false");
    unmount();
    expect(sources[0]?.closed).toBe(true);
  });

  it("Should drop a queued activity frame after the stream closes", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const key = homeActivityOptions(SCOPED).queryKey;
    queryClient.setQueryData<HomeActivityEvent[]>(key, [activityEvent("evt-current", "message")]);
    const { unmount } = renderHook(
      () => useHomeLive({ scope: SCOPED, eventSourceFactory: factory }),
      { wrapper }
    );
    const deliverQueued = sources[0]?.onmessage;
    unmount();
    act(() => {
      deliverQueued?.(
        new MessageEvent("message", {
          data: JSON.stringify(activityEvent("evt-late", "loop.execution.completed")),
        })
      );
    });
    expect(queryClient.getQueryData<HomeActivityEvent[]>(key)?.map(event => event.id)).toEqual([
      "evt-current",
    ]);
  });

  it("Should name the aggregate on the wire rather than falling back to default", () => {
    const { sources, factory, wrapper } = harness();
    renderHook(() => useHomeLive({ scope: AGGREGATE, eventSourceFactory: factory }), { wrapper });

    expect(sources[0]?.url).toBe("/api/logs/stream?all_profiles=true&replay=false");
  });

  it("Should fence retired activity frames across profile changes and returning to the same lens", () => {
    const { queryClient, sources, factory, wrapper } = harness();
    const scopedKey = homeActivityOptions(SCOPED).queryKey;
    const aggregateKey = homeActivityOptions(AGGREGATE).queryKey;
    queryClient.setQueryData<HomeActivityEvent[]>(scopedKey, [activityEvent("evt-1", "message")]);
    queryClient.setQueryData<HomeActivityEvent[]>(aggregateKey, [
      activityEvent("evt-9", "message"),
    ]);

    let scope: ProfileScopeParams = SCOPED;
    const { rerender } = renderHook(() => useHomeLive({ scope, eventSourceFactory: factory }), {
      wrapper,
    });
    expect(sources).toHaveLength(1);
    const deliverRetired = sources[0]?.onmessage;

    scope = AGGREGATE;
    rerender();

    expect(sources).toHaveLength(2);
    expect(sources[0]?.closed).toBe(true);
    expect(sources[1]?.url).not.toBe(sources[0]?.url);

    act(() => {
      sources[1]?.emit(activityEvent("evt-2", "message"));
    });

    expect(queryClient.getQueryData<HomeActivityEvent[]>(aggregateKey)?.map(e => e.id)).toEqual([
      "evt-2",
      "evt-9",
    ]);
    expect(queryClient.getQueryData<HomeActivityEvent[]>(scopedKey)?.map(e => e.id)).toEqual([
      "evt-1",
    ]);

    scope = SCOPED;
    rerender();
    expect(sources).toHaveLength(3);
    expect(sources[2]?.url).toBe(sources[0]?.url);
    act(() => {
      deliverRetired?.(
        new MessageEvent("message", {
          data: JSON.stringify(activityEvent("evt-retired", "loop.execution.completed")),
        })
      );
      sources[2]?.emit(activityEvent("evt-returned", "message"));
    });
    expect(queryClient.getQueryData<HomeActivityEvent[]>(scopedKey)?.map(e => e.id)).toEqual([
      "evt-returned",
      "evt-1",
    ]);
  });
});
