// Suite: session detail polling policy
// Invariant: durable starting sessions converge quickly while terminal sessions stop polling, and a
// session carrying a PR lookup is re-read at least every 60 s, only while the document is visible;
// a profile lens that already answered "not here" for a session found in another profile is not
// re-asked on every event about it (#1184).
// Boundary IN: TanStack session detail query options.
// Boundary OUT: HTTP transport and lifecycle persistence, owned by their adapter/runtime suites.
import {
  deriveDecidedPermissionRequestIds,
  derivePendingClarifyRequestIds,
  derivePendingPermissions,
} from "@compozy/client-core";
import { QueryClient, QueryObserver, type QueryKey } from "@tanstack/react-query";
import type { ThreadMessage } from "@assistant-ui/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { PROFILE_AGGREGATE } from "@/systems/profiles";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";
import { createDeferred } from "@/test/event-recorder";

import { SessionLabelApiError } from "../../adapters/session-labels-api";
import { SessionApiError, SessionNotFoundError } from "../../adapters/session-api-errors";
import { primarySessionFixture } from "../../mocks/fixtures";
import type {
  NormalizedSessionTranscriptEntry,
  SessionInteractionRecord,
  SessionPayload,
} from "../../types";
import {
  MAX_INACTIVE_ARTIFACT_CACHES,
  MAX_INACTIVE_TRANSCRIPT_CACHES,
  pruneInactiveSessionTranscripts,
  pruneInactiveToolArtifacts,
} from "../session-cache-bounds";
import { mirrorSessionDetailToScoped, mirrorSessionScopedToDetail } from "../session-detail-sync";
import { sessionQueryEntry } from "../session-query-policy";
import { indexTranscriptSequences } from "../session-navigation-transcript";
import {
  expiredInteractionsByRequest,
  resolvedInteractionsByRequest,
} from "../session-pending-interactions";
import { transcriptMessageIDs } from "../session-thread-read-model";
import {
  sessionAcrossProfilesOptions,
  sessionCommandsOptions,
  sessionDescendantsOptions,
  sessionClarificationsOptions,
  sessionDetailOptions,
  sessionExpiredInteractionsOptions,
  sessionInputsOptions,
  sessionResolvedInteractionsOptions,
  sessionScopedDetailOptions,
  sessionTranscriptOutlineOptions,
  sessionTranscriptSearchOptions,
  sessionUsageOptions,
  sessionUsageTurnsOptions,
} from "../query-options";
import {
  isSessionBoardQueryKey,
  REMOTE_SESSION_REFETCH_MS,
  sessionBoardPageOptions,
  sessionCatalogOptions,
  sessionCatalogPageQueryOptions,
  sessionFacetsOptions,
  sessionFoldersOptions,
  workspaceLayoutOptions,
} from "../session-catalog-options";
import { invalidateSessionAttention } from "../session-seen-invalidation";
import { dashboardKeys } from "@/systems/dashboard";
import { notificationKeys } from "@/systems/notifications";
import { limitFinishedSessions } from "../all-computers-catalog";
import { sessionKeys } from "../query-keys";
import { sessionCatalogAllPagesOptions } from "../session-catalog-all-pages";
import { recordCatalogChanges } from "../session-catalog-changes";
import {
  sessionArchivedLabelsOptions,
  sessionLabelCatalogOptions,
  sessionRootLabelsOptions,
} from "../session-labels-query-options";
import type { SessionLabelCatalogResponse } from "../session-labels-types";
import { normalizeSessionListFilters } from "../session-list-query";
import { sessionProcessesOptions } from "../session-processes-query-options";
import {
  createSessionLiveQueryInvalidator,
  invalidateSessionLiveQueries,
  invalidateSessionMonitorsQueries,
  invalidateSessionProcessesQueries,
  invalidateSessionMutationQueries,
  invalidateSessionOwnerLabelReads,
  invalidateSessionUsageQueries,
  invalidateWorkspaceSessionCatalog,
  SESSION_DELTA_DETAIL_REFRESH_MS,
} from "../session-query-invalidation";
import {
  rescheduleSessionStreamBackedReads,
  retainSessionStreamLiveness,
  sessionStreamBackedRefetchInterval,
} from "../session-stream-liveness";

function pollingIntervalFor(state: SessionPayload["state"] | undefined): number | false {
  const refetchInterval = sessionDetailOptions("ws_alpha", "sess_1").refetchInterval;
  if (typeof refetchInterval !== "function") {
    throw new Error("Session detail polling must be state-aware");
  }

  const interval = refetchInterval({
    state: { data: state ? ({ state } as SessionPayload) : undefined },
  } as never);
  if (interval === undefined) {
    throw new Error("Session detail polling returned no interval");
  }
  return interval;
}

describe("sessionDetailOptions", () => {
  it("Should stop polling missing sessions even when cached data still says active", () => {
    for (const options of [
      sessionDetailOptions("ws_alpha", "sess_1"),
      sessionScopedDetailOptions("sess_1", { profile: "default" }),
    ]) {
      if (typeof options.refetchInterval !== "function") throw new Error("expected interval");
      for (const error of [new SessionNotFoundError("sess_1"), new SessionApiError("gone", 410)]) {
        expect(
          options.refetchInterval({
            state: { data: { state: "active" }, error },
          } as never)
        ).toBe(false);
      }
      expect(
        options.refetchInterval({
          state: { data: { state: "active" }, error: new SessionApiError("temporary", 503) },
        } as never)
      ).toBe(5000);
    }
  });

  it.each([
    new SessionApiError("Starting", 503, "sess_1", { code: "daemon_starting" }),
    new SessionApiError("404 page not found", 404, "sess_1"),
  ])("Should recover remote reads after %s without a remount", async error => {
    const computerId = "cmp_remote";
    for (const options of [
      sessionDetailOptions("ws_alpha", "sess_1", computerId),
      sessionTranscriptOutlineOptions("ws_alpha", "sess_1", true, computerId),
      sessionInputsOptions("ws_alpha", "sess_1", { sessionState: "active", computerId }),
    ]) {
      if (typeof options.retry !== "function") throw new Error("expected a retry policy");
      expect(options.retry(0, error)).toBe(true);
      expect(options.retry(1, error)).toBe(false);
      expect(options.retry(0, new SessionNotFoundError("sess_1"))).toBe(false);
    }

    vi.useFakeTimers();
    const client = new QueryClient();
    const read = vi.fn(async () => primarySessionFixture).mockRejectedValueOnce(error);
    const observer = new QueryObserver(client, {
      ...sessionScopedDetailOptions(
        primarySessionFixture.id,
        { all_profiles: true },
        { computerId }
      ),
      queryFn: read,
    });
    const unsubscribe = observer.subscribe(() => {});
    try {
      await vi.advanceTimersByTimeAsync(0);
      expect(observer.getCurrentResult().error).toBe(error);
      await vi.advanceTimersByTimeAsync(5_000);
      expect(observer.getCurrentResult().data).toEqual(primarySessionFixture);
      expect(read).toHaveBeenCalledTimes(2);
    } finally {
      unsubscribe();
      client.clear();
      vi.useRealTimers();
    }
  });

  it("Should poll starting sessions rapidly until startup reaches a durable result", () => {
    expect(pollingIntervalFor("starting")).toBe(500);
    expect(pollingIntervalFor("active")).toBe(5_000);
    expect(pollingIntervalFor("stopping")).toBe(5_000);
    expect(pollingIntervalFor("stopped")).toBe(false);
    expect(pollingIntervalFor(undefined)).toBe(false);
  });

  it("UT-072: re-reads a session with a PR lookup every 60 s, never while hidden", () => {
    const lookup = { state: "ok", cause: "", observed_at: null, stale: true } as const;
    for (const options of [
      sessionDetailOptions("ws_alpha", "sess_1"),
      sessionScopedDetailOptions("sess_1", { profile: "default" }),
    ]) {
      if (typeof options.refetchInterval !== "function") throw new Error("expected interval");
      const at = (data: Partial<SessionPayload>) =>
        (options.refetchInterval as (query: never) => number | false)({
          state: { data },
        } as never);
      // A stopped session keeps its chip fresh; a live one keeps its faster cadence.
      expect(at({ state: "stopped", pull_request_lookup: lookup })).toBe(60_000);
      expect(at({ state: "active", pull_request_lookup: lookup })).toBe(5_000);
      // No branch, no lookup: no extra reads.
      expect(at({ state: "stopped", pull_request_lookup: null })).toBe(false);
      // The interval pauses with the document (TanStack's background default).
      expect(options.refetchIntervalInBackground).not.toBe(true);
    }
  });
});

