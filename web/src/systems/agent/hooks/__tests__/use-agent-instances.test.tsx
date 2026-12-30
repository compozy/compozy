import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { delay, http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import type { ReactNode } from "react";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { sessionKeys } from "@/systems/session";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { workspaceFixtures } from "@/systems/workspace/mocks";
import { createDeferred } from "@/test/event-recorder";

import {
  fetchAgentInstanceCheckIns,
  fetchAgentInstanceProjectedReports,
} from "../../adapters/agent-instance-api";
import { useTryCheck } from "../use-agent-instance-checks";
import { useSetAgentInstanceSkillAutoApprove } from "../use-agent-instance-skill-auto-approve";
import { agentKeys } from "../../lib/query-keys";
import { agentInstancesOptions } from "../../lib/query-options";
import { agentPayloadFixture, teamItemFixture } from "../../mocks/team-fixtures";
import { agentInstanceFixture } from "../../mocks/instance-fixtures";
import {
  applyAgentInstanceUpdate,
  useAgentInstanceActions,
  useAgentInstanceCapacity,
  useAgentInstances,
  useAgentInstancesState,
  useAgentDefinitionInstances,
  useResumeAgentInstances,
  useMarkAgentInstanceSeen,
} from "../use-agent-instances";
import { useSessionAgentMains } from "../use-session-agent-mains";

const server = setupServer(...profileHandlers);

beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());

const CAPACITY = { default: { limit: 10, active: 2 } };
const defaultList = agentKeys.instanceList("default", ["default"]);

function cached(client: QueryClient) {
  return client.getQueryData<{ instances: unknown[] }>(defaultList)?.instances;
}

describe("applyAgentInstanceUpdate", () => {
  it("Should patch a known instance in place from agent_instance.updated", () => {
    const client = new QueryClient();
    const first = agentInstanceFixture({ id: "a" });
    const second = agentInstanceFixture({ id: "b" });
    client.setQueryData(defaultList, { instances: [first, second], capacity: CAPACITY });
    const { profile_name: _, ...wire } = second;

    applyAgentInstanceUpdate(client, { ...wire, activity: "working" });

    expect(cached(client)).toEqual([first, { ...second, activity: "working" }]);
  });

  it("Should patch every view that holds the instance", () => {
    const client = new QueryClient();
    const row = agentInstanceFixture({ id: "a", profile_name: "work" });
    const work = agentKeys.instanceList("work", ["work"]);
    const aggregate = agentKeys.instanceList("@all", ["default", "work"]);
    client.setQueryData(work, { instances: [row], capacity: {} });
    client.setQueryData(aggregate, { instances: [row], capacity: {} });

    applyAgentInstanceUpdate(client, { ...row, activity: "working" });

    for (const key of [work, aggregate]) {
      expect(client.getQueryData<{ instances: (typeof row)[] }>(key)?.instances[0]?.activity).toBe(
        "working"
      );
    }
  });

  it("Should reread for an instance it hasn't seen", () => {
    const client = new QueryClient();
    client.setQueryData(defaultList, { instances: [], capacity: CAPACITY });
    const invalidate = vi.spyOn(client, "invalidateQueries");

    applyAgentInstanceUpdate(client, agentInstanceFixture());

    expect(invalidate).toHaveBeenCalledWith({ queryKey: agentKeys.instanceLists() });
  });

  it("Should reread the server's count when a row gives back its slot", () => {
    const client = new QueryClient();
    const row = agentInstanceFixture({ id: "a" });
    client.setQueryData(defaultList, { instances: [row], capacity: CAPACITY });
    const invalidate = vi.spyOn(client, "invalidateQueries");

    applyAgentInstanceUpdate(client, { ...row, state: "paused", pause_reason: "fatigue" });

    expect(invalidate).toHaveBeenCalledWith({ queryKey: agentKeys.instanceLists() });
  });
});

