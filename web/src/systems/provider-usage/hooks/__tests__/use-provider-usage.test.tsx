// Suite: Provider usage data hooks
// Invariant: One profile-scoped envelope read feeds the view model; popover open sends only a
// background refresh for rows older than 60 s; operator actions are the only explicit
// refreshes; an unreachable daemon keeps the cached view model; reads cover every stream frame.
// Explicit refresh feedback follows unfinished collections through those reads, within its original profile/lifetime.
// Complete names of proxy accounts are read apart, only for a local operator who shows them.
// The state of the provider proxy is read only while a provider uses it, and a check reads its accounts again.
// No surface calls the proxy offline while a check runs, and every surface knows that it runs.
// Each profile keeps its own saved view choice, and a saved choice that is damaged loses only the damaged parts.
// Boundary IN: hooks + adapter over a stubbed `fetch` and a fake event source; the preferences store
// over the browser storage of jsdom.
// Boundary OUT: rendering (components suite), daemon refresh semantics (Go service suite).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { rehydrateStore } from "@xstate/store/persist";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toast } from "@compozy/ui";

import { setHostedBrowserMode } from "@/lib/hosted-browser-auth";
import type { StreamEventSource } from "@/lib/ticketed-event-source";
import { createDeferred } from "@/test/event-recorder";
import { fetchRequest } from "@/test/fetch-test-utils";

import {
  connectProviderProxy,
  disconnectProviderProxy,
  getProviderUsage,
  refreshProviderUsage,
  updateProviderProxy,
} from "../../adapters/provider-usage-api";
import { ProviderUsageApiError } from "../../adapters/provider-usage-error";
import { providerUsageReason } from "../../lib/error-reason";
import { providerUsageKeys } from "../../lib/query-keys";
import { buildProviderUsageViewModel } from "../../lib/view-model";
import {
  codexOkTarget,
  defaultUsageEnvelope,
  statusTargets,
  usageEnvelope,
  usageTarget,
} from "../../mocks/fixtures";
import {
  offlinePool,
  poolAccount,
  pooledTarget,
  pooledUsageEnvelope,
  proxyStatus,
  unreadPool,
} from "../../mocks/proxy-fixtures";
import {
  DEFAULT_PROVIDER_USAGE_PREFERENCES,
  PROVIDER_USAGE_PREFERENCES_STORAGE_KEY,
  mergeProviderUsagePreferences,
  providerUsagePreferencesStore,
} from "../../stores/provider-usage-preferences-store";
import type { ProviderUsageTarget } from "../../types";
import { useProviderProxy } from "../use-provider-proxy";
import { useProviderUsage } from "../use-provider-usage";
import { useProviderUsageStream } from "../use-provider-usage-stream";
import {
  useProviderUsageActions,
  useProviderUsageOpenRefresh,
  useRefreshProviderUsage,
} from "../use-refresh-provider-usage";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function setup() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const wrapper = ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client: queryClient }, children);
  return { queryClient, wrapper };
}

async function requestBody(callIndex: number): Promise<unknown> {
  return fetchRequest(callIndex).clone().json();
}

function refreshCalls(): number[] {
  return vi
    .mocked(globalThis.fetch)
    .mock.calls.map(([input], index) => ({ input, index }))
    .filter(({ input }) => input instanceof Request && input.url.endsWith("/refresh"))
    .map(({ index }) => index);
}