describe("sessionProcessesOptions", () => {
  it("Should isolate profile process data and invalidate every profile after a process change", async () => {
    const client = new QueryClient();
    const first = sessionProcessesOptions("ws_alpha", "sess_1", "default");
    const second = sessionProcessesOptions("ws_alpha", "sess_1", "design");
    client.setQueryData(first.queryKey, {
      supported: true,
      items: [],
      scanned_at: "2026-01-01T00:00:00Z",
    });
    expect(client.getQueryData(second.queryKey)).toBeUndefined();
    client.setQueryData(second.queryKey, {
      supported: false,
      items: [],
      scanned_at: "2026-01-01T00:00:00Z",
    });
    const details = [sessionKeys.byId("sess_1", "default"), sessionKeys.byId("sess_1", "design")];
    for (const key of details) client.setQueryData(key, {});
    const unrelated = sessionKeys.byId("sess_other", "default");
    client.setQueryData(unrelated, {});
    await invalidateSessionProcessesQueries(client, "ws_alpha", "sess_1");
    for (const key of details) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    expect(client.getQueryState(unrelated)?.isInvalidated).toBe(false);
    expect(client.getQueryState(first.queryKey)?.isInvalidated).toBe(true);
    expect(client.getQueryState(second.queryKey)?.isInvalidated).toBe(true);
    client.clear();
  });

  it("Should read a User session's processes, whose workspace id is empty", () => {
    expect(sessionProcessesOptions("", "sess_1", "default").enabled).toBe(true);
    expect(sessionProcessesOptions("ws_alpha", "sess_1", "default").enabled).toBe(true);
    expect(sessionProcessesOptions("", "", "default").enabled).toBe(false);
  });
});

describe("sessionCommandsOptions", () => {
  it("Should key the command catalog by workspace and session", () => {
    const options = sessionCommandsOptions(" ws_alpha ", "sess_1");
    expect(options.queryKey).toEqual([
      "computer",
      "local",
      "session-commands",
      "ws_alpha",
      "sess_1",
    ]);
    expect(options.enabled).toBe(true);
    expect(sessionCommandsOptions("", "sess_1").enabled).toBe(false);
    expect(sessionCommandsOptions("   ", "sess_1").enabled).toBe(false);
    expect(sessionCommandsOptions("ws_alpha", "sess_1", false).enabled).toBe(false);
  });
});

describe("sessionScopedDetailOptions", () => {
  it("Should key the profile-enforced read by the lens so two profiles never share an entry", () => {
    expect(sessionScopedDetailOptions("sess_1", { profile: "marketing" }).queryKey).toEqual([
      "computer",
      "local",
      "sessions",
      "by-id",
      "sess_1",
      "marketing",
    ]);
    expect(sessionScopedDetailOptions("sess_1", { profile: "marketing" }).queryKey).not.toEqual(
      sessionScopedDetailOptions("sess_1", { profile: "default" }).queryKey
    );
  });

  it("Should keep the id above the lens so one mutation can sweep every lens holding it", () => {
    const scoped = sessionScopedDetailOptions("sess_1", { profile: "marketing" }).queryKey;
    const aggregate = sessionAcrossProfilesOptions("sess_1").queryKey;
    // Both live under the same by-id prefix; a mutation knows the session, never
    // which lens some other surface is looking through.
    expect(scoped.slice(0, 5)).toEqual(["computer", "local", "sessions", "by-id", "sess_1"]);
    expect(aggregate.slice(0, 5)).toEqual(["computer", "local", "sessions", "by-id", "sess_1"]);
    expect(scoped).not.toEqual(aggregate);
  });

  it("Should give the aggregate the reserved identity rather than the default profile's", () => {
    expect(sessionAcrossProfilesOptions("sess_1").queryKey).not.toEqual(
      sessionScopedDetailOptions("sess_1", { profile: "default" }).queryKey
    );
  });

  it("Should refuse to run without a lens, because an absent selector resolves default", () => {
    expect(sessionScopedDetailOptions("sess_1", { profile: "" }).enabled).toBe(false);
    expect(sessionScopedDetailOptions("", { profile: "marketing" }).enabled).toBe(false);
  });

  it("Should not retry, so a 404 stays a boundary decision rather than a delay", () => {
    expect(sessionScopedDetailOptions("sess_1", { profile: "marketing" }).retry).toBe(false);
  });

  it("Should stop re-asking a lens that settled a session as another profile's", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const calls = new Map<string, number>();
    // An on-screen read: an active observer, so an invalidation refetches it right away.
    const watch = async (key: readonly unknown[], fail: boolean, owner = "default") => {
      const label = key.join("/");
      const observer = new QueryObserver(client, {
        queryKey: key,
        queryFn: () => {
          calls.set(label, (calls.get(label) ?? 0) + 1);
          return fail
            ? Promise.reject(
                new SessionApiError("not found", 404, undefined, { code: "session_not_found" })
              )
            : Promise.resolve({ profile_name: owner });
        },
      });
      const unsubscribe = observer.subscribe(() => {});
      await vi.waitFor(() => expect(calls.get(label)).toBe(1));
      await vi.waitFor(() => expect(observer.getCurrentResult().isFetching).toBe(false));
      return { count: () => calls.get(label), unsubscribe };
    };
    const foreign = await watch(sessionKeys.byId("sess_1", "open-design"), true);
    const aggregate = await watch(sessionKeys.byId("sess_1", PROFILE_AGGREGATE), false);
    const missing = await watch(sessionKeys.byId("sess_gone", "open-design"), true);
    // The aggregate says the session is this lens's own: a 404 here is not "another profile's".
    const own = await watch(sessionKeys.byId("sess_own", "open-design"), true);
    await watch(sessionKeys.byId("sess_own", PROFILE_AGGREGATE), false, "open-design");

    await invalidateSessionLiveQueries(client, "ws_alpha", "sess_1");
    await invalidateSessionLiveQueries(client, "ws_alpha", "sess_gone");
    await invalidateSessionLiveQueries(client, "ws_alpha", "sess_own");

    expect(foreign.count()).toBe(1);
    expect(aggregate.count()).toBe(2);
    // Missing from every profile is the deletion reconciliation's signal; it still rereads.
    expect(missing.count()).toBe(2);
    expect(own.count()).toBe(2);
    // A later aggregate miss (the session was deleted) keeps its stale data but ends the
    // settlement: the foreign lens rereads again for the deletion path.
    await client
      .fetchQuery({
        queryKey: sessionKeys.byId("sess_1", PROFILE_AGGREGATE),
        queryFn: () => Promise.reject(new SessionNotFoundError("sess_1")),
        staleTime: 0,
      })
      .catch(() => undefined);
    await invalidateSessionLiveQueries(client, "ws_alpha", "sess_1");
    await vi.waitFor(() => expect(foreign.count()).toBe(2));
    for (const read of [foreign, aggregate, missing, own]) read.unsubscribe();
    client.clear();
  });

  it("Should re-ask a settled foreign lens after a profile rename, which can make it the owner", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let lensCalls = 0;
    // The aggregate still names the old owner `a` while the rename reread runs.
    client.setQueryData(sessionKeys.byId("sess_1", PROFILE_AGGREGATE), { profile_name: "a" });
    const lens = new QueryObserver(client, {
      queryKey: sessionKeys.byId("sess_1", "b"),
      queryFn: () => {
        lensCalls += 1;
        return lensCalls === 1
          ? Promise.reject(new SessionNotFoundError("sess_1"))
          : Promise.resolve({ profile_name: "b" });
      },
    });
    const unsubscribe = lens.subscribe(() => {});
    await vi.waitFor(() => expect(lens.getCurrentResult().status).toBe("error"));

    // `a` was renamed to `b`: lens `b` now owns the session, so its settled 404 is stale.
    await invalidateSessionOwnerLabelReads(client);

    expect(lensCalls).toBe(2);
    expect(lens.getCurrentResult().data).toEqual({ profile_name: "b" });
    unsubscribe();
    client.clear();
  });

  it("Should stop polling entirely when the window does not own the live tail", () => {
    const refetchInterval = sessionScopedDetailOptions(
      "sess_1",
      { profile: "marketing" },
      {
        liveTail: false,
      }
    ).refetchInterval;
    if (typeof refetchInterval !== "function") throw new Error("expected a state-aware interval");
    expect(refetchInterval({ state: { data: { state: "active" } } } as never)).toBe(false);
  });
});

describe("User-scope clarification reads", () => {
  it("Should read a User session's questions and interactions, whose workspace id is empty", () => {
    expect(sessionClarificationsOptions("", "sess_1").enabled).toBe(true);
    expect(sessionExpiredInteractionsOptions("", "sess_1").enabled).toBe(true);
    expect(sessionResolvedInteractionsOptions("", "sess_1").enabled).toBe(true);
    expect(sessionClarificationsOptions("", "").enabled).toBe(false);
    expect(sessionClarificationsOptions("", "sess_1", false).enabled).toBe(false);
    expect(sessionExpiredInteractionsOptions("", "").enabled).toBe(false);
    expect(sessionExpiredInteractionsOptions("", "sess_1", { enabled: false }).enabled).toBe(false);
  });
});