describe("instance routes and the selected profile", () => {
  afterEach(() => {
    resetProfileViews();
    server.resetHandlers();
  });

  function wrapper({ children }: { children: ReactNode }) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  }

  it("Should keep every in-flight skill auto-approve update pending until its own response", async () => {
    const first = agentInstanceFixture({ id: "first" });
    const second = agentInstanceFixture({ id: "second" });
    const firstReply = createDeferred<void>();
    const secondReply = createDeferred<void>();
    server.use(
      http.patch("*/api/agent-instances/:id", async ({ params }) => {
        const instance = params.id === first.id ? first : second;
        await (instance === first ? firstReply.promise : secondReply.promise);
        return HttpResponse.json({ instance: { ...instance, skill_auto_approve: true } });
      })
    );
    const { result } = renderHook(useSetAgentInstanceSkillAutoApprove, { wrapper });
    act(() => {
      result.current.mutate({ instance: first, enabled: true });
      result.current.mutate({ instance: second, enabled: true });
    });
    try {
      await waitFor(() =>
        expect(new Set(result.current.pendingInstanceIds)).toEqual(new Set([first.id, second.id]))
      );
      secondReply.resolve();
      await waitFor(() => expect(result.current.pendingInstanceIds).toEqual([first.id]));
      firstReply.resolve();
      await waitFor(() => expect(result.current.pendingInstanceIds).toEqual([]));
    } finally {
      firstReply.resolve();
      secondReply.resolve();
    }
  });

  // Invariant: acknowledgement refreshes server attention in the owning profile; failures propagate.
  // Owner: instance mutation hooks; canonical HTTP boundary suite.
  it("Should refresh attention after marking seen in the instance profile", async () => {
    let attention = true;
    const profiles: string[] = [];
    server.use(
      http.get("*/api/agent-instances", () =>
        HttpResponse.json({
          instances: [agentInstanceFixture({ id: "seen", needs_attention: attention })],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 1,
        })
      ),
      http.post("*/api/agent-instances/:id/away", ({ request }) => {
        profiles.push(new URL(request.url).searchParams.get("profile") ?? "");
        attention = false;
        return HttpResponse.json({ last_seen_at: "2026-11-08T00:00:00Z" });
      })
    );
    const { result } = renderHook(
      () => ({
        instances: useQuery(agentInstancesOptions("work", ["work"])).data?.instances ?? [],
        seen: useMarkAgentInstanceSeen(),
      }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.instances[0]?.needs_attention).toBe(true));
    await act(async () => {
      await result.current.seen.mutateAsync(result.current.instances[0]!);
    });
    await waitFor(() => expect(result.current.instances[0]?.needs_attention).toBe(false));
    expect(profiles).toEqual(["work"]);
  });

  // Invariant: the mark clears failures only, so unanswered proposals keep the main session in
  // Needs you. Owner: instance mutation hooks.
  it.each([
    { proposals: 0, checks: false, turn: undefined, column: "done", badge: "idle" },
    { proposals: 0, checks: true, turn: undefined, column: "waiting", badge: "waiting" },
    { proposals: 0, checks: true, turn: "turn-1", column: "working", badge: "running" },
    { proposals: 2, checks: true, turn: "turn-1", column: "needs_you", badge: "needs-attention" },
  ])(
    "Should show the main session in $column with $proposals unanswered proposals, checks=$checks and turn=$turn",
    async ({ proposals, checks, turn, column, badge }) => {
      server.use(
        http.post("*/api/agent-instances/:id/away", () =>
          HttpResponse.json({ last_seen_at: "2026-11-08T00:00:00Z" })
        )
      );
      const client = new QueryClient();
      const main = {
        ...primarySessionFixture,
        state: "active",
        badge: "needs-attention",
        board_column: "needs_you",
        attention_dismissible: true,
        attention_acknowledgeable: false,
        activity: turn ? { turn_id: turn } : undefined,
        instance_summary: {
          state: "active",
          pending_proposals_count: proposals,
          pending_skill_reviews_count: 0,
          unread_failures_count: 1,
          checks_enabled: checks,
          active_schedules_count: 0,
        },
      };
      const listKey = sessionKeys.list();
      client.setQueryData(listKey, { pages: [{ sessions: [main] }], pageParams: [undefined] });
      const { result } = renderHook(() => useMarkAgentInstanceSeen(), {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      });
      await act(async () => {
        await result.current.mutateAsync(agentInstanceFixture({ main_session_id: main.id }));
      });
      expect(client.getQueryData(listKey)).toMatchObject({
        pages: [
          {
            sessions: [
              { badge, board_column: column, instance_summary: { unread_failures_count: 0 } },
            ],
          },
        ],
      });
      expect(client.getQueryState(listKey)?.isInvalidated).toBe(true);
    }
  );

  it("Should reject an explicit acknowledgement when the instance disappeared", async () => {
    server.use(
      http.post("*/api/agent-instances/:id/away", () =>
        HttpResponse.json({ error: "Instance no longer exists" }, { status: 404 })
      )
    );
    const { result } = renderHook(() => useMarkAgentInstanceSeen(), { wrapper });
    await act(async () => {
      await expect(result.current.mutateAsync(agentInstanceFixture())).rejects.toThrow(
        "Instance no longer exists"
      );
    });
    await waitFor(() => expect(result.current.isError).toBe(true));
  });

  // Invariant: a late check response cannot replace a newer request or another instance.
  // Owner and canonical suite: agent instance interaction hooks, HTTP I/O boundary.
  it.each([false, true])(
    "Should ignore a stale check when switching instances is %s",
    async switched => {
      const replies: ((response: Response) => void)[] = [];
      server.use(
        http.post(
          "*/api/agent-instances/:id/check",
          () => new Promise<Response>(resolve => replies.push(resolve))
        )
      );
      const { result, rerender } = renderHook(
        ({ id }) => useTryCheck({ id, profile_name: "work" }),
        {
          initialProps: { id: "first" },
          wrapper,
        }
      );
      let first!: Promise<void>;
      act(() => {
        first = result.current.tryIt();
      });
      await waitFor(() => expect(replies).toHaveLength(1));
      if (switched) rerender({ id: "second" });
      let second!: Promise<void>;
      act(() => {
        second = result.current.tryIt();
      });
      await waitFor(() => expect(replies).toHaveLength(2));
      await act(async () => {
        replies[0]!(
          HttpResponse.json({ gate: "would_run", digest: [{ key: "old", summary: "Old" }] })
        );
        await first;
      });
      expect(result.current.state.phase).toBe("running");
      await act(async () => {
        replies[1]!(
          HttpResponse.json({ gate: "would_run", digest: [{ key: "new", summary: "New" }] })
        );
        await second;
      });
      expect(result.current.state).toEqual({
        phase: "result",
        digest: [{ key: "new", summary: "New" }],
        sources: [],
      });
    }
  );

  /** Serves each profile only its own rows, the way the daemon's id and list routes do. */
  function serveProfiles(rows: Record<string, ReturnType<typeof agentInstanceFixture>[]>) {
    const seen: string[] = [];
    server.use(
      http.get("*/api/agent-instances", ({ request }) => {
        const url = new URL(request.url);
        const profile = url.searchParams.get("profile") ?? "default";
        seen.push(`GET ${url.pathname}?profile=${profile}`);
        return HttpResponse.json({
          instances: rows[profile] ?? [],
          next_cursor: "",
          max_active_instances: profile === "work" ? 25 : 10,
          active_count: (rows[profile] ?? []).length,
        });
      }),
      http.post("*/api/agent-instances/:id/pause", ({ params, request }) => {
        const profile = new URL(request.url).searchParams.get("profile") ?? "default";
        seen.push(`POST ${String(params.id)}/pause?profile=${profile}`);
        return HttpResponse.json({ instance: agentInstanceFixture({ id: String(params.id) }) });
      }),
      http.post("*/api/agent-instances", ({ request }) => {
        const profile = new URL(request.url).searchParams.get("profile") ?? "default";
        seen.push(`POST create?profile=${profile}`);
        return HttpResponse.json({ instance: agentInstanceFixture() }, { status: 201 });
      })
    );
    return seen;
  }

  it("Should read and create in the selected profile, never the default", async () => {
    setProfileView({ kind: "profile", profile: "work" });
    const seen = serveProfiles({ work: [agentInstanceFixture({ id: "a" })] });
    const { result } = renderHook(
      () => ({ instances: useAgentInstances(), actions: useAgentInstanceActions() }),
      { wrapper }
    );

    await waitFor(() => expect(result.current.instances[0]?.profile_name).toBe("work"));
    act(() => result.current.actions.add({ agent: "triage", workspace: "@user" }));

    await waitFor(() => expect(seen).toContain("POST create?profile=work"));
    expect(seen).toContain("GET /api/agent-instances?profile=work");
    expect(seen.some(entry => entry.endsWith("profile=default"))).toBe(false);
  });

  // Invariant: a definition sees only its destination profile and resolved project scopes.
  // Owner: instance association hook; canonical agent instance route suite.
  it("Should isolate same-named definitions across projects and profiles", async () => {
    setProfileView({ kind: "aggregate" });
    serveProfiles({
      default: [
        agentInstanceFixture({ id: "mine", workspace_id: "ws-compozy" }),
        agentInstanceFixture({ id: "shadow", workspace_id: "ws-advos" }),
      ],
      marketing: [agentInstanceFixture({ id: "foreign", workspace_id: "ws-compozy" })],
    });
    const agent = agentPayloadFixture({ definition_digest: "mine" });
    server.use(
      http.get("*/api/workspaces", () => HttpResponse.json({ workspaces: workspaceFixtures })),
      http.get("*/api/agents/catalog", () =>
        HttpResponse.json({
          items: [
            teamItemFixture(agent, { scopes: ["ws-compozy"], definition_digest: "mine" }),
            teamItemFixture(
              { definition_digest: "shadow" },
              { scopes: ["ws-advos"], definition_digest: "shadow" }
            ),
          ],
          page: { has_more: false, next_cursor: "" },
        })
      )
    );
    const { result } = renderHook(() => useAgentDefinitionInstances(agent), { wrapper });
    await waitFor(() => expect(result.current.map(instance => instance.id)).toEqual(["mine"]));
  });

  it("Should report the destination profile's slots from the list envelope", async () => {
    setProfileView({ kind: "profile", profile: "work" });
    serveProfiles({ work: [agentInstanceFixture({ id: "a" })] });

    const { result } = renderHook(() => useAgentInstanceCapacity(), { wrapper });

    await waitFor(() => expect(result.current).toEqual({ limit: 25, active: 1, reached: false }));
  });

  // Invariant: under the aggregate, an empty instance list means "none" only after the profile
  // list answered; while it loads the read is unsettled, and once it failed the read is failed.
  // Owner: instance read state; canonical agent instance route suite.
  it("Should keep the aggregate instance read unsettled while profiles load and failed when they fail", async () => {
    setProfileView({ kind: "aggregate" });
    const answer = createDeferred<void>();
    server.use(
      http.get("*/api/profiles", async () => {
        await answer.promise;
        return HttpResponse.json({ error: "profiles unavailable" }, { status: 500 });
      })
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });

    await act(async () => {
      await Promise.resolve();
    });
    expect(result.current).toMatchObject({ instances: [], settled: false, failed: false });

    answer.resolve();
    await waitFor(() => expect(result.current.failed).toBe(true));
    expect(result.current.settled).toBe(true);
  });

  // Invariant (#2471): retrying a failed aggregate read rereads the profile list it needs first;
  // rereading the instances with no profile names would settle on an empty, wrong answer.
  it("Should retry the failed aggregate profile list, then read the agents", async () => {
    setProfileView({ kind: "aggregate" });
    serveProfiles({ default: [agentInstanceFixture({ id: "recovered" })] });
    server.use(
      http.get(
        "*/api/profiles",
        () => HttpResponse.json({ error: "profiles unavailable" }, { status: 500 }),
        { once: true }
      )
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });
    await waitFor(() => expect(result.current.failed).toBe(true));

    act(() => result.current.retry());

    await waitFor(() =>
      expect(result.current.instances.map(instance => instance.id)).toContain("recovered")
    );
    expect(result.current.failed).toBe(false);
  });

  // Invariant (#2471): a retry keeps reporting the failure until its rereads answer, so the drawer
  // or strip showing it, and its focused Retry, never unmount mid-retry.
  it("Should keep the failure while the retried profile list's agents read", async () => {
    setProfileView({ kind: "aggregate" });
    const answer = createDeferred<void>();
    let instanceReads = 0;
    server.use(
      http.get(
        "*/api/profiles",
        () => HttpResponse.json({ error: "profiles unavailable" }, { status: 500 }),
        { once: true }
      ),
      http.get("*/api/agent-instances", async () => {
        instanceReads += 1;
        await answer.promise;
        return HttpResponse.json({
          instances: [agentInstanceFixture({ id: "recovered" })],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 1,
        });
      })
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });
    await waitFor(() => expect(result.current.failed).toBe(true));

    act(() => result.current.retry());
    // The list answered and the agents are being read under their new key: still failed.
    await waitFor(() => expect(instanceReads).toBeGreaterThan(0));
    expect(result.current).toMatchObject({ settled: true, failed: true });

    answer.resolve();
    await waitFor(() =>
      expect(result.current.instances.map(instance => instance.id)).toContain("recovered")
    );
    expect(result.current.failed).toBe(false);
  });

  // Invariant (#2471): a second Retry while the first one's agents still read keeps the hold, so
  // the failure and its focused Retry stay until the agents answer.
  it("Should keep the failure when Retry is pressed again while the agents read", async () => {
    setProfileView({ kind: "aggregate" });
    const answer = createDeferred<void>();
    let instanceReads = 0;
    server.use(
      http.get(
        "*/api/profiles",
        () => HttpResponse.json({ error: "profiles unavailable" }, { status: 500 }),
        { once: true }
      ),
      http.get("*/api/agent-instances", async () => {
        instanceReads += 1;
        await answer.promise;
        return HttpResponse.json({
          instances: [agentInstanceFixture({ id: "recovered" })],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 1,
        });
      })
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });
    await waitFor(() => expect(result.current.failed).toBe(true));

    act(() => result.current.retry());
    // The profile list recovered; the agents are still being read.
    await waitFor(() => expect(instanceReads).toBeGreaterThan(0));
    expect(result.current).toMatchObject({ settled: true, failed: true });

    act(() => result.current.retry());
    expect(result.current).toMatchObject({ settled: true, failed: true });

    answer.resolve();
    await waitFor(() =>
      expect(result.current.instances.map(instance => instance.id)).toContain("recovered")
    );
    expect(result.current.failed).toBe(false);
  });

  // Invariant (#2471): a hold belongs to the profile view it was armed in, so switching profiles
  // while the retried read is still pending never lends the new profile the old failure.
  it("Should not hold a failure for another profile while the retried read is pending", async () => {
    setProfileView({ kind: "aggregate" });
    const never = createDeferred<void>();
    server.use(
      http.get(
        "*/api/profiles",
        () => HttpResponse.json({ error: "profiles unavailable" }, { status: 500 }),
        { once: true }
      ),
      http.get("*/api/agent-instances", async () => {
        await never.promise;
        return HttpResponse.json({
          instances: [],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 0,
        });
      })
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });
    await waitFor(() => expect(result.current.failed).toBe(true));
    act(() => result.current.retry());
    await waitFor(() => expect(result.current).toMatchObject({ settled: true, failed: true }));

    await act(async () => {
      setProfileView({ kind: "profile", profile: "work" });
    });
    await waitFor(() => expect(result.current).toMatchObject({ settled: false, failed: false }));
    never.resolve();
  });

  // Invariant (#2471): a retry that fails again ends its hold, so a later profile switch's pending
  // read reports no failure of its own.
  it("Should not carry a failed retry into the next profile's pending read", async () => {
    setProfileView({ kind: "aggregate" });
    const pending = createDeferred<void>();
    server.use(
      http.get("*/api/profiles", () =>
        HttpResponse.json({ error: "profiles unavailable" }, { status: 500 })
      )
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });
    await waitFor(() => expect(result.current.failed).toBe(true));
    act(() => result.current.retry());
    await waitFor(() => expect(result.current).toMatchObject({ settled: true, failed: true }));

    // The profile list recovers; the next profile's agents are still being read.
    server.resetHandlers();
    server.use(
      http.get("*/api/agent-instances", async () => {
        await pending.promise;
        return HttpResponse.json({
          instances: [],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 0,
        });
      })
    );
    await act(async () => {
      setProfileView({ kind: "profile", profile: "work" });
    });
    await waitFor(() => expect(result.current).toMatchObject({ settled: false, failed: false }));
    pending.resolve();
  });

  // Invariant (#2471): a remote retry whose profile list comes back with the same names still
  // rereads the failed agents read; its key does not change, so nothing else would.
  it("Should reread a remote computer's failed agents after its profile list answers again", async () => {
    const remote = "cmp_devbox";
    let instancesDown = true;
    server.use(
      http.get(`*/c/${remote}/api/agent-instances`, () =>
        instancesDown
          ? HttpResponse.json({ error: "instances unavailable" }, { status: 500 })
          : HttpResponse.json({
              instances: [agentInstanceFixture({ id: "remote-agent" })],
              next_cursor: "",
              max_active_instances: 10,
              active_count: 1,
            })
      )
    );
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const own = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const { result } = renderHook(() => useAgentInstancesState(remote), { wrapper: own });
    await waitFor(() => expect(result.current.failed).toBe(true));

    // The profile list's next read fails too, keeping its names: the list is in error with data.
    server.use(
      http.get(
        `*/c/${remote}/api/profiles`,
        () => HttpResponse.json({ error: "profiles unavailable" }, { status: 500 }),
        { once: true }
      )
    );
    await act(() =>
      client.refetchQueries({
        predicate: query =>
          query.queryKey.includes(remote) && JSON.stringify(query.queryKey).includes("profiles"),
      })
    );

    instancesDown = false;
    act(() => result.current.retry());
    await waitFor(() =>
      expect(result.current.instances.map(instance => instance.id)).toContain("remote-agent")
    );
    expect(result.current.failed).toBe(false);
  });

  // Invariant: a device that may not read the instances still learns which sessions are always-on
  // mains, and an older computer without that read leaves them unknown.
  // Owner: instance read state; canonical agent instance route suite.
  it.each([
    {
      computer: "a computer with the session read",
      answer: () =>
        HttpResponse.json({
          agents: [],
          instances: [{ id: "ainst-1", agent_name: "general", main_session_id: "sess-main" }],
        }),
      mains: [{ id: "ainst-1", agent_name: "general", main_session_id: "sess-main" }],
    },
    {
      computer: "an older computer",
      answer: () => HttpResponse.json({ error: "session not found" }, { status: 404 }),
      mains: undefined,
    },
  ])(
    "Should read the mains with only the sessions permission from $computer",
    async ({ answer, mains }) => {
      const remote = "cmp_devbox";
      const asked = vi.fn<(profile: string | null) => void>();
      server.use(
        http.get(`*/c/${remote}/api/agent-instances`, () =>
          HttpResponse.json(
            { error: "This device needs settings access.", code: "remote_scope_denied" },
            { status: 403 }
          )
        ),
        http.get(`*/c/${remote}/api/sessions/agent-choices`, ({ request }) => {
          asked(new URL(request.url).searchParams.get("profile"));
          return answer();
        })
      );
      const { result } = renderHook(
        () => {
          const read = useAgentInstancesState(remote);
          return { read, limited: useSessionAgentMains("work", remote, read.refused) };
        },
        { wrapper }
      );

      await waitFor(() => expect(asked).toHaveBeenCalledExactlyOnceWith("work"));
      await waitFor(() => expect(result.current.limited).toEqual({ mains, pending: false }));
      expect(result.current.read).toMatchObject({ failed: true, refused: true, instances: [] });
    }
  );

  // Invariant: a profile whose read failed is reported unread, so its instances are unknown.
  // Owner: instance read state; canonical agent instance route suite.
  it("Should report a profile whose instance read failed under the aggregate", async () => {
    setProfileView({ kind: "aggregate" });
    serveProfiles({ default: [] });
    server.use(
      http.get("*/api/agent-instances", ({ request }) =>
        new URL(request.url).searchParams.get("profile") === "marketing"
          ? HttpResponse.json({ error: "profile unavailable" }, { status: 500 })
          : undefined
      )
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });

    await waitFor(() => expect(result.current.settled).toBe(true));
    expect(result.current).toMatchObject({ failed: false, unreadProfiles: ["marketing"] });
  });

  // Invariant (#2471): retrying a partial read keeps its loaded agents and unread profiles, never
  // a failure, while the reread is in flight.
  it("Should not report a failure while a partial read's retry is in flight", async () => {
    setProfileView({ kind: "aggregate" });
    serveProfiles({ default: [agentInstanceFixture({ id: "mine" })] });
    const answer = createDeferred<void>();
    let marketingReads = 0;
    server.use(
      http.get("*/api/agent-instances", async ({ request }) => {
        if (new URL(request.url).searchParams.get("profile") !== "marketing") return undefined;
        marketingReads += 1;
        if (marketingReads === 1) {
          return HttpResponse.json({ error: "profile unavailable" }, { status: 500 });
        }
        await answer.promise;
        return HttpResponse.json({
          instances: [agentInstanceFixture({ id: "theirs" })],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 1,
        });
      })
    );
    const { result } = renderHook(() => useAgentInstancesState(), { wrapper });
    await waitFor(() => expect(result.current.unreadProfiles).toEqual(["marketing"]));

    act(() => result.current.retry());
    await waitFor(() => expect(marketingReads).toBe(2));
    expect(result.current).toMatchObject({
      settled: true,
      failed: false,
      unreadProfiles: ["marketing"],
    });
    expect(result.current.instances.map(instance => instance.id)).toContain("mine");

    answer.resolve();
    await waitFor(() => expect(result.current.unreadProfiles).toEqual([]));
    expect(result.current.instances.map(instance => instance.id)).toContain("theirs");
  });

  it("Should read every profile under the aggregate and act on a row in its own", async () => {
    setProfileView({ kind: "aggregate" });
    const seen = serveProfiles({
      default: [agentInstanceFixture({ id: "mine" })],
      marketing: [agentInstanceFixture({ id: "theirs" })],
    });
    const { result } = renderHook(
      () => ({ instances: useAgentInstances(), actions: useAgentInstanceActions() }),
      { wrapper }
    );

    await waitFor(() => expect(result.current.instances.length).toBe(2));
    const row = result.current.instances.find(item => item.id === "theirs");
    expect(row?.profile_name).toBe("marketing");
    act(() => result.current.actions.pause(row!));

    await waitFor(() => expect(seen).toContain("POST theirs/pause?profile=marketing"));
  });
});