describe("provider usage hooks", () => {
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn());
    vi.spyOn(toast, "error").mockReturnValue("usage-error");
    vi.spyOn(toast, "warning").mockReturnValue("usage-warning");
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  describe("adapter", () => {
    it("Should read the profile-scoped envelope", async () => {
      vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(defaultUsageEnvelope()));
      const envelope = await getProviderUsage("work");
      expect(envelope.revision).toBe(14);
      expect(new URL(fetchRequest().url).search).toBe("?profile=work");
    });

    it("Should surface flat and profile error codes", async () => {
      vi.mocked(globalThis.fetch).mockResolvedValueOnce(
        jsonResponse(
          { error: "provider usage is turned off", code: "provider_usage_disabled" },
          409
        )
      );
      await expect(refreshProviderUsage({ intent: "explicit" })).rejects.toMatchObject({
        status: 409,
        code: "provider_usage_disabled",
        message: "provider usage is turned off",
      });
      vi.mocked(globalThis.fetch).mockResolvedValueOnce(
        jsonResponse(
          { error: { code: "profile_not_found", message: 'profile "nope" not found' } },
          404
        )
      );
      await expect(getProviderUsage("nope")).rejects.toMatchObject({
        status: 404,
        code: "profile_not_found",
        message: 'profile "nope" not found',
      });
    });

    it("Should report an unreachable daemon as status 0", async () => {
      vi.mocked(globalThis.fetch).mockRejectedValue(new TypeError("Failed to fetch"));
      const error = await getProviderUsage("default").catch((caught: unknown) => caught);
      expect(error).toBeInstanceOf(ProviderUsageApiError);
      expect((error as ProviderUsageApiError).unreachable).toBe(true);
    });

    it.each([
      {
        method: "PUT",
        write: (signal: AbortSignal) =>
          connectProviderProxy({ base_url: "http://127.0.0.1:8317" }, signal),
      },
      {
        method: "PATCH",
        write: (signal: AbortSignal) => updateProviderProxy({ enabled: false }, signal),
      },
      { method: "DELETE", write: (signal: AbortSignal) => disconnectProviderProxy(signal) },
    ])("Should cancel the proxy $method with its signal", async ({ method, write }) => {
      vi.mocked(globalThis.fetch).mockImplementation(input => {
        const { signal } = input as Request;
        return new Promise((_, reject) => {
          signal.addEventListener("abort", () => reject(signal.reason));
        });
      });
      const controller = new AbortController();
      const result = write(controller.signal).catch((caught: unknown) => caught);
      await waitFor(() => expect(globalThis.fetch).toHaveBeenCalledOnce());
      expect(fetchRequest().method).toBe(method);

      controller.abort();

      // A cancelled write is not an unreachable daemon.
      const error = await result;
      expect(error).toHaveProperty("name", "AbortError");
      expect(error).not.toBeInstanceOf(ProviderUsageApiError);
    });
  });

  // Invariant: loading is "no envelope yet", not "a fetch is in flight": a read held back until its
  // profile resolves is still waiting, and it settles once the first envelope arrives.
  it("Should be loading until the first envelope arrives, whether or not the read has started", async () => {
    const { wrapper } = setup();
    vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(defaultUsageEnvelope()));

    const held = renderHook(() => useProviderUsage(""), { wrapper });
    expect(held.result.current).toMatchObject({ loading: true, viewModel: null });
    expect(globalThis.fetch).not.toHaveBeenCalled();

    const { result } = renderHook(() => useProviderUsage("default"), { wrapper });
    expect(result.current.loading).toBe(true);
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(result.current.viewModel?.rows).toHaveLength(2);
  });

  it("Should read again on retry after the first read failed", async () => {
    const { wrapper } = setup();
    vi.mocked(globalThis.fetch).mockResolvedValue(
      jsonResponse({ error: { code: "profile_not_found", message: "no such profile" } }, 404)
    );
    const { result } = renderHook(() => useProviderUsage("default"), { wrapper });
    await waitFor(() => expect(result.current.errorMessage).toBe("no such profile"));
    expect(result.current.viewModel).toBeNull();

    vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(defaultUsageEnvelope()));
    act(() => result.current.retry());
    await waitFor(() => expect(result.current.viewModel?.rows).toHaveLength(2));
    expect(result.current.errorMessage).toBeNull();
  });

  it("Should translate a cached unavailable response without treating HTTP 503 as a network failure", async () => {
    const { queryClient, wrapper } = setup();
    const queryKey = providerUsageKeys.envelope("default");
    // Keep the query's two retries, but remove the delay and return a fresh body for each read.
    queryClient.setQueryDefaults(queryKey, { retryDelay: 0 });
    vi.mocked(globalThis.fetch).mockImplementation(async () =>
      jsonResponse({ code: "provider_usage_unavailable", error: "Internal service detail" }, 503)
    );
    const { result } = renderHook(() => useProviderUsage("default"), { wrapper });
    await waitFor(() => expect(result.current.errorMessage).toBe("provider usage is unavailable"));
    expect(queryClient.getQueryState(queryKey)?.error).toMatchObject({
      code: "provider_usage_unavailable",
      status: 503,
    });
    expect(globalThis.fetch).toHaveBeenCalledTimes(3);
    const previous = getLocalePreference();
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(result.current.errorMessage).toBe(
        "Os dados de uso dos provedores estão indisponíveis."
      );
      expect(result.current.daemonUnavailable).toBe(false);
      expect(globalThis.fetch).toHaveBeenCalledTimes(3);
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should keep cached rows and flag the daemon unavailable after a network error (UT-062)", async () => {
    const { queryClient, wrapper } = setup();
    vi.mocked(globalThis.fetch).mockResolvedValueOnce(jsonResponse(defaultUsageEnvelope()));
    const { result } = renderHook(() => useProviderUsage("default"), { wrapper });
    await waitFor(() => expect(result.current.viewModel?.rows).toHaveLength(2));

    vi.mocked(globalThis.fetch).mockRejectedValueOnce(new TypeError("Failed to fetch"));
    await act(() =>
      queryClient.refetchQueries({ queryKey: providerUsageKeys.envelope("default") })
    );
    await waitFor(() => expect(result.current.daemonUnavailable).toBe(true));
    expect(result.current.viewModel?.rows).toHaveLength(2);
    expect(result.current.errorMessage).toBeNull();
  });

  it("Should send one background refresh for rows older than 60 s on open (UT-054)", async () => {
    const { queryClient, wrapper } = setup();
    const now = Date.now();
    const fresh = { ...codexOkTarget(now), measured_at: new Date(now - 30_000).toISOString() };
    const old = usageTarget({
      provider_id: "claude",
      provider_name: "Claude",
      measured_at: new Date(now - 90_000).toISOString(),
    });
    const envelope = usageEnvelope([old, fresh], {}, now);
    queryClient.setQueryData(providerUsageKeys.envelope("default"), envelope);
    vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(envelope));

    const { result } = renderHook(() => useProviderUsageOpenRefresh("default"), { wrapper });
    act(() => result.current());
    await waitFor(() => expect(refreshCalls()).toHaveLength(1));
    expect(await requestBody(refreshCalls()[0] ?? -1)).toEqual({
      profile: "default",
      intent: "background",
      provider_ids: ["claude"],
      max_age_seconds: 60,
    });
  });

  it("Should send nothing on open when every row is fresh", () => {
    const { queryClient, wrapper } = setup();
    const now = Date.now();
    queryClient.setQueryData(
      providerUsageKeys.envelope("default"),
      usageEnvelope([{ ...codexOkTarget(now), measured_at: new Date(now).toISOString() }], {}, now)
    );
    const { result } = renderHook(() => useProviderUsageOpenRefresh("default"), { wrapper });
    act(() => result.current());
    expect(globalThis.fetch).not.toHaveBeenCalled();
  });

  it("Should leave consent collection to the daemon and explicitly refresh on retry (UT-063)", async () => {
    const { wrapper } = setup();
    vi.mocked(globalThis.fetch).mockImplementation(() =>
      Promise.resolve(jsonResponse(defaultUsageEnvelope()))
    );
    const allowKeychain = vi.fn().mockResolvedValue(undefined);
    const { result } = renderHook(() => useProviderUsageActions("default", { allowKeychain }), {
      wrapper,
    });

    act(() => result.current.refreshAll());
    await waitFor(() => expect(refreshCalls()).toHaveLength(1));
    expect(await requestBody(refreshCalls()[0] ?? -1)).toEqual({
      profile: "default",
      intent: "explicit",
    });

    act(() => result.current.runAction("claude", "allow_keychain"));
    await waitFor(() => expect(allowKeychain).toHaveBeenCalledWith("claude"));
    await Promise.resolve();
    expect(refreshCalls()).toHaveLength(1);
    act(() => result.current.runAction("claude", "retry"));
    await waitFor(() => expect(refreshCalls()).toHaveLength(2));
    expect(await requestBody(refreshCalls()[1] ?? -1)).toEqual({
      profile: "default",
      intent: "explicit",
      provider_ids: ["claude"],
    });
  });

  it("Should refresh the displayed profile and row after switching between non-default profiles", async () => {
    const { wrapper } = setup();
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      const profile =
        request.method === "POST"
          ? (await request.clone().json()).profile
          : new URL(request.url).searchParams.get("profile");
      return jsonResponse(
        usageEnvelope(
          [usageTarget({ provider_id: "claude", provider_name: `Claude ${profile}` })],
          { profile_id: profile }
        )
      );
    });
    const { result, rerender } = renderHook(
      ({ profile }) => ({
        usage: useProviderUsage(profile),
        actions: useProviderUsageActions(profile),
      }),
      { wrapper, initialProps: { profile: "work" } }
    );
    for (const profile of ["work", "personal"]) {
      rerender({ profile });
      await waitFor(() => expect(result.current.usage.viewModel?.profileId).toBe(profile));
      expect(result.current.usage.viewModel?.rows[0]?.target.provider_name).toBe(
        `Claude ${profile}`
      );
      act(() => result.current.actions.runAction("claude", "refresh"));
      await waitFor(() => expect(refreshCalls()).toHaveLength(profile === "work" ? 1 : 2));
      expect(await requestBody(refreshCalls().at(-1) ?? -1)).toEqual({
        profile,
        intent: "explicit",
        provider_ids: ["claude"],
      });
      await waitFor(() => expect(result.current.actions.pendingProviderIds.size).toBe(0));
    }
  });

  it("Should keep a pending refresh bound to its original profile after switching", async () => {
    const { queryClient, wrapper } = setup();
    let respond!: (response: Response) => void;
    const pending = new Promise<Response>(resolve => {
      respond = resolve;
    });
    vi.mocked(globalThis.fetch).mockImplementation(input => {
      const request = input as Request;
      if (request.method === "POST") return pending;
      const profile = new URL(request.url).searchParams.get("profile") ?? "";
      return Promise.resolve(jsonResponse(usageEnvelope([], { profile_id: profile })));
    });
    const invalidate = vi.spyOn(queryClient, "invalidateQueries");
    const { result, rerender } = renderHook(
      ({ profile }) => ({
        usage: useProviderUsage(profile),
        actions: useProviderUsageActions(profile),
      }),
      { wrapper, initialProps: { profile: "work" } }
    );
    await waitFor(() => expect(result.current.usage.viewModel?.profileId).toBe("work"));
    act(() => result.current.actions.runAction("claude", "refresh"));
    await waitFor(() => expect(refreshCalls()).toHaveLength(1));
    expect(await requestBody(refreshCalls()[0] ?? -1)).toEqual({
      profile: "work",
      intent: "explicit",
      provider_ids: ["claude"],
    });
    rerender({ profile: "personal" });
    await waitFor(() => expect(result.current.usage.viewModel?.profileId).toBe("personal"));
    await act(async () => {
      respond(jsonResponse(usageEnvelope([statusTargets().needsConsent], { profile_id: "work" })));
      await pending;
    });
    await waitFor(() =>
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: providerUsageKeys.envelope("work"),
        exact: true,
      })
    );
    expect(invalidate).not.toHaveBeenCalledWith({
      queryKey: providerUsageKeys.envelope("personal"),
      exact: true,
    });
    expect(result.current.usage.viewModel?.profileId).toBe("personal");
    expect(result.current.usage.viewModel?.rows).toEqual([]);
    expect(toast.warning).toHaveBeenCalledWith("Claude usage still needs attention (work)", {
      description: "Needs Keychain access",
    });
  });

  it.each(["needs_consent", "signed_out", "error", "stale", "rate_limited"] as const)(
    "Should explain an explicit refresh that returns %s without warning about unrequested rows",
    async status => {
      const { wrapper } = setup();
      const message = "Run Claude Code to refresh your login";
      vi.mocked(globalThis.fetch).mockResolvedValue(
        jsonResponse(
          usageEnvelope([
            usageTarget({
              provider_id: "claude",
              provider_name: "Claude Code",
              status,
              error: { code: "auth_expired", message, action: "sign_in", retry_after: null },
            }),
            statusTargets().codexAuthExpired,
          ])
        )
      );
      const { result } = renderHook(() => useProviderUsageActions("work"), { wrapper });
      act(() => result.current.runAction("claude", "refresh"));
      await waitFor(() =>
        expect(toast.warning).toHaveBeenCalledWith(
          "Claude Code usage still needs attention (work)",
          {
            description: message,
          }
        )
      );
      expect(toast.warning).toHaveBeenCalledTimes(1);
      expect(toast.error).not.toHaveBeenCalled();
    }
  );

  it("Should keep background collection outcomes silent", async () => {
    const { queryClient, wrapper } = setup();
    const envelope = usageEnvelope([statusTargets().keychainTokenExpired]);
    queryClient.setQueryData(providerUsageKeys.envelope("work"), envelope);
    vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(envelope));
    const invalidate = vi.spyOn(queryClient, "invalidateQueries").mockResolvedValue(undefined);
    const { result } = renderHook(() => useProviderUsageOpenRefresh("work"), { wrapper });
    act(() => result.current());
    await waitFor(() => expect(invalidate).toHaveBeenCalled());
    expect(toast.warning).not.toHaveBeenCalled();
  });

  it.each([
    ["explicit", "failure"],
    ["explicit", "success"],
    ["background", "failure"],
  ] as const)(
    "Should observe delayed %s refresh %s through the profile cache",
    async (intent, outcome) => {
      const { queryClient, wrapper } = setup();
      const initial = usageEnvelope([{ ...statusTargets().needsConsent, refreshing: true }], {
        profile_id: "work",
        revision: 20,
      });
      const key = providerUsageKeys.envelope("work");
      queryClient.setQueryData(
        key,
        usageEnvelope([statusTargets().needsConsent], { profile_id: "work", revision: 19 })
      );
      vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(initial));
      const { result } = renderHook(() => useRefreshProviderUsage("work"), { wrapper });
      act(() => result.current.mutate({ intent, providerIds: ["claude"] }));
      await waitFor(() => expect(result.current.isSuccess).toBe(true));
      expect(toast.warning).not.toHaveBeenCalled();
      const final = usageEnvelope(
        [
          outcome === "failure"
            ? statusTargets().keychainDenied
            : usageTarget({ provider_id: "claude", provider_name: "Claude" }),
          statusTargets().codexAuthExpired,
        ],
        { profile_id: "work", revision: 21 }
      );
      act(() => {
        queryClient.setQueryData(providerUsageKeys.envelope("personal"), final);
        queryClient.setQueryData(key, { ...final, revision: 19 });
      });
      expect(toast.warning).not.toHaveBeenCalled();
      void act(() => queryClient.setQueryData(key, final));
      if (intent === "explicit" && outcome === "failure") {
        expect(toast.warning).toHaveBeenCalledWith("Claude usage still needs attention (work)", {
          description: "Keychain access denied",
        });
      }
      const warningCount = intent === "explicit" && outcome === "failure" ? 1 : 0;
      expect(toast.warning).toHaveBeenCalledTimes(warningCount);
      void act(() => queryClient.setQueryData(key, { ...final, revision: 22 }));
      expect(toast.warning).toHaveBeenCalledTimes(warningCount);
      expect(globalThis.fetch).toHaveBeenCalledTimes(1);
    }
  );

  it("Should summarize one slow header refresh after every requested collection finishes", async () => {
    const { queryClient, wrapper } = setup();
    const initial = usageEnvelope(
      [
        { ...statusTargets().needsConsent, refreshing: true },
        { ...statusTargets().codexAuthExpired, refreshing: true },
      ],
      { profile_id: "work", revision: 20 }
    );
    vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(initial));
    const { result } = renderHook(() => useRefreshProviderUsage("work"), { wrapper });
    act(() => result.current.mutate({ intent: "explicit" }));
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    void act(() =>
      queryClient.setQueryData(providerUsageKeys.envelope("work"), {
        ...initial,
        revision: 21,
        targets: [statusTargets().keychainDenied, initial.targets[1]],
      })
    );
    expect(toast.warning).not.toHaveBeenCalled();
    void act(() =>
      queryClient.setQueryData(providerUsageKeys.envelope("work"), {
        ...initial,
        revision: 22,
        targets: [statusTargets().keychainDenied, statusTargets().codexAuthExpired],
      })
    );
    expect(toast.warning).toHaveBeenCalledTimes(1);
    expect(toast.warning).toHaveBeenCalledWith("2 providers still need attention (work)", {
      description: "Claude: Keychain access denied · Codex: Run Codex to refresh your login",
    });
  });

  it.each([
    ["switch", "before"],
    ["switch", "after"],
    ["unmount", "before"],
    ["unmount", "after"],
  ] as const)(
    "Should stop delayed feedback on %s when the HTTP response arrives %s cleanup",
    async (cleanup, timing) => {
      const { queryClient, wrapper } = setup();
      const initial = usageEnvelope([{ ...statusTargets().needsConsent, refreshing: true }], {
        profile_id: "work",
        revision: 20,
      });
      let respond!: (response: Response) => void;
      const pending = new Promise<Response>(resolve => {
        respond = resolve;
      });
      vi.mocked(globalThis.fetch).mockReturnValue(pending);
      const invalidate = vi.spyOn(queryClient, "invalidateQueries").mockResolvedValue(undefined);
      const { result, rerender, unmount } = renderHook(
        ({ profile }) => useRefreshProviderUsage(profile),
        { wrapper, initialProps: { profile: "work" } }
      );
      act(() => result.current.mutate({ intent: "explicit", providerIds: ["claude"] }));
      await waitFor(() => expect(refreshCalls()).toHaveLength(1));
      if (timing === "before") {
        act(() => respond(jsonResponse(initial)));
        await waitFor(() => expect(result.current.isSuccess).toBe(true));
      }
      if (cleanup === "switch") {
        rerender({ profile: "personal" });
        rerender({ profile: "work" });
      } else unmount();
      if (timing === "after") act(() => respond(jsonResponse(initial)));
      await waitFor(() => expect(invalidate).toHaveBeenCalled());
      void act(() =>
        queryClient.setQueryData(
          providerUsageKeys.envelope("work"),
          usageEnvelope([statusTargets().keychainDenied], { profile_id: "work", revision: 21 })
        )
      );
      expect(toast.warning).not.toHaveBeenCalled();
    }
  );

  it("Should summarize header refresh failures in one bounded warning", async () => {
    const { wrapper } = setup();
    const targets = Array.from({ length: 8 }, (_, index) => ({
      ...statusTargets().needsConsent,
      provider_id: `provider-${index}`,
      provider_name: `Provider ${index}`,
    }));
    vi.mocked(globalThis.fetch).mockResolvedValue(jsonResponse(usageEnvelope(targets)));
    const { result } = renderHook(() => useProviderUsageActions("work"), { wrapper });
    act(() => result.current.refreshAll());
    await waitFor(() =>
      expect(toast.warning).toHaveBeenCalledWith("8 providers still need attention (work)", {
        description:
          "Provider 0: Needs Keychain access · Provider 1: Needs Keychain access · Provider 2: Needs Keychain access · 5 more. Open Usage for details.",
      })
    );
    expect(toast.warning).toHaveBeenCalledTimes(1);
  });

  it.each(["all", "retry", "refresh"] as const)(
    "Should report a failed explicit %s even when the cache re-read succeeds",
    async action => {
      const { queryClient, wrapper } = setup();
      const envelope = defaultUsageEnvelope();
      vi.mocked(globalThis.fetch).mockImplementation(input => {
        const failed = (input as Request).method === "POST";
        return Promise.resolve(
          jsonResponse(
            failed ? { error: "Refresh refused", code: "unavailable" } : envelope,
            failed ? 503 : 200
          )
        );
      });
      const { result } = renderHook(
        () => ({
          usage: useProviderUsage("default"),
          actions: useProviderUsageActions("default"),
        }),
        { wrapper }
      );
      await waitFor(() => expect(result.current.usage.viewModel?.rows).toHaveLength(2));
      act(() => {
        if (action === "all") result.current.actions.refreshAll();
        else result.current.actions.runAction("codex", action);
      });
      await waitFor(() =>
        expect(toast.error).toHaveBeenCalledWith("Couldn't refresh provider usage (default)", {
          description: "Refresh refused",
        })
      );
      await waitFor(() => expect(result.current.actions.refreshing).toBe(false));
      expect(toast.error).toHaveBeenCalledTimes(1);
      await waitFor(() => {
        const reads = vi
          .mocked(globalThis.fetch)
          .mock.calls.filter(([input]) => (input as Request).method === "GET");
        expect(reads.length).toBeGreaterThanOrEqual(2);
        expect(queryClient.isFetching()).toBe(0);
      });
      expect(result.current.usage.viewModel?.rows).toHaveLength(2);
      expect(result.current.usage.errorMessage).toBeNull();
    }
  );

  it("Should keep background refresh failures silent", async () => {
    const { queryClient, wrapper } = setup();
    queryClient.setQueryData(providerUsageKeys.envelope("default"), defaultUsageEnvelope());
    vi.mocked(globalThis.fetch).mockRejectedValue(new TypeError("Failed to fetch"));
    const invalidate = vi.spyOn(queryClient, "invalidateQueries").mockResolvedValue(undefined);
    const { result } = renderHook(() => useProviderUsageOpenRefresh("default"), { wrapper });
    act(() => result.current());
    await waitFor(() => expect(invalidate).toHaveBeenCalled());
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("Should not refresh when saving Keychain consent fails", async () => {
    const { wrapper } = setup();
    const allowKeychain = vi.fn().mockRejectedValue(new Error("apply failed"));
    const { result } = renderHook(() => useProviderUsageActions("default", { allowKeychain }), {
      wrapper,
    });
    act(() => result.current.runAction("claude", "allow_keychain"));
    await waitFor(() => expect(allowKeychain).toHaveBeenCalled());
    await Promise.resolve();
    expect(refreshCalls()).toHaveLength(0);
  });

  it("Should open settings for a configure action without refreshing", async () => {
    const { wrapper } = setup();
    const configure = vi.fn();
    const { result } = renderHook(() => useProviderUsageActions("default", { configure }), {
      wrapper,
    });
    act(() => result.current.runAction("zai", "configure"));
    expect(configure).toHaveBeenCalledWith("zai");
    await Promise.resolve();
    expect(refreshCalls()).toHaveLength(0);
  });

  describe("names of proxy accounts", () => {
    const namesRead = () =>
      vi
        .mocked(globalThis.fetch)
        .mock.calls.map(([input]) => new URL((input as Request).url).searchParams)
        .filter(params => params.get("account_names") === "full")
        .map(params => params.get("profile"));
    const logins = (state: { viewModel: ReturnType<typeof useProviderUsage>["viewModel"] }) =>
      state.viewModel?.rows.map(row => row.login);
    const hideNames = (namesHidden: boolean) =>
      providerUsagePreferencesStore.trigger.changed({ profile: "work", patch: { namesHidden } });

    beforeEach(() => {
      // As the daemon does: complete names only for a read that asks for them.
      vi.mocked(globalThis.fetch).mockImplementation(async input => {
        const { searchParams } = new URL((input as Request).url);
        const profile = searchParams.get("profile") ?? "";
        const label =
          searchParams.get("account_names") === "full"
            ? `${profile}@studio.example`
            : `${profile.slice(0, 2)}***@***.example`;
        return jsonResponse(
          usageEnvelope(
            [
              pooledTarget({
                provider_id: "claude",
                provider_name: "Claude",
                pool: { state: "open", accounts_total: 1, accounts_available: 1, reopens_at: null },
                accounts: [poolAccount({ id: `acc_${profile}`, label })],
              }),
            ],
            { profile_id: profile }
          )
        );
      });
    });
    afterEach(() => {
      hideNames(false);
      setHostedBrowserMode(undefined);
    });

    it("Should keep the accounts of each profile apart, also after the page loads again", async () => {
      // A page that loads again starts with an empty cache.
      for (const { wrapper } of [setup(), setup()]) {
        const { result, rerender, unmount } = renderHook(
          ({ profile }) => useProviderUsage(profile),
          { wrapper, initialProps: { profile: "work" } }
        );
        for (const profile of ["work", "personal", "work"]) {
          rerender({ profile });
          // Between two profiles the view has no row at all, never one of the other profile.
          expect(
            result.current.viewModel?.rows.every(row => row.id === `acc_${profile}`) ?? true
          ).toBe(true);
          await waitFor(() =>
            expect(logins(result.current)).toEqual([`${profile}@studio.example`])
          );
        }
        unmount();
      }
    });

    it("Should read complete names only while they are shown", async () => {
      const { queryClient, wrapper } = setup();
      hideNames(true);
      const { result } = renderHook(() => useProviderUsage("work"), { wrapper });
      await waitFor(() => expect(logins(result.current)).toEqual(["wo***@***.example"]));
      expect(namesRead()).toEqual([]);

      act(() => hideNames(false));
      await waitFor(() => expect(logins(result.current)).toEqual(["work@studio.example"]));
      expect(namesRead()).toEqual(["work"]);
      // The shared envelope never has them.
      expect(
        JSON.stringify(queryClient.getQueryData(providerUsageKeys.envelope("work")))
      ).not.toContain("work@");

      act(() => hideNames(true));
      expect(logins(result.current)).toEqual(["wo***@***.example"]);
    });

    it("Should keep the masked names for a remote client", async () => {
      const { wrapper } = setup();
      setHostedBrowserMode(true);
      const { result } = renderHook(() => useProviderUsage("work"), { wrapper });
      await waitFor(() => expect(logins(result.current)).toEqual(["wo***@***.example"]));
      expect(namesRead()).toEqual([]);
    });

    it("Should read no names without a proxy account", async () => {
      const { wrapper } = setup();
      vi.mocked(globalThis.fetch).mockImplementation(async () =>
        jsonResponse(defaultUsageEnvelope())
      );
      const { result } = renderHook(() => useProviderUsage("work"), { wrapper });
      await waitFor(() => expect(result.current.viewModel?.rows).toHaveLength(2));
      expect(globalThis.fetch).toHaveBeenCalledTimes(1);
    });
  });

  describe("useProviderProxy", () => {
    const pooled = buildProviderUsageViewModel(pooledUsageEnvelope());
    const pathsOf = () =>
      vi.mocked(globalThis.fetch).mock.calls.map(([input]) => {
        const { method, url } = input as Request;
        return `${method} ${new URL(url).pathname}`;
      });
    const serve = (answers: Record<string, () => Response>) =>
      vi.mocked(globalThis.fetch).mockImplementation(async input => {
        const { method, url } = input as Request;
        const answer = answers[`${method} ${new URL(url).pathname}`];
        if (!answer) throw new Error(`no answer for ${method} ${url}`);
        return answer();
      });

    it("Should read nothing while no provider uses the proxy", () => {
      const { wrapper } = setup();
      const direct = buildProviderUsageViewModel(defaultUsageEnvelope());
      const { result } = renderHook(
        () => useProviderProxy("default", direct, { remoteClient: false }),
        { wrapper }
      );
      expect(globalThis.fetch).not.toHaveBeenCalled();
      expect(result.current).toMatchObject({
        connection: { pageUrl: null, checking: false },
        viewModel: direct,
      });
    });

    it.each([
      ["http://127.0.0.1:8317", false, "http://127.0.0.1:8317/management.html"],
      [
        "https://user:secret@proxy.studio.example/team?key=secret#secret",
        false,
        "https://proxy.studio.example/management.html",
      ],
      ["javascript:alert(1)", false, null],
      ["http://127.0.0.1:8317", true, null],
    ])(
      "Should give the page of the proxy only as a plain web address (%s, remote %s)",
      async (base_url, remoteClient, pageUrl) => {
        const { wrapper } = setup();
        serve({ "GET /api/provider-proxy": () => jsonResponse(proxyStatus({ base_url })) });
        const { result } = renderHook(() => useProviderProxy("default", pooled, { remoteClient }), {
          wrapper,
        });
        if (remoteClient) expect(pathsOf()).toEqual([]);
        else await waitFor(() => expect(pathsOf()).toEqual(["GET /api/provider-proxy"]));
        await waitFor(() => expect(result.current.connection.pageUrl).toBe(pageUrl));
        // Only the local operator can ask the daemon to contact the proxy.
        expect(result.current.connection.check === null).toBe(remoteClient);
      }
    );

    describe("the state of the proxy", () => {
      const offline = buildProviderUsageViewModel(
        usageEnvelope(pooledUsageEnvelope().targets.map(target => offlinePool(target)))
      );
      const stateOf = ({ current }: { current: ReturnType<typeof useProviderProxy> }) =>
        current.viewModel?.proxy?.state;

      it("Should show the operator's check on every surface, then its reason by code", async () => {
        const answer = createDeferred<Response>();
        const { wrapper } = setup();
        vi.mocked(globalThis.fetch).mockImplementation(async input => {
          const { method, url } = input as Request;
          if (url.endsWith("/check")) return answer.promise;
          return jsonResponse(method === "GET" ? proxyStatus() : pooledUsageEnvelope());
        });
        const surface = () =>
          renderHook(() => useProviderProxy("default", offline, { remoteClient: false }), {
            wrapper,
          }).result;
        const [popover, usageWindow] = [surface(), surface()];
        await waitFor(() => expect(stateOf(usageWindow)).toBe("offline"));

        act(() => popover.current.connection.check?.());
        await waitFor(() => expect(stateOf(usageWindow)).toBe("checking"));
        expect(stateOf(popover)).toBe("checking");
        expect(usageWindow.current.connection.checking).toBe(true);

        const previous = getLocalePreference();
        try {
          act(() => {
            setLocalePreference("pt-BR");
          });
          answer.resolve(
            jsonResponse(
              {
                error: "The provider proxy at http://127.0.0.1:8317 does not answer.",
                code: "provider_proxy_unreachable",
              },
              400
            )
          );
          await waitFor(() =>
            expect(toast.error).toHaveBeenCalledWith("O proxy dos provedores não responde.")
          );
          await waitFor(() => expect(stateOf(usageWindow)).toBe("offline"));
        } finally {
          act(() => {
            setLocalePreference(previous);
          });
        }
      });

      it.each([
        ["offline", offlinePool, "O proxy dos provedores não responde."],
        [
          "checking",
          (target: ProviderUsageTarget) => offlinePool(target, "checking"),
          "Verificando o proxy",
        ],
        [
          "hidden",
          (target: ProviderUsageTarget) => unreadPool(target, "key-refused"),
          "O proxy dos provedores recusou a chave de gerenciamento. O CompozyOS só tentará novamente quando você mudar a chave.",
        ],
      ] as const)(
        "Should know that the proxy is %s when the daemon denies its settings",
        async (state, withError, portuguese) => {
          serve({
            "GET /api/provider-proxy": () =>
              jsonResponse(
                {
                  error: "Only the operator can change the provider proxy.",
                  code: "provider_proxy_operator_only",
                },
                403
              ),
          });
          const targets = pooledUsageEnvelope().targets.map(target => withError(target));
          const usage = buildProviderUsageViewModel(usageEnvelope(targets));
          const { wrapper } = setup();
          const { result } = renderHook(
            () => useProviderProxy("default", usage, { remoteClient: false }),
            { wrapper }
          );
          await waitFor(() => expect(pathsOf()).toEqual(["GET /api/provider-proxy"]));
          expect(result.current.connection.pageUrl).toBeNull();
          expect(stateOf(result)).toBe(state);
          const [error = null] = targets.map(target => target.error);
          expect(providerUsageReason(error, "en")).toBe(error?.message);
          expect(providerUsageReason(error, "pt-BR")).toBe(portuguese);
        }
      );
    });

    it("Should test one account, then read the proxy and the usage again", async () => {
      const { queryClient, wrapper } = setup();
      const recheck = "POST /api/provider-proxy/accounts/acc_theo/recheck";
      let passes = false;
      serve({
        "GET /api/provider-proxy": () => jsonResponse(proxyStatus()),
        [recheck]: () =>
          passes
            ? jsonResponse(proxyStatus())
            : jsonResponse({ error: "Cannot recheck the provider proxy account." }, 500),
      });
      const envelope = providerUsageKeys.envelope("default");
      queryClient.setQueryData(envelope, pooledUsageEnvelope());
      const { result } = renderHook(
        () => useProviderProxy("default", pooled, { remoteClient: false }),
        { wrapper }
      );
      await waitFor(() => expect(result.current.connection.accountTest).not.toBeNull());
      const reads = () => pathsOf().filter(path => path === "GET /api/provider-proxy").length;
      const test = () => result.current.connection.accountTest?.run("acc_theo");
      await act(async () => {
        await expect(test()).rejects.toMatchObject({ status: 500 });
      });
      await waitFor(() => expect(reads()).toBe(2));
      expect(queryClient.getQueryState(envelope)?.isInvalidated).toBe(true);

      passes = true;
      await act(async () => {
        await expect(test()).resolves.toBeUndefined();
      });
      await waitFor(() => expect(reads()).toBe(3));
      expect(pathsOf().filter(path => path === recheck)).toHaveLength(2);
    });

    it("Should know why no account can be tested, and give a remote client no test", async () => {
      const { wrapper } = setup();
      const recheck = {
        available: false,
        enabled: true,
        reason: "verify_endpoint_unavailable",
      } as const;
      serve({ "GET /api/provider-proxy": () => jsonResponse(proxyStatus({ recheck })) });
      const testOf = (remoteClient: boolean) =>
        renderHook(() => useProviderProxy("default", pooled, { remoteClient }), { wrapper }).result;
      const [local, remote] = [testOf(false), testOf(true)];
      await waitFor(() =>
        expect(local.current.connection.accountTest?.unavailable).toBe(
          "verify_endpoint_unavailable"
        )
      );
      expect(remote.current.connection.accountTest).toBeNull();
    });

    it("Should read the accounts again after a check, and say why a check failed", async () => {
      const { wrapper } = setup();
      let answers = false;
      serve({
        "GET /api/provider-proxy": () =>
          jsonResponse(proxyStatus({ state: answers ? "connected" : "unreachable" })),
        "POST /api/provider-proxy/check": () =>
          answers
            ? jsonResponse(proxyStatus())
            : jsonResponse({ error: "The provider proxy does not answer." }, 400),
        "POST /api/provider-usage/refresh": () => jsonResponse(pooledUsageEnvelope()),
      });
      const offline = buildProviderUsageViewModel(
        usageEnvelope(pooledUsageEnvelope().targets.map(target => offlinePool(target)))
      );
      const { result } = renderHook(
        () => useProviderProxy("default", offline, { remoteClient: false }),
        { wrapper }
      );
      await waitFor(() => expect(result.current.viewModel?.proxy?.state).toBe("offline"));

      act(() => result.current.connection.check?.());
      await waitFor(() =>
        expect(toast.error).toHaveBeenCalledWith("The provider proxy does not answer.")
      );
      // The operator already has the reason: the read that follows stays quiet.
      await waitFor(() => expect(refreshCalls()).toHaveLength(1));
      expect(await requestBody(refreshCalls()[0] ?? -1)).toMatchObject({
        intent: "background",
        provider_ids: ["claude", "codex"],
      });

      answers = true;
      act(() => result.current.connection.check?.());
      await waitFor(() => expect(refreshCalls()).toHaveLength(2));
      expect(await requestBody(refreshCalls()[1] ?? -1)).toEqual({
        profile: "default",
        intent: "explicit",
        provider_ids: ["claude", "codex"],
      });
      await waitFor(() => expect(result.current.connection.checking).toBe(false));
      expect(pathsOf().filter(path => path === "POST /api/provider-proxy/check")).toHaveLength(2);
    });
  });

  describe("useProviderUsageStream", () => {
    function fakeSource() {
      const listeners = new Map<string, Set<EventListener>>();
      const source: StreamEventSource & { emit: (type: string) => void; closed: boolean } = {
        closed: false,
        onmessage: null,
        onerror: null,
        onopen: null,
        addEventListener: (type, listener) => {
          const set = listeners.get(type) ?? new Set();
          set.add(listener as EventListener);
          listeners.set(type, set);
        },
        removeEventListener: (type, listener) => {
          listeners.get(type)?.delete(listener as EventListener);
        },
        close: () => {
          source.closed = true;
        },
        emit: type => {
          const data = JSON.stringify({ revision: 15, boot_id: "b_1" });
          for (const listener of listeners.get(type) ?? []) {
            listener(new MessageEvent(type, { data }));
          }
        },
      };
      return source;
    }

    function openUsage(profile: string, { wrapper }: ReturnType<typeof setup>) {
      const source = fakeSource();
      const eventSourceFactory = () => source;
      const usage = renderHook(() => useProviderUsage(profile), { wrapper });
      const stream = renderHook(() => useProviderUsageStream(profile, { eventSourceFactory }), {
        wrapper,
      });
      return { source, usage, stream };
    }

    it("Should cover a burst of changes with one immediate and one trailing read", async () => {
      const stale = createDeferred<Response>();
      const fetch = vi.mocked(globalThis.fetch);
      fetch.mockResolvedValueOnce(jsonResponse(defaultUsageEnvelope()));
      const {
        source,
        usage: { result },
      } = openUsage("default", setup());
      await waitFor(() => expect(result.current.viewModel?.revision).toBe(14));
      fetch.mockClear();
      fetch
        .mockReturnValueOnce(stale.promise)
        .mockImplementation(async () => jsonResponse(usageEnvelope([], { revision: 34 })));

      source.emit("provider_usage_changed");
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
      for (let i = 0; i < 19; i++) source.emit("provider_usage_changed");
      stale.resolve(jsonResponse(usageEnvelope([], { revision: 15 })));
      await waitFor(() => expect(result.current.viewModel?.revision).toBe(34));
      const requests = fetch.mock.calls.map((_, index) => fetchRequest(index));
      expect({
        attempts: requests.length,
        aborts: requests.filter(request => request.signal.aborted).length,
      }).toEqual({ attempts: 2, aborts: 0 });
    });

    it.each([
      { action: "replace a stalled warm read after five seconds", closed: false },
      { action: "leave the warm read alone after the stream closes", closed: true },
    ])("Should $action even during a burst", async ({ closed }) => {
      const stale = createDeferred<Response>();
      const fetch = vi.mocked(globalThis.fetch);
      fetch.mockResolvedValueOnce(jsonResponse(defaultUsageEnvelope()));
      const { source, usage, stream } = openUsage("default", setup());
      await waitFor(() => expect(usage.result.current.viewModel?.revision).toBe(14));
      fetch.mockClear();
      fetch
        .mockReturnValueOnce(stale.promise)
        .mockResolvedValueOnce(jsonResponse(usageEnvelope([], { revision: 34 })));

      vi.useFakeTimers();
      try {
        source.emit("provider_usage_changed");
        source.emit("provider_usage_changed");
        await act(async () => {
          await vi.advanceTimersByTimeAsync(4_999);
        });
        for (let i = 0; i < 18; i++) source.emit("provider_usage_changed");
        expect(fetch).toHaveBeenCalledTimes(1);
        expect(fetchRequest(0).signal.aborted).toBe(false);

        if (closed) stream.unmount();
        await act(async () => {
          await vi.advanceTimersByTimeAsync(10);
        });
        expect(fetch).toHaveBeenCalledTimes(closed ? 1 : 2);
        expect(fetchRequest(0).signal.aborted).toBe(!closed);
        expect(usage.result.current.viewModel?.revision).toBe(closed ? 14 : 34);

        stale.resolve(jsonResponse(usageEnvelope([], { revision: 15 })));
        await act(async () => {
          await vi.advanceTimersByTimeAsync(5_000);
        });
        expect(usage.result.current.viewModel?.revision).toBe(closed ? 15 : 34);
        expect(fetch).toHaveBeenCalledTimes(closed ? 1 : 2);
      } finally {
        vi.useRealTimers();
      }
    });

    it("Should replace a stuck warm read and its queued follow-up on reconnect", async () => {
      const stale = createDeferred<Response>();
      const fetch = vi.mocked(globalThis.fetch);
      fetch.mockResolvedValueOnce(jsonResponse(defaultUsageEnvelope()));
      const { source, usage } = openUsage("default", setup());
      await waitFor(() => expect(usage.result.current.viewModel?.revision).toBe(14));
      fetch.mockClear();
      fetch
        .mockReturnValueOnce(stale.promise)
        .mockResolvedValueOnce(jsonResponse(usageEnvelope([], { revision: 1 })));

      source.emit("provider_usage_changed");
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
      source.emit("provider_usage_changed");
      source.emit("ready");
      await waitFor(() => expect(usage.result.current.viewModel?.revision).toBe(1));
      expect(fetchRequest(0).signal.aborted).toBe(true);

      await act(async () => {
        stale.resolve(jsonResponse(usageEnvelope([], { revision: 15 })));
        await stale.promise;
      });
      expect(usage.result.current.viewModel?.revision).toBe(1);
      expect(fetch).toHaveBeenCalledTimes(2);
    });

    it("Should cover a reconnect during the first read and changes during a failed follow-up", async () => {
      const initial = createDeferred<Response>();
      const reconnect = createDeferred<Response>();
      const latest = createDeferred<Response>();
      const fetch = vi
        .mocked(globalThis.fetch)
        .mockReturnValueOnce(initial.promise)
        .mockReturnValueOnce(reconnect.promise)
        .mockReturnValueOnce(latest.promise);
      const { source, usage } = openUsage("default", setup());
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
      source.emit("ready");
      expect(usage.result.current.loading).toBe(true);
      initial.resolve(jsonResponse(defaultUsageEnvelope()));
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
      expect(fetchRequest(0).signal.aborted).toBe(false);

      source.emit("provider_usage_changed");
      reconnect.reject(new TypeError("Failed to fetch"));
      await waitFor(() => expect(usage.result.current.daemonUnavailable).toBe(true));
      expect(usage.result.current.viewModel?.revision).toBe(14);
      expect(fetchRequest(1).signal.aborted).toBe(false);
      latest.resolve(jsonResponse(usageEnvelope([], { revision: 1 })));
      await waitFor(() => expect(usage.result.current.viewModel?.revision).toBe(1));
      expect(usage.result.current.daemonUnavailable).toBe(false);
      expect(fetch).toHaveBeenCalledTimes(3);
    });

    it("Should drop queued work on close without disturbing another profile or an active reader", async () => {
      const context = setup();
      const first = createDeferred<Response>();
      const second = createDeferred<Response>();
      const last = createDeferred<Response>();
      const fetch = vi
        .mocked(globalThis.fetch)
        .mockReturnValueOnce(first.promise)
        .mockReturnValueOnce(second.promise)
        .mockReturnValueOnce(last.promise);
      const personal = openUsage("default", context);
      const work = openUsage("work", context);
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(2));
      personal.source.emit("provider_usage_changed");
      work.source.emit("ready");
      personal.stream.unmount();
      first.resolve(jsonResponse(defaultUsageEnvelope()));
      await waitFor(() => expect(personal.usage.result.current.viewModel?.revision).toBe(14));
      expect(fetchRequest(0).signal.aborted).toBe(false);
      expect(fetch).toHaveBeenCalledTimes(2);

      second.resolve(jsonResponse(usageEnvelope([], { profile_id: "work" })));
      await waitFor(() => expect(fetch).toHaveBeenCalledTimes(3));
      expect(new URL(fetchRequest(2).url).search).toBe("?profile=work");
      work.source.emit("provider_usage_changed");
      work.stream.unmount();
      work.usage.unmount();
      expect(fetchRequest(2).signal.aborted).toBe(true);
      last.resolve(jsonResponse(usageEnvelope([], { profile_id: "work", revision: 15 })));
      await waitFor(() => expect(context.queryClient.isFetching()).toBe(0));
      expect(fetch).toHaveBeenCalledTimes(3);
    });

    it("Should invalidate the idle envelope on ready and on every change frame", async () => {
      const { queryClient, wrapper } = setup();
      const invalidate = vi.spyOn(queryClient, "invalidateQueries").mockResolvedValue(undefined);
      const source = fakeSource();
      const factory = vi.fn(() => source);
      const { unmount } = renderHook(
        () => useProviderUsageStream("default", { eventSourceFactory: factory }),
        { wrapper }
      );
      expect(factory).toHaveBeenCalledWith("/api/provider-usage/stream?profile=default");

      source.emit("ready");
      source.emit("provider_usage_changed");
      expect(invalidate).toHaveBeenCalledTimes(2);
      expect(invalidate).toHaveBeenCalledWith({
        queryKey: providerUsageKeys.envelope("default"),
        exact: true,
      });

      unmount();
      expect(source.closed).toBe(true);
      source.emit("provider_usage_changed");
      expect(invalidate).toHaveBeenCalledTimes(2);
    });
  });

  describe("saved preferences", () => {
    const savedEnvelope = () =>
      JSON.parse(localStorage.getItem(PROVIDER_USAGE_PREFERENCES_STORAGE_KEY) ?? "{}");

    it("Should save each profile's choice on its own", () => {
      const { trigger } = providerUsagePreferencesStore;
      trigger.changed({ profile: "suite-work", patch: { pinnedId: "codex", namesHidden: true } });
      trigger.changed({ profile: "suite-home", patch: { period: "session" } });
      const { byProfile } = providerUsagePreferencesStore.getSnapshot().context;
      expect(byProfile["suite-work"]).toEqual({
        ...DEFAULT_PROVIDER_USAGE_PREFERENCES,
        pinnedId: "codex",
        namesHidden: true,
      });
      expect(byProfile["suite-home"]).toEqual({
        ...DEFAULT_PROVIDER_USAGE_PREFERENCES,
        period: "session",
      });
      expect(savedEnvelope().context.byProfile["suite-work"].pinnedId).toBe("codex");
    });

    it("Should ignore the parts of a saved choice that it cannot read", () => {
      const saved: unknown = {
        byProfile: { work: { period: "year", pinnedId: 4, byNextReset: true }, broken: "x" },
      };
      expect(
        mergeProviderUsagePreferences(
          saved as Parameters<typeof mergeProviderUsagePreferences>[0],
          { byProfile: {} }
        )
      ).toEqual({
        byProfile: { work: { ...DEFAULT_PROVIDER_USAGE_PREFERENCES, byNextReset: true } },
      });
    });

    it("Should load the saved choices again, without the parts that it cannot read", async () => {
      providerUsagePreferencesStore.trigger.changed({
        profile: "suite-reload",
        patch: { period: "session" },
      });
      const envelope = savedEnvelope();
      envelope.context.byProfile["suite-reload"] = { period: "year", pinnedId: "codex" };
      envelope.context.byProfile["suite-broken"] = "x";
      localStorage.setItem(PROVIDER_USAGE_PREFERENCES_STORAGE_KEY, JSON.stringify(envelope));

      await rehydrateStore(providerUsagePreferencesStore);

      const { byProfile } = providerUsagePreferencesStore.getSnapshot().context;
      expect(byProfile["suite-reload"]).toEqual({
        ...DEFAULT_PROVIDER_USAGE_PREFERENCES,
        pinnedId: "codex",
      });
      expect(byProfile).not.toHaveProperty("suite-broken");
    });
  });
});