describe("sessionResolvedInteractionsOptions", () => {
  const previousRows: SessionInteractionRecord[] = [
    {
      session_id: "sess-1",
      interaction_id: "int-1",
      kind: "permission",
      provider_request_id: "turn_001:perm_1",
      status: "resolved",
      created_at: "2026-09-05T10:00:00Z",
      resolution: "reject-once",
      resolved_by: "operator",
    },
  ];

  function placeholderFrom(
    options: ReturnType<typeof sessionResolvedInteractionsOptions>,
    previousKey: readonly unknown[]
  ) {
    const placeholderData = options.placeholderData;
    if (typeof placeholderData !== "function") throw new Error("expected a scoped placeholder");
    return placeholderData(previousRows, { queryKey: previousKey } as never);
  }

  it("Should fence the read by the decided request ids inside the session's interactions scope", () => {
    const options = sessionResolvedInteractionsOptions("ws_alpha", "sess_1", {
      decidedRequestIds: new Set(["b", "a"]),
    });
    expect(options.queryKey).toEqual([
      "computer",
      "local",
      "sessions",
      "workspace",
      "ws_alpha",
      "detail",
      "sess_1",
      "interactions",
      "resolved",
      ["a", "b"],
    ]);
    expect(sessionResolvedInteractionsOptions("", "").enabled).toBe(false);
    expect(
      sessionResolvedInteractionsOptions("ws_alpha", "sess_1", { enabled: false }).enabled
    ).toBe(false);
  });

  it("Should keep previous rows only across a fence change in the same workspace and session", () => {
    const previous = sessionResolvedInteractionsOptions("ws_alpha", "sess_1", {
      decidedRequestIds: new Set(["turn_001:perm_1"]),
    });
    const next = sessionResolvedInteractionsOptions("ws_alpha", "sess_1", {
      decidedRequestIds: new Set(["turn_001:perm_1", "turn_001:perm_2"]),
    });

    expect(placeholderFrom(next, previous.queryKey)).toBe(previousRows);
  });

  it("Should never present another session's or workspace's rows while the new read is in flight", () => {
    const previous = sessionResolvedInteractionsOptions("ws_alpha", "sess_1", {
      decidedRequestIds: new Set(["turn_001:perm_1"]),
    });
    const otherSession = sessionResolvedInteractionsOptions("ws_alpha", "sess_2", {
      decidedRequestIds: new Set(["turn_001:perm_1"]),
    });
    const otherWorkspace = sessionResolvedInteractionsOptions("ws_beta", "sess_1", {
      decidedRequestIds: new Set(["turn_001:perm_1"]),
    });

    expect(placeholderFrom(otherSession, previous.queryKey)).toBeUndefined();
    expect(placeholderFrom(otherWorkspace, previous.queryKey)).toBeUndefined();
    expect(placeholderFrom(otherSession, [])).toBeUndefined();
  });
});

// Owner: session query policy; transport and daemon lifecycle are covered by integration suites.
describe("sessionInputsOptions", () => {
  it("Should read stopped queues once and poll only live sessions", () => {
    for (const state of ["starting", "active", "stopping", "stopped", undefined] as const) {
      const options = sessionInputsOptions("ws_alpha", "sess_1", { sessionState: state });
      expect(options.enabled).toBe(true);
      if (typeof options.refetchInterval !== "function")
        throw new Error("expected lifecycle polling");
      expect(options.refetchInterval({ state: { error: null } } as never)).toBe(
        state && state !== "stopped" ? 5_000 : false
      );
    }
  });

  it("Should stop retrying terminal queue responses while preserving backend failures", () => {
    const options = sessionInputsOptions("ws_alpha", "sess_1", {
      sessionState: "active",
      refetchInterval: 1_000,
    });
    if (typeof options.refetchInterval !== "function" || typeof options.retry !== "function") {
      throw new Error("expected bounded error policy");
    }
    for (const error of [
      new SessionNotFoundError("sess_1"),
      new SessionApiError("gone", 410),
      new SessionApiError("stopped", 400, "sess_1", { code: "session_not_promptable" }),
    ]) {
      expect(options.retry(0, error)).toBe(false);
      expect(options.refetchInterval({ state: { error } } as never)).toBe(false);
    }
    const error = new SessionApiError("queue storage failed", 500);
    expect(options.retry(0, error)).toBe(true);
    expect(options.retry(1, error)).toBe(false);
    expect(options.refetchInterval({ state: { error } } as never)).toBe(1_000);
    expect(sessionInputsOptions("ws_alpha", "sess_2").queryKey).not.toEqual(options.queryKey);
  });
});

// Owner: session query policy. A live session stream invalidates these reads as they change,
// so every stream-backed read drops to the safety cadence while that session's stream is live.
describe("stream-backed session reads", () => {
  it("Should keep a remote stream's cadence and invalidations on its computer", async () => {
    const client = new QueryClient();
    const computerId = "cmp_remote";
    const workspaceId = "ws_alpha";
    const sessionId = "sess_shared";
    const local = sessionDetailOptions(workspaceId, sessionId);
    const remote = sessionDetailOptions(workspaceId, sessionId, computerId);
    const session = { ...primarySessionFixture, id: sessionId, workspace_id: workspaceId };
    const release = retainSessionStreamLiveness(sessionId, computerId);
    try {
      client.setQueryData(local.queryKey, session);
      client.setQueryData(remote.queryKey, session);

      expect(sessionStreamBackedRefetchInterval(sessionId, "active", computerId)).toBe(30_000);
      expect(sessionStreamBackedRefetchInterval(sessionId, "active")).toBe(5_000);

      await invalidateSessionLiveQueries(client, workspaceId, sessionId, computerId);
      expect(client.getQueryState(remote.queryKey)?.isInvalidated).toBe(true);
      expect(client.getQueryState(local.queryKey)?.isInvalidated).toBe(false);
    } finally {
      release();
      client.clear();
    }
  });

  // Invariant: losing the live edge re-arms every mounted read and profile lens
  // for that session immediately, without fetching or touching another session.
  // Owning layer: session query policy; canonical suite: stream-backed reads.
  it("Should rearm scoped observers with custom hashes when the stream stops", async () => {
    vi.useFakeTimers();
    const client = new QueryClient({
      defaultOptions: {
        queries: {
          gcTime: Infinity,
          staleTime: Infinity,
          queryKeyHashFn: key => `custom:${JSON.stringify(key)}`,
        },
      },
    });
    const sessionId = "sess_rearm";
    const release = retainSessionStreamLiveness(sessionId);
    const requests = vi.fn(async () => ({ state: "active" }));
    const targetKeys = [
      sessionKeys.detail("ws_alpha", sessionId),
      sessionKeys.inputQueue("ws_alpha", sessionId),
      sessionKeys.usage("ws_alpha", sessionId),
      sessionKeys.usageTurns("ws_alpha", sessionId),
      sessionKeys.byId(sessionId, "profile-a"),
      sessionKeys.byId(sessionId, "profile-b"),
    ];
    const unsubscribes = targetKeys.map(queryKey => {
      const observer = new QueryObserver(client, {
        queryKey,
        queryFn: requests,
        initialData: { state: "active" },
        refetchInterval: () => sessionStreamBackedRefetchInterval(sessionId, "active"),
      });
      return observer.subscribe(() => undefined);
    });
    const unrelated = vi.fn(async () => ({ state: "active" }));
    const otherObserver = new QueryObserver(client, {
      queryKey: sessionKeys.detail("ws_alpha", "other-session"),
      queryFn: unrelated,
      initialData: { state: "active" },
      refetchInterval: 30_000,
    });
    unsubscribes.push(otherObserver.subscribe(() => undefined));
    try {
      release();
      rescheduleSessionStreamBackedReads(client, "ws_alpha", sessionId);
      expect(requests).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(4_999);
      expect(requests).not.toHaveBeenCalled();
      await vi.advanceTimersByTimeAsync(1);
      expect(requests).toHaveBeenCalledTimes(6);
      expect(unrelated).not.toHaveBeenCalled();
    } finally {
      release();
      for (const unsubscribe of unsubscribes) unsubscribe();
      client.clear();
      vi.useRealTimers();
    }
  });

  function cadences(sessionId: string, state: SessionPayload["state"]) {
    const call = (interval: unknown, query: unknown) => {
      if (interval === false) return false;
      if (typeof interval !== "function") throw new Error("expected a stream-aware cadence");
      return interval(query as never) as number | false;
    };
    const data = { state: { data: { state } as SessionPayload, error: null } };
    return {
      detail: call(sessionDetailOptions("ws_alpha", sessionId).refetchInterval, data),
      byId: call(
        sessionScopedDetailOptions(sessionId, { all_profiles: true }).refetchInterval,
        data
      ),
      inputs: call(
        sessionInputsOptions("ws_alpha", sessionId, { sessionState: state }).refetchInterval,
        data
      ),
      controlPollInputs: call(
        sessionInputsOptions("ws_alpha", sessionId, { sessionState: state, refetchInterval: 1_000 })
          .refetchInterval,
        data
      ),
      usage: call(sessionUsageOptions("ws_alpha", sessionId, state).refetchInterval, data),
      usageTurns: call(
        sessionUsageTurnsOptions("ws_alpha", sessionId, state).refetchInterval,
        data
      ),
    };
  }

  it("Should use the safety cadence only while the session's own stream is live", () => {
    const fallback = {
      detail: 5_000,
      byId: 5_000,
      inputs: 5_000,
      controlPollInputs: 1_000,
      usage: 5_000,
      usageTurns: 5_000,
    };
    expect(cadences("sess_stream", "active")).toEqual(fallback);

    const release = retainSessionStreamLiveness("sess_stream");
    const second = retainSessionStreamLiveness("sess_stream");
    try {
      expect(cadences("sess_stream", "active")).toEqual({
        detail: 30_000,
        byId: 30_000,
        inputs: 30_000,
        controlPollInputs: 1_000,
        usage: 30_000,
        usageTurns: 30_000,
      });
      expect(cadences("sess_stream", "starting").detail).toBe(500);
      expect(
        Object.values(cadences("sess_stream", "stopped")).every(value => value === false)
      ).toBe(true);
      expect(cadences("sess_other", "active")).toEqual(fallback);
      release();
      release();
      expect(cadences("sess_stream", "active").detail).toBe(30_000);
    } finally {
      release();
      second();
    }
    expect(cadences("sess_stream", "active")).toEqual(fallback);
  });
});