describe("pause, resume and the cached lists", () => {
  afterEach(() => server.resetHandlers());

  function wrapper({ children }: { children: ReactNode }) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  }

  it("Should move a resumed agent in every open view before the lists reread", async () => {
    resetProfileViews();
    const paused = agentInstanceFixture({
      id: "ops",
      state: "paused",
      pause_reason: "unattended",
      needs_attention: true,
    });
    let reads = 0;
    server.use(
      http.get("*/api/agent-instances", async () => {
        reads += 1;
        // Only the first read answers: anything shown after resume came from the resume reply.
        if (reads > 1) await delay("infinite");
        return HttpResponse.json({
          instances: [paused],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 0,
        });
      }),
      http.post("*/api/agent-instances/:id/resume", () => {
        const { profile_name: _, ...wire } = paused;
        return HttpResponse.json({
          instance: { ...wire, state: "active", pause_reason: "", needs_attention: false },
        });
      })
    );
    const { result } = renderHook(
      () => ({ instances: useAgentInstances(), resume: useResumeAgentInstances() }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.instances[0]?.state).toBe("paused"));

    act(() => result.current.resume.mutate([result.current.instances[0]!]));

    await waitFor(() => expect(result.current.instances[0]?.state).toBe("active"));
    expect(result.current.instances[0]?.needs_attention).toBe(false);
  });

  it("Should show a paused agent before the lists reread", async () => {
    resetProfileViews();
    const active = agentInstanceFixture({ id: "ops", state: "active" });
    let reads = 0;
    server.use(
      http.get("*/api/agent-instances", async () => {
        reads += 1;
        if (reads > 1) await delay("infinite");
        return HttpResponse.json({
          instances: [active],
          next_cursor: "",
          max_active_instances: 10,
          active_count: 1,
        });
      }),
      http.post("*/api/agent-instances/:id/pause", () => {
        const { profile_name: _, ...wire } = active;
        return HttpResponse.json({ instance: { ...wire, state: "paused" } });
      })
    );
    const { result } = renderHook(
      () => ({ instances: useAgentInstances(), actions: useAgentInstanceActions() }),
      { wrapper }
    );
    await waitFor(() => expect(result.current.instances[0]?.state).toBe("active"));

    act(() => result.current.actions.pause(result.current.instances[0]!));

    await waitFor(() => expect(result.current.instances[0]?.state).toBe("paused"));
  });
});