// Invariant: each wake rereads its active read models once, invalidates inactive siblings,
// and preserves all other workspace/session data. A session's row also lives in the All projects
// aggregate, so every catalog wake reaches it too. A profile rename relabels every row a catalog,
// by-id lens, or detail read holds, in every workspace, without touching transcript-side reads
// (#1220). Owner: canonical Query cache boundaries.
describe("session read invalidation", () => {
  it("Invalidates only the remote navigation cache for the same workspace and session IDs", async () => {
    const client = new QueryClient();
    const workspace = "ws_shared";
    const session = "sess_shared";
    const computerId = "cmp_navigation";
    const pairs: readonly (readonly [QueryKey, QueryKey])[] = [
      [
        sessionTranscriptOutlineOptions(workspace, session).queryKey,
        sessionTranscriptOutlineOptions(workspace, session, true, computerId).queryKey,
      ],
      [
        sessionTranscriptSearchOptions(workspace, session, "shared").queryKey,
        sessionTranscriptSearchOptions(workspace, session, "shared", undefined, computerId)
          .queryKey,
      ],
    ] as const;
    for (const [local, remote] of pairs) {
      client.setQueryData(local, { label: "Local conversation" });
      client.setQueryData(remote, { label: "Remote conversation" });
    }

    await invalidateSessionMutationQueries(client, workspace, session, computerId);
    for (const [local, remote] of pairs) {
      expect(client.getQueryData(local)).toEqual({ label: "Local conversation" });
      expect(client.getQueryState(local)?.isInvalidated).toBe(false);
      expect(client.getQueryData(remote)).toEqual({ label: "Remote conversation" });
      expect(client.getQueryState(remote)?.isInvalidated).toBe(true);
    }
  });

  const keys = {
    detail: sessionKeys.detail("ws", "session"),
    history: sessionKeys.history("ws", "session"),
    inputs: sessionKeys.inputQueue("ws", "session"),
    usage: sessionKeys.usage("ws", "session"),
    usageTurns: sessionKeys.usageTurns("ws", "session"),
    transcript: sessionKeys.transcript("ws", "session"),
    goal: sessionKeys.goal("ws", "session"),
    profile: sessionKeys.byId("session", "profile"),
    otherProfile: sessionKeys.byId("session", "other-profile"),
    catalog: sessionKeys.list({ workspace_id: "ws" }),
    folders: sessionKeys.folders("ws", "profile"),
    aggregate: sessionKeys.list(),
    otherCatalog: sessionKeys.list({ workspace_id: "other-ws" }),
    otherSession: sessionKeys.detail("ws", "other-session"),
    otherWorkspace: sessionKeys.detail("other-ws", "session"),
    otherUsage: sessionKeys.usage("ws", "other-session"),
    otherOwner: sessionKeys.byId("other-session", "profile"),
    usageDescendant: [...sessionKeys.usage("ws", "session"), "descendant"],
  };
  it("Should preserve exact wake scope with a configured query hash and newly retained reads", async () => {
    const client = new QueryClient({
      defaultOptions: {
        queries: {
          retry: false,
          staleTime: Infinity,
          queryKeyHashFn: queryKey => `session-test:${JSON.stringify(queryKey)}`,
        },
      },
    });
    const monitorKey = sessionKeys.monitors("ws", "session");
    const otherKey = sessionKeys.monitors("other-ws", "session");
    const descendantKey = [...monitorKey, "descendant"];
    try {
      // A wake before first use must not materialize a query or suppress a later wake.
      await invalidateSessionMonitorsQueries(client, "ws", "session");
      expect(client.getQueryState(monitorKey)).toBeUndefined();
      for (const queryKey of [monitorKey, otherKey, descendantKey])
        client.setQueryData(queryKey, "retained");
      await invalidateSessionMonitorsQueries(client, "ws", "session");
      expect(client.getQueryState(monitorKey)?.isInvalidated).toBe(true);
      expect(client.getQueryState(otherKey)?.isInvalidated).toBe(false);
      expect(client.getQueryState(descendantKey)?.isInvalidated).toBe(false);
    } finally {
      client.clear();
    }
  });
  it.each([
    { name: "usage", key: keys.usage, invalidate: invalidateSessionUsageQueries },
    {
      name: "monitors",
      key: sessionKeys.monitors("ws", "session"),
      invalidate: invalidateSessionMonitorsQueries,
    },
  ])(
    "Should complete a $name read in progress and collect the wakes with one more read",
    async ({ key, invalidate }) => {
      const client = new QueryClient();
      const reads: Array<{ signal: AbortSignal; resolve: (value: string) => void }> = [];
      const secondRead = createDeferred<void>();
      client.setQueryData(key, "before");
      const unsubscribe = new QueryObserver(client, {
        queryKey: key,
        staleTime: Infinity,
        queryFn: ({ signal }) =>
          new Promise<string>(resolve => {
            reads.push({ signal, resolve });
            if (reads.length === 2) secondRead.resolve();
          }),
      }).subscribe(() => undefined);
      try {
        const wakes = Promise.all([1, 2, 3].map(() => invalidate(client, "ws", "session")));
        expect(reads).toHaveLength(1);
        expect(reads[0]!.signal.aborted).toBe(false);
        reads[0]!.resolve("first");
        await secondRead.promise;
        expect(client.getQueryData(key)).toBe("first");
        reads[1]!.resolve("second");
        await wakes;
        expect(client.getQueryData(key)).toBe("second");
        expect(reads).toHaveLength(2);
      } finally {
        unsubscribe();
        client.clear();
      }
    }
  );
  it.each([
    { name: "hash function", options: { queryKeyHashFn: () => "custom-monitor" } },
    { name: "explicit hash", options: { queryHash: "custom-monitor" } },
  ])("Should invalidate exact reads with a per-query $name", async ({ options }) => {
    const client = new QueryClient();
    const queryKey = sessionKeys.monitors("ws", "session");
    const queryFn = vi.fn(async () => "after");
    const observer = new QueryObserver(client, {
      queryKey,
      queryFn,
      initialData: "before",
      staleTime: Infinity,
      ...options,
    });
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      client.setQueryData(queryKey, "inactive-copy");
      await invalidateSessionMonitorsQueries(client, "ws", "session");
      expect(queryFn).toHaveBeenCalledTimes(1);
      expect(observer.getCurrentResult().data).toBe("after");
      expect(client.getQueryState(queryKey)?.isInvalidated).toBe(true);
    } finally {
      unsubscribe();
      client.clear();
    }
  });
  for (const testCase of [
    {
      name: "live",
      invalidate: invalidateSessionLiveQueries,
      affected: [
        "detail",
        "history",
        "inputs",
        "profile",
        "otherProfile",
        "catalog",
        "folders",
        "aggregate",
      ],
    },
    {
      name: "catalog",
      invalidate: (client: QueryClient, ws: string) =>
        invalidateWorkspaceSessionCatalog(client, ws),
      affected: ["catalog", "folders", "aggregate"],
    },
    {
      // A session outside any project lists only in the aggregate.
      name: "projectless catalog",
      invalidate: (client: QueryClient) => invalidateWorkspaceSessionCatalog(client, ""),
      affected: ["aggregate"],
    },
    {
      name: "mutation",
      invalidate: invalidateSessionMutationQueries,
      affected: [
        "detail",
        "history",
        "inputs",
        "usage",
        "usageTurns",
        "transcript",
        "goal",
        "profile",
        "otherProfile",
        "catalog",
        "folders",
        "aggregate",
        "usageDescendant",
      ],
    },
    { name: "usage", invalidate: invalidateSessionUsageQueries, affected: ["usage", "usageTurns"] },
    {
      // The All profiles catalog keys on the aggregate, not a name, so the rename moves no key.
      name: "profile rename",
      invalidate: (client: QueryClient) => invalidateSessionOwnerLabelReads(client),
      affected: [
        "detail",
        "profile",
        "otherProfile",
        "catalog",
        "folders",
        "aggregate",
        "otherCatalog",
        "otherSession",
        "otherWorkspace",
        "otherOwner",
      ],
    },
  ]) {
    it(`Should preserve the ${testCase.name} wake scope for active and inactive reads`, async () => {
      const client = new QueryClient({
        defaultOptions: { queries: { staleTime: Infinity, retry: false } },
      });
      const unsubscribers: (() => void)[] = [];
      const reads = Object.entries(keys).map(([name, queryKey], index) => {
        client.setQueryData(queryKey, "before");
        const queryFn = vi.fn(async () => "after");
        const active = index % 2 === 0;
        if (active) {
          const observer = new QueryObserver(client, { queryKey, queryFn });
          unsubscribers.push(observer.subscribe(() => undefined));
        }
        return { name, queryKey, queryFn, active };
      });
      try {
        await testCase.invalidate(client, "ws", "session");
        for (const { name, queryKey, queryFn, active } of reads) {
          const affected = testCase.affected.includes(name);
          expect(queryFn, name).toHaveBeenCalledTimes(active && affected ? 1 : 0);
          expect(client.getQueryData(queryKey), name).toBe(active && affected ? "after" : "before");
          expect(client.getQueryState(queryKey)?.isInvalidated, name).toBe(!active && affected);
        }
      } finally {
        for (const unsubscribe of unsubscribers) unsubscribe();
        client.clear();
      }
    });
  }
});

/** The poll that a read asks for after it succeeded. */
function settledReadInterval({ refetchInterval }: { refetchInterval?: unknown }): unknown {
  return typeof refetchInterval === "function"
    ? refetchInterval({ state: { status: "success" } })
    : refetchInterval;
}

describe("computer-scoped catalog, facets, folder and layout keys (T-F1)", () => {
  it("Should prefix remote folder, layout, facets, board and descendant keys with ['computer', id] and poll remote facets/pages at 15 s", () => {
    const folders = sessionFoldersOptions(
      { workspaceId: "ws_alpha", profile: "default" },
      "cmp_dev"
    );
    const localFolders = sessionFoldersOptions({ workspaceId: "ws_alpha", profile: "default" });
    expect(folders.queryKey.slice(0, 2)).toEqual(["computer", "cmp_dev"]);
    expect(localFolders.queryKey.slice(0, 2)).toEqual(["computer", "local"]);

    const layout = workspaceLayoutOptions("default", "cmp_dev");
    const localLayout = workspaceLayoutOptions("default");
    expect(layout.queryKey.slice(0, 2)).toEqual(["computer", "cmp_dev"]);
    expect(localLayout.queryKey.slice(0, 2)).toEqual(["computer", "local"]);

    const facets = sessionFacetsOptions({ all_profiles: true }, "cmp_dev");
    expect(facets.queryKey.slice(0, 2)).toEqual(["computer", "cmp_dev"]);
    // No catalog stream of cmp_dev is live here, so both reads poll.
    expect(settledReadInterval(facets)).toBe(REMOTE_SESSION_REFETCH_MS);
    expect(sessionFacetsOptions({ all_profiles: true }).refetchInterval).toBeUndefined();

    const page = sessionCatalogOptions({ all_profiles: true }, "cmp_dev");
    expect(settledReadInterval(page)).toBe(REMOTE_SESSION_REFETCH_MS);
    expect(sessionCatalogOptions({ all_profiles: true }).refetchInterval).toBeUndefined();

    const board = sessionBoardPageOptions({ board_column: ["working"] }, "cmp_dev");
    const localBoard = sessionBoardPageOptions({ board_column: ["working"] });
    expect(board.queryKey.slice(0, 2)).toEqual(["computer", "cmp_dev"]);
    expect(isSessionBoardQueryKey(board.queryKey)).toBe(true);
    expect(isSessionBoardQueryKey(localBoard.queryKey)).toBe(true);

    const descendants = sessionDescendantsOptions(primarySessionFixture, "cmp_dev");
    expect(descendants.queryKey.slice(0, 2)).toEqual(["computer", "cmp_dev"]);
  });
});