describe("fetchAgentInstanceCheckIns", () => {
  it("Should follow the cursor without asking past the daemon's page cap", async () => {
    const limits: string[] = [];
    server.use(
      http.get("*/api/agent-instances/:id/check-ins", ({ request }) => {
        const url = new URL(request.url);
        limits.push(url.searchParams.get("limit") ?? "");
        const start = Number(url.searchParams.get("cursor") ?? 0);
        const size = Number(url.searchParams.get("limit"));
        return HttpResponse.json({
          check_ins: Array.from({ length: size }, (_, index) => ({ id: `c${start + index}` })),
          next_cursor: String(start + size),
        });
      })
    );

    const result = await fetchAgentInstanceCheckIns({ id: "a", profile_name: "default" }, 250);

    expect(limits).toEqual(["100", "100", "50"]);
    expect(result.check_ins).toHaveLength(250);
    expect(result.check_ins[249]?.id).toBe("c249");
  });
});

describe("fetchAgentInstanceProjectedReports", () => {
  it.each(["complete", "cap", "failure"])(
    "Should preserve cursor order and stop on %s",
    async mode => {
      const cursors: string[] = [];
      server.use(
        http.get("*/api/agent-instances/:id/reports", ({ request }) => {
          const cursor = new URL(request.url).searchParams.get("cursor") ?? "0";
          cursors.push(cursor);
          const page = Number(cursor);
          if (mode === "failure" && page === 1) return new HttpResponse(null, { status: 500 });
          return HttpResponse.json({
            reports: [{ id: `report-${page}` }],
            next_cursor: mode === "complete" && page === 2 ? "" : String(page + 1),
          });
        })
      );
      const read = fetchAgentInstanceProjectedReports({ id: "a", profile_name: "default" });
      if (mode === "failure") {
        await expect(read).rejects.toThrow();
        expect(cursors).toEqual(["0", "1"]);
      } else {
        const reports = await read;
        const count = mode === "cap" ? 10 : 3;
        expect(cursors).toEqual(Array.from({ length: count }, (_, index) => String(index)));
        expect(reports.map(report => report.id)).toEqual(
          Array.from({ length: count }, (_, index) => `report-${index}`)
        );
      }
    }
  );
});