describe("sessionCatalogAllPagesOptions", () => {
  const PAGE_ROWS = 100;
  const isDone = (query: URLSearchParams) => query.getAll("board_column").join() === "done";

  /** A daemon with this many open and finished sessions. The cursor is the index of the next row. */
  function serveCatalog(open: number, done: number, fails: (query: URLSearchParams) => boolean) {
    const requests: URLSearchParams[] = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input);
        const query = new URL(url, "http://localhost").searchParams;
        requests.push(query);
        if (fails(query)) return Response.json({ error: "busy" }, { status: 503 });
        const total = isDone(query) ? done : open;
        const start = Number(query.get("cursor") ?? 0);
        const end = Math.min(total, start + PAGE_ROWS);
        const name = isDone(query) ? "done" : "open";
        return Response.json({
          sessions: Array.from({ length: end - start }, (_, index) => ({
            ...primarySessionFixture,
            id: `${name}-${start + index}`,
          })),
          ancestors: [],
          page: {
            limit: PAGE_ROWS,
            has_more: end < total,
            ...(end < total ? { next_cursor: String(end) } : {}),
            ...(query.get("skip_total") === "true" ? {} : { total }),
          },
        });
      })
    );
    return requests;
  }

  const readAll = async (client: QueryClient) => {
    const options = sessionCatalogAllPagesOptions({});
    const error = await client.fetchQuery(options).then(
      () => null,
      (reason: unknown) => reason
    );
    return { error, data: client.getQueryData(options.queryKey) };
  };

  afterEach(() => vi.unstubAllGlobals());

  // Invariant: only finished sessions have a limit. Owning layer: session query policy.
  it("Should read every open session and only the newest 2,000 finished ones", async () => {
    const requests = serveCatalog(2_150, 2_340, () => false);
    const { error, data } = await readAll(new QueryClient());
    expect(error).toBeNull();
    const ids = new Set(data?.sessions.map(({ id }) => id));
    expect([...ids].filter(id => id.startsWith("open-"))).toHaveLength(2_150);
    expect([...ids].filter(id => id.startsWith("done-"))).toHaveLength(2_000);
    expect(data?.finishedBeyondLimit).toBe(340);
    expect(requests.filter(isDone)).toHaveLength(20);
  });

  it("Should keep the open sessions when a page of the finished ones fails", async () => {
    serveCatalog(120, 10, isDone);
    const { error, data } = await readAll(new QueryClient());
    expect(error).toBeInstanceOf(SessionApiError);
    expect(data?.sessions).toHaveLength(120);
  });

  // Invariant: after events that name their sessions, a read costs as much as the change, and it
  // gives the same rows as a whole read.
  describe("after events that name their sessions", () => {
    const wholeOptions = sessionCatalogAllPagesOptions({ exclude_automation: true });
    const minute = (count: number) => new Date(Date.UTC(2026, 11, 28, 12, count)).toISOString();
    const row = (
      id: string,
      startedMinute: number,
      name = id,
      column: SessionPayload["board_column"] = "working"
    ): SessionPayload => ({
      ...primarySessionFixture,
      id,
      name,
      board_column: column,
      lineage: null,
      activity: null,
      created_at: minute(startedMinute),
      updated_at: minute(startedMinute),
    });

    /** A daemon whose sessions change between two reads. The cursor is the index of a row. */
    function serve(first: SessionPayload[]) {
      const daemon = {
        rows: first,
        /** The filter hides this run, but a search finds it. */
        automation: undefined as SessionPayload | undefined,
        /** The ID that so many titles contain that its session is not on the first page. */
        crowded: undefined as string | undefined,
        pageRows: PAGE_ROWS,
        isBusy: false,
        requests: [] as URLSearchParams[],
      };
      vi.stubGlobal(
        "fetch",
        vi.fn(async (input: RequestInfo | URL) => {
          const url = input instanceof Request ? input.url : String(input);
          const query = new URL(url, "http://localhost").searchParams;
          daemon.requests.push(query);
          if (daemon.isBusy) return Response.json({ error: "busy" }, { status: 503 });
          const found = matching(daemon, query);
          const start = Number(query.get("cursor") ?? 0);
          const end = start + daemon.pageRows;
          const hasMore = end < found.length;
          return Response.json({
            sessions: found.slice(start, end),
            ancestors: [],
            page: {
              limit: daemon.pageRows,
              has_more: hasMore,
              ...(hasMore ? { next_cursor: String(end) } : {}),
              total: found.length,
            },
          });
        })
      );
      return daemon;
    }

    function matching(
      daemon: Pick<ReturnType<typeof serve>, "rows" | "automation" | "crowded">,
      query: URLSearchParams
    ): SessionPayload[] {
      const search = query.get("q");
      if (search && search === daemon.crowded) {
        const titles = Array.from({ length: PAGE_ROWS + 1 }, (_, at) => row(`title-${at}`, at));
        return [...titles, ...daemon.rows.filter(({ id }) => id === search)];
      }
      if (search && query.get("search_fields") === "title_agent") {
        return daemon.rows.filter(({ name }) => name?.includes(search));
      }
      if (search) {
        const all = daemon.automation ? [...daemon.rows, daemon.automation] : daemon.rows;
        return all.filter(({ id }) => id === search);
      }
      const columns = query.getAll("board_column");
      const rows = daemon.rows.filter(
        ({ board_column }) => columns.length === 0 || columns.includes(board_column)
      );
      return query.get("sort") === "last_activity"
        ? rows.sort((left, right) => right.updated_at.localeCompare(left.updated_at))
        : rows;
    }

    const kindOf = (query: URLSearchParams) =>
      query.get("q") ?? (query.has("board_column") ? "whole" : "newest");

    /** Reads everything one time, applies `change`, records `changes` and reads again. */
    async function readTwice(
      first: SessionPayload[],
      change: (daemon: ReturnType<typeof serve>) => void,
      changes?: { whole?: boolean; sessionIds: string[] },
      options = wholeOptions
    ) {
      const daemon = serve(first);
      const client = new QueryClient();
      await client.fetchQuery(options);
      const query = client.getQueryCache().find({ queryKey: options.queryKey });
      if (query && changes) {
        const { whole = false, sessionIds } = changes;
        recordCatalogChanges(query, { whole, sessionIds: new Set(sessionIds) });
      }
      change(daemon);
      const readAgain = async () => {
        daemon.requests.length = 0;
        await client.fetchQuery({ ...options, staleTime: 0 }).catch(() => undefined);
        const sessions = client.getQueryData(options.queryKey)?.sessions ?? [];
        return { names: sessions.map(({ name }) => name), reads: daemon.requests.map(kindOf) };
      };
      const shown = () => {
        const data = client.getQueryData(options.queryKey);
        return limitFinishedSessions(data?.sessions ?? [], [{ data, isError: false }]);
      };
      return { daemon, readAgain, shown, ...(await readAgain()) };
    }

    it("Should read one session that the view shows, and keep the others", async () => {
      const { names, reads } = await readTwice(
        [row("a", 1), row("b", 2)],
        daemon => {
          daemon.rows = [row("a", 1, "a renamed"), row("b", 2)];
        },
        { sessionIds: ["a"] }
      );
      expect(names).toEqual(["a renamed", "b"]);
      expect(reads).toEqual(["a"]);
    });

    it("Should add a new session, remove a deleted one and keep an automation run hidden", async () => {
      const { names, reads } = await readTwice(
        [row("a", 1), row("b", 2)],
        daemon => {
          daemon.rows = [row("a", 1), row("c", 3)];
          daemon.automation = row("run", 4);
        },
        { sessionIds: ["b", "c", "run"] }
      );
      expect(names).toEqual(["a", "c"]);
      // A page without a next one has every session, so no session needs its own read.
      expect(reads).toEqual(["newest"]);
    });

    // Invariant: only a sure answer removes a session. Titles can contain the ID of a session.
    it.each([
      { name: "that changed alone", sessionIds: ["a"], pageRows: PAGE_ROWS },
      { name: "that is not on the newest page", sessionIds: ["a", "b"], pageRows: 1 },
    ])(
      "Should keep a session $name when its search has more pages",
      async ({ sessionIds, pageRows }) => {
        const { names } = await readTwice(
          [row("a", 1), row("b", 2)],
          daemon => {
            daemon.rows = [row("a", 1, "a renamed"), row("b", 2)];
            daemon.crowded = "a";
            daemon.pageRows = pageRows;
          },
          { sessionIds }
        );
        expect(names).toEqual(["a renamed", "b"]);
      }
    );

    it("Should read only the changed sessions that the newest page does not have", async () => {
      const { names, reads } = await readTwice(
        [row("a", 1), row("b", 2), row("c", 3)],
        daemon => {
          daemon.rows = [row("a", 1, "a renamed"), row("c", 3, "c renamed")];
          daemon.pageRows = 1;
        },
        { sessionIds: ["a", "b", "c"] }
      );
      expect(names).toEqual(["a renamed", "c renamed"]);
      expect(reads).toEqual(["newest", "a", "b"]);
    });

    it("Should remove a session that the search of the window does not match now", async () => {
      const { names } = await readTwice(
        [row("a", 1, "fix a"), row("b", 2, "fix b")],
        daemon => {
          daemon.rows = [row("a", 1, "other"), row("b", 2, "fix b")];
        },
        { sessionIds: ["a"] },
        sessionCatalogAllPagesOptions({ q: "fix", search_fields: "title_agent" })
      );
      expect(names).toEqual(["fix b"]);
    });

    it("Should apply one limit to all reads of a computer and never to an open session", () => {
      const readOf = (profile: string, offset: number) => {
        const finished = Array.from({ length: 1_500 }, (_, at) =>
          row(`${profile}-${at}`, at * 2 + offset, `${profile}-${at}`, "done")
        );
        const failed = row(`${profile}-failed`, 0, "failed", "needs_you");
        return { sessions: [failed, ...finished], finishedBeyondLimit: 20 };
      };
      const reads = [readOf("home", 0), readOf("work", 1)];
      const { sessions, finishedBeyondLimit } = limitFinishedSessions(
        reads.flatMap(read => read.sessions),
        reads.map(read => ({
          data: { ...read, newestStartMs: 0, page: { limit: PAGE_ROWS, has_more: false } },
          isError: false,
        }))
      );
      const ids = new Set(sessions.map(({ id }) => id));
      expect(ids.size).toBe(2_002);
      expect(finishedBeyondLimit).toBe(1_040);
      // The limit keeps the newest activity of both reads.
      const kept = ["home-failed", "work-failed", "home-500", "work-500"];
      expect(kept.filter(id => !ids.has(id))).toEqual([]);
      expect(ids.has("home-499") || ids.has("work-499")).toBe(false);
    });

    // Invariant: a view shows the 2,000 newest finished sessions and the right number of the rest.
    describe("with 2,001 finished sessions", () => {
      const finished = Array.from({ length: 2_001 }, (_, at) =>
        row(`done-${at}`, at, `done-${at}`, "done")
      );
      const open = row("open", 3_000);

      it.each([
        {
          name: "a shown one goes",
          rows: [...finished.slice(0, -1), open],
          changed: "done-2000",
          has: ["done-0", "open"],
          hasNot: ["done-2000"],
          beyond: 0,
        },
        {
          name: "one that is only a number goes",
          rows: [...finished.slice(1), open],
          changed: "done-0",
          has: ["done-1", "open"],
          hasNot: ["done-0"],
          beyond: 0,
        },
        {
          name: "an open one finishes",
          rows: [...finished, row("open", 3_000, "open", "done")],
          changed: "open",
          has: ["done-2", "open"],
          hasNot: ["done-0", "done-1"],
          beyond: 2,
        },
        {
          name: "a finished one opens again",
          rows: [...finished.slice(0, -1), row("done-2000", 2_000, "done-2000", "working"), open],
          changed: "done-2000",
          has: ["done-0", "done-2000", "open"],
          hasNot: [],
          beyond: 0,
        },
      ])("Should keep the limit and its count when $name", async scenario => {
        const { shown } = await readTwice(
          [...finished, open],
          daemon => {
            daemon.rows = scenario.rows;
          },
          { sessionIds: [scenario.changed] }
        );
        const { sessions, finishedBeyondLimit } = shown();
        const ids = new Set(sessions.map(({ id }) => id));
        const done = sessions.filter(({ board_column }) => board_column === "done");
        expect(done).toHaveLength(2_000);
        expect(scenario.has.filter(id => !ids.has(id))).toEqual([]);
        expect(scenario.hasNot.filter(id => ids.has(id))).toEqual([]);
        expect(finishedBeyondLimit).toBe(scenario.beyond);
      });
    });

    it.each([
      ["without a record", undefined, [row("a", 1), row("b", 2)]],
      ["after a gap", { whole: true, sessionIds: ["b"] }, [row("a", 1), row("b", 2)]],
      ["when an older session comes back", { sessionIds: ["old"] }, [row("old", 0), row("b", 2)]],
    ])("Should read every session %s", async (_name, changes, rows) => {
      const { names, reads } = await readTwice(
        [row("a", 1), row("b", 2)],
        daemon => {
          daemon.rows = rows;
        },
        changes
      );
      expect(names).toEqual(rows.map(({ name }) => name));
      expect(reads.filter(read => read === "whole")).toHaveLength(2);
    });

    it("Should read the same session again after a read that failed", async () => {
      const { daemon, readAgain, names } = await readTwice(
        [row("a", 1), row("b", 2)],
        served => {
          served.rows = [row("a", 1, "a renamed"), row("b", 2)];
          served.isBusy = true;
        },
        { sessionIds: ["a"] }
      );
      expect(names).toEqual(["a", "b"]);
      daemon.isBusy = false;
      expect(await readAgain()).toEqual({ names: ["a renamed", "b"], reads: ["a"] });
    });
  });
});

describe("session detail cache deduplication, delta coalescing, bounds, and memoized derivations (#2295)", () => {
  it("Should resolve exact session reads without walking other retained queries", () => {
    const client = new QueryClient({
      defaultOptions: {
        queries: { queryKeyHashFn: key => "configured:" + JSON.stringify(key) },
      },
    });
    const session = { ...primarySessionFixture, workspace_id: "ws", profile_name: "owner" };
    for (let i = 0; i < 200; i++) client.setQueryData(sessionKeys.detail("ws", "other-" + i), i);
    const scans = vi.spyOn(client.getQueryCache(), "getAll");
    try {
      mirrorSessionScopedToDetail(client, session);
      mirrorSessionDetailToScoped(client, session);
      expect(sessionQueryEntry(client, sessionKeys.detail("ws", session.id))?.state.data).toEqual(
        session
      );
      expect(sessionQueryEntry(client, sessionKeys.byId(session.id, "owner"))?.state.data).toEqual(
        session
      );
      expect(sessionQueryEntry(client, sessionKeys.byId(session.id, "other"))).toBeUndefined();
      expect(scans).not.toHaveBeenCalled();
    } finally {
      scans.mockRestore();
      client.clear();
    }
  });

  it("Should mirror scoped and workspace detail payloads without breaching profile or computer isolation", () => {
    const client = new QueryClient();
    const marketingSession: SessionPayload = {
      ...primarySessionFixture,
      id: "sess_mirror",
      workspace_id: "ws_alpha",
      profile_name: "marketing",
    };

    mirrorSessionDetailToScoped(client, marketingSession);
    expect(client.getQueryData(sessionKeys.byId("sess_mirror", "marketing"))).toEqual(
      marketingSession
    );
    // Foreign profile and aggregate lenses must remain empty so 404 deep-link checks still run.
    expect(client.getQueryData(sessionKeys.byId("sess_mirror", "default"))).toBeUndefined();
    expect(client.getQueryData(sessionKeys.byId("sess_mirror", PROFILE_AGGREGATE))).toBeUndefined();

    const userSession: SessionPayload = {
      ...primarySessionFixture,
      id: "sess_user_mirror",
      workspace_id: "",
      scope: "user",
      profile_name: "default",
    };
    mirrorSessionScopedToDetail(client, userSession);
    expect(
      client.getQueryData(sessionKeys.detail(USER_SCOPE_SELECTOR, "sess_user_mirror"))
    ).toEqual(userSession);
    expect(client.getQueryData(sessionKeys.detail("ws_alpha", "sess_user_mirror"))).toBeUndefined();

    mirrorSessionDetailToScoped(client, marketingSession, "cmp_remote");
    expect(
      client.getQueryData(
        sessionKeys.forComputer("cmp_remote").byId("sess_mirror", PROFILE_AGGREGATE)
      )
    ).toEqual(marketingSession);
    expect(client.getQueryData(sessionKeys.byId("sess_mirror", PROFILE_AGGREGATE))).toBeUndefined();

    // An out-of-order response whose fetch started before a newer sibling write (or was aborted)
    // must not overwrite the newer sibling cache entry.
    const newerSession: SessionPayload = {
      ...marketingSession,
      name: "Newer Session Title",
      state: "stopped",
    };
    const olderSession: SessionPayload = {
      ...marketingSession,
      name: "Stale Session Title",
      state: "active",
    };
    const detailKey = sessionKeys.detail("ws_alpha", "sess_mirror");
    client.setQueryData(detailKey, newerSession, { updatedAt: 20_000 });
    mirrorSessionScopedToDetail(client, olderSession, undefined, { startedAt: 19_000 });
    expect(client.getQueryData(detailKey)).toEqual(newerSession);

    const abortedController = new AbortController();
    abortedController.abort();
    mirrorSessionScopedToDetail(client, olderSession, undefined, {
      signal: abortedController.signal,
      startedAt: 25_000,
    });
    expect(client.getQueryData(detailKey)).toEqual(newerSession);

    client.clear();
  });

  it("Should coalesce rapid delta detail invalidations and never abort in-flight session fetches", async () => {
    const now = vi.spyOn(Date, "now").mockReturnValue(10_000);
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity, retry: false } },
    });
    const byIdKey = sessionKeys.byId("sess_live", "default");
    let resolveFirst!: (value: string) => void;
    const signals: AbortSignal[] = [];
    const read = vi.fn(({ signal }: { signal: AbortSignal }) => {
      signals.push(signal);
      if (signals.length === 1) {
        return new Promise<string>(resolve => {
          resolveFirst = resolve;
        });
      }
      return Promise.resolve("fresh");
    });
    const observer = new QueryObserver(client, {
      queryKey: byIdKey,
      queryFn: read,
      initialData: "initial",
      staleTime: Infinity,
    });
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      const invalidate = createSessionLiveQueryInvalidator(
        client,
        "ws_alpha",
        "sess_live",
        undefined,
        5_000
      );
      const first = invalidate("delta");
      expect(read).toHaveBeenCalledTimes(1);

      // A rapid delta inside the coalesce window neither aborts nor refetches again.
      now.mockReturnValue(10_000 + SESSION_DELTA_DETAIL_REFRESH_MS - 1);
      await invalidate("delta");
      expect(signals[0]?.aborted).toBe(false);
      expect(read).toHaveBeenCalledTimes(1);

      // Even a non-delta wake while the first read is still in flight preserves the in-flight read.
      const nonDelta = invalidate();
      expect(signals[0]?.aborted).toBe(false);

      resolveFirst("first-done");
      await Promise.all([first, nonDelta]);

      // Once the delta window elapses, the next delta triggers a fresh read cleanly.
      now.mockReturnValue(10_000 + SESSION_DELTA_DETAIL_REFRESH_MS * 2);
      await invalidate("delta");
      expect(read).toHaveBeenCalledTimes(2);
      expect(signals.every(signal => !signal.aborted)).toBe(true);
    } finally {
      unsubscribe();
      now.mockRestore();
      client.clear();
    }
  });

  it("Should cap inactive transcript and tool-artifact caches while retaining active and excluded entries", () => {
    const client = new QueryClient({ defaultOptions: { queries: { gcTime: Infinity } } });
    const activeKey = sessionKeys.transcript("ws_alpha", "sess_active");
    client.setQueryData(activeKey, { pages: [], pageParams: [] }, { updatedAt: 1 });
    const observer = new QueryObserver(client, {
      queryKey: activeKey,
      queryFn: async () => ({ pages: [], pageParams: [] }),
      enabled: false,
    });
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      const totalInactive = MAX_INACTIVE_TRANSCRIPT_CACHES + 4;
      for (let i = 0; i < totalInactive; i++) {
        client.setQueryData(
          sessionKeys.transcript("ws_alpha", `sess_${i}`),
          { pages: [], pageParams: [] },
          { updatedAt: 100 + i }
        );
      }
      const excludedKey = sessionKeys.transcript("ws_alpha", "sess_0");
      const evicted = pruneInactiveSessionTranscripts(client, excludedKey);
      expect(evicted).toBe(3);
      expect(client.getQueryData(activeKey)).toBeDefined();
      expect(client.getQueryData(excludedKey)).toBeDefined();
      expect(client.getQueryData(sessionKeys.transcript("ws_alpha", "sess_1"))).toBeUndefined();
      expect(
        client.getQueryData(sessionKeys.transcript("ws_alpha", `sess_${totalInactive - 1}`))
      ).toBeDefined();

      const totalArtifacts = MAX_INACTIVE_ARTIFACT_CACHES + 3;
      for (let i = 0; i < totalArtifacts; i++) {
        client.setQueryData(
          sessionKeys.toolArtifact("ws_alpha", `artifact://item-${i}`),
          { pages: [], pageParams: [] },
          { updatedAt: 200 + i }
        );
      }
      expect(pruneInactiveToolArtifacts(client)).toBe(3);
      expect(
        client.getQueryData(sessionKeys.toolArtifact("ws_alpha", "artifact://item-0"))
      ).toBeUndefined();
      expect(
        client.getQueryData(
          sessionKeys.toolArtifact("ws_alpha", `artifact://item-${totalArtifacts - 1}`)
        )
      ).toBeDefined();
    } finally {
      unsubscribe();
      client.clear();
    }
  });

  it("Should return referentially stable memoized results for transcript, interaction, and sequence derivations", () => {
    const messages: ThreadMessage[] = [
      {
        id: "m-1",
        role: "assistant",
        createdAt: new Date(0),
        content: [{ type: "text", text: "Hello" }],
        status: { type: "complete", reason: "stop" },
        metadata: {
          unstable_state: null,
          unstable_annotations: [],
          unstable_data: [],
          steps: [],
          custom: {},
        },
      },
    ];
    expect(transcriptMessageIDs(messages)).toBe(transcriptMessageIDs(messages));
    expect(derivePendingPermissions(messages)).toBe(derivePendingPermissions(messages));
    expect(deriveDecidedPermissionRequestIds(messages)).toBe(
      deriveDecidedPermissionRequestIds(messages)
    );
    expect(derivePendingClarifyRequestIds(messages)).toBe(derivePendingClarifyRequestIds(messages));

    const rows: SessionInteractionRecord[] = [
      {
        interaction_id: "int-1",
        session_id: "sess-1",
        kind: "permission",
        provider_request_id: "req-1",
        status: "resolved",
        resolved_by: "operator",
        created_at: "2026-01-01T00:00:00Z",
      },
    ];
    expect(expiredInteractionsByRequest(rows)).toBe(expiredInteractionsByRequest(rows));
    expect(resolvedInteractionsByRequest(rows)).toBe(resolvedInteractionsByRequest(rows));

    const entries: NormalizedSessionTranscriptEntry[] = [
      {
        sequence: 1,
        start_sequence: 1,
        message: {
          id: "m-1",
          role: "assistant",
          parts: [{ type: "text", text: "Hello", state: "done" }],
        },
      },
    ];
    expect(indexTranscriptSequences(entries)).toBe(indexTranscriptSequences(entries));
  });

  it.each([
    { code: "route_not_found", status: 404, polls: false },
    { code: undefined, status: 405, polls: false },
    { code: "computer_not_found", status: 404, polls: false },
    { code: "profile_not_found", status: 404, polls: true },
    { code: "session_labels_unavailable", status: 503, polls: true },
  ])(
    "Should set remote catalog polling to $polls for $status $code and recover after refresh",
    async ({ code, status, polls }) => {
      vi.useFakeTimers();
      const client = new QueryClient();
      const catalog: SessionLabelCatalogResponse = { revision: "c1", groups: [], labels: [] };
      const fetchCatalog = vi
        .fn(async () => catalog)
        .mockRejectedValueOnce(
          new SessionLabelApiError("Catalog unavailable", status, undefined, { code })
        );
      const observer = new QueryObserver(client, {
        ...sessionLabelCatalogOptions("default", "cmp_omarchy"),
        queryFn: fetchCatalog,
      });
      const unsubscribe = observer.subscribe(() => {});
      try {
        await vi.advanceTimersByTimeAsync(0);
        expect(observer.getCurrentResult().isError).toBe(true);
        await vi.advanceTimersByTimeAsync(REMOTE_SESSION_REFETCH_MS);
        expect(fetchCatalog).toHaveBeenCalledTimes(polls ? 2 : 1);
        await observer.refetch();
        expect(observer.getCurrentResult().data).toEqual(catalog);
        const before = fetchCatalog.mock.calls.length;
        await vi.advanceTimersByTimeAsync(REMOTE_SESSION_REFETCH_MS);
        expect(fetchCatalog).toHaveBeenCalledTimes(before + 1);
      } finally {
        unsubscribe();
        client.clear();
        vi.useRealTimers();
      }
    }
  );

  // UT-003: Distinct base identities only for stable label query inputs; preserve label_sort_order
  // sequence without sorting; cursor stays outside the base key.
  // Invariant: a catalog row keeps its object while its session is unchanged, wherever the order or
  // a page boundary moves it, and a changed or removed session never keeps a stale row.
  it("Should keep unchanged catalog rows referentially stable when the order moves them", () => {
    const row = (id: string, name = id): SessionPayload => ({
      ...structuredClone(primarySessionFixture),
      id,
      name,
    });
    const page = (sessions: SessionPayload[], ancestors: SessionPayload[] = []) => ({
      sessions,
      ancestors,
      page: { has_more: false, limit: 50, total: sessions.length },
    });
    for (const options of [sessionCatalogOptions({}), sessionBoardPageOptions({})]) {
      const client = new QueryClient();
      const write = (pages: ReturnType<typeof page>[]) => {
        client.setQueryDefaults(options.queryKey, { structuralSharing: options.structuralSharing });
        return client.setQueryData(options.queryKey, {
          pages,
          pageParams: pages.map(() => undefined),
        } as never)! as unknown as { pages: ReturnType<typeof page>[] };
      };
      const first = write([page([row("a"), row("b"), row("c")], [row("root")]), page([row("d")])]);
      const [a, b, c] = first.pages[0]!.sessions;
      const d = first.pages[1]!.sessions[0];

      const same = write([page([row("a"), row("b"), row("c")], [row("root")]), page([row("d")])]);
      expect(same).toBe(first);

      const moved = write([
        page([row("d"), row("a"), row("b", "Renamed")], [row("root")]),
        page([row("c")]),
      ]);
      expect(moved.pages[0]!.sessions[0]).toBe(d);
      expect(moved.pages[0]!.sessions[1]).toBe(a);
      expect(moved.pages[0]!.sessions[2]).not.toBe(b);
      expect(moved.pages[0]!.sessions[2]!.name).toBe("Renamed");
      expect(moved.pages[1]!.sessions[0]).toBe(c);
      expect(moved.pages[0]!.ancestors).toBe(first.pages[0]!.ancestors);

      const removed = write([page([row("a")])]);
      expect(removed.pages.map(item => item.sessions)).toEqual([[a]]);
      expect(removed.pages[0]!.page.total).toBe(1);
    }
    const single = sessionCatalogPageQueryOptions({});
    const share = single.structuralSharing as (
      held: unknown,
      next: unknown
    ) => ReturnType<typeof page>;
    const held = page([row("a"), row("b")]);
    expect(share(held, page([row("b"), row("a")])).sessions).toEqual([
      held.sessions[1],
      held.sessions[0],
    ]);
    expect(share(held, page([row("b"), row("a")])).sessions[0]).toBe(held.sessions[1]);
  });

  it("Should key label catalogs, root labels, and label list queries by owner, bucket, order, and revision without sorting label_sort_order (UT-003)", () => {
    const localDefault = sessionLabelCatalogOptions("default", "local").queryKey;
    const localWork = sessionLabelCatalogOptions("work", "local").queryKey;
    const remoteDefault = sessionLabelCatalogOptions("default", "cmp_omarchy").queryKey;
    const archivedDefault = sessionArchivedLabelsOptions("default", "local").queryKey;
    expect(localDefault).not.toEqual(localWork);
    expect(localDefault).not.toEqual(remoteDefault);
    expect(localDefault).not.toEqual(archivedDefault);

    const rootA = sessionRootLabelsOptions(
      { workspaceId: "ws-1", sessionId: "s-1", profile: "default" },
      "local"
    ).queryKey;
    const rootB = sessionRootLabelsOptions(
      { workspaceId: "ws-1", sessionId: "s-1", profile: "default" },
      "cmp_omarchy"
    ).queryKey;
    expect(rootA).not.toEqual(rootB);

    const orderAB = normalizeSessionListFilters({
      label_sort_group: "g-prio",
      label_sort_order: ["l-urgent", "l-high"],
      label_catalog_revision: "c2",
      label_group_by: "g-prio",
      label_bucket: "l-urgent",
      label_view: "threads",
    });
    const orderBA = normalizeSessionListFilters({
      label_sort_group: "g-prio",
      label_sort_order: ["l-high", "l-urgent"],
      label_catalog_revision: "c2",
      label_group_by: "g-prio",
      label_bucket: "l-urgent",
      label_view: "threads",
    });
    const otherBucket = normalizeSessionListFilters({ ...orderAB, label_bucket: "none" });
    expect(orderAB.label_sort_order).toEqual(["l-urgent", "l-high"]);
    expect(orderBA.label_sort_order).toEqual(["l-high", "l-urgent"]);
    expect(sessionKeys.list(orderAB)).not.toEqual(sessionKeys.list(orderBA));
    expect(sessionKeys.list(orderAB)).not.toEqual(sessionKeys.list(otherBucket));
  });
});

describe("Session attention invalidation", () => {
  it("Should refresh the parent, branch, detail, catalogs, home and bell in the affected scope", async () => {
    const client = new QueryClient();
    const reads = [
      sessionKeys.detail("ws", "parent"),
      sessionKeys.subagentBranch("ws", "parent"),
      sessionKeys.subagents("ws", "parent"),
      sessionKeys.byId("child", "work"),
      sessionKeys.detail("ws", "child"),
      sessionKeys.workspaceLists("ws"),
      sessionKeys.workspaceLists(""),
      sessionKeys.attentionSummary(),
      notificationKeys.attention("work"),
      dashboardKeys.overviewRoot(),
    ];
    const other = sessionKeys.workspaceLists("other");
    for (const key of [...reads, other]) client.setQueryData(key, {});
    await invalidateSessionAttention(client, {
      workspaceId: "ws",
      sessionId: "child",
      parentId: "parent",
    });
    for (const key of reads) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    expect(client.getQueryState(other)?.isInvalidated).toBe(false);
  });

  it("Should read again after a first load that can still answer with the alert", async () => {
    const client = new QueryClient();
    const queryKey = sessionKeys.list({ workspace_id: "ws" });
    const first = createDeferred<string>();
    const queryFn = vi.fn(async () => "seen").mockImplementationOnce(() => first.promise);
    const observer = new QueryObserver(client, { queryKey, queryFn, staleTime: Infinity });
    const unsubscribe = observer.subscribe(() => undefined);
    try {
      const settled = invalidateSessionAttention(client, { workspaceId: "ws", sessionId: "child" });
      first.resolve("alert");
      await settled;
      expect(client.getQueryData(queryKey)).toBe("seen");
      expect(queryFn).toHaveBeenCalledTimes(2);
    } finally {
      unsubscribe();
      client.clear();
    }
  });
});
