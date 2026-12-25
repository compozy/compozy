// Suite: Profile discovery state preservation for multi-computer and local aggregate label reads
// Invariant: Pending, failed (503), or denied (403) profile discovery never invents a healthy
//            implicit default owner or emits unrestricted catalog lookups, discards stale cached
//            profiles on failed/denied refreshes, retries only retryable profile failures, and
//            preserves concrete local scope and verified offline profiles.
// Owning layer: hooks & lib (systems/session/hooks, systems/session/lib)
import { QueryClient, QueryClientProvider, type UseQueryResult } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { profileKeys } from "@/systems/profiles/lib/query-keys";
import { ProfileApiError } from "@/systems/profiles/adapters/profiles-api";
import { resetProfileViews, setProfileView } from "@/systems/profiles/stores/profile-view-store";
import type { ProfilePayload } from "@/systems/profiles";

import {
  buildRemoteSource,
  resolveProfilesDiscovery,
} from "../../lib/computer-sessions-source-helpers";
import { sourceCatalogKey } from "../../lib/session-labels-model";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import { useSessionLabelSources } from "../use-session-label-sources";

function jsonResp(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
}

function makeProfilePayload(name: string): ProfilePayload {
  return {
    id: name,
    name,
    is_default: name === "default",
    color: null,
    icon: null,
    emoji: null,
    archived_at: null,
  } as unknown as ProfilePayload;
}

function makeRemoteComputerSource(
  overrides: Partial<ComputerSessionsSource> = {}
): ComputerSessionsSource {
  return {
    key: "cmp_peer",
    isLocal: false,
    name: "Peer Studio",
    computer: makeComputerFixture({ id: "cmp_peer", name: "Peer Studio", status: "connected" }),
    read: "ok",
    detail: "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 2,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    profiles: [],
    ...overrides,
  };
}

function makeCatalogBody(name: string, rev = "c1") {
  return {
    revision: rev,
    groups: [],
    labels: [
      {
        id: `lbl-${name.toLowerCase()}`,
        group_id: null,
        name,
        name_key: name.toLowerCase(),
        color: "#3B82F6",
        position: 0,
        archived: false,
      },
    ],
  };
}

afterEach(() => {
  resetProfileViews();
  vi.restoreAllMocks();
});

describe("Session label profile discovery state preservation", () => {
  it("Should preserve real remote profile discovery states (delayed load, 503 after cache with Retry, 403 after cache without Retry, and verified offline cache)", () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const computer = makeComputerFixture({
      id: "cmp_peer",
      name: "Peer Studio",
      status: "connected",
    });
    const refetchProfiles = vi.fn();
    const cachedProfiles = [makeProfilePayload("default"), makeProfilePayload("work")];

    // 1. Delayed initial load: loading status, zero invented profiles, no retry callback.
    const loadingResult = resolveProfilesDiscovery({
      query: {
        status: "pending",
        isSuccess: false,
        isError: false,
        data: undefined,
        error: null,
        refetch: refetchProfiles,
      } as unknown as UseQueryResult<ProfilePayload[]>,
      includeProfiles: true,
      offline: false,
      denied: false,
    });
    expect(loadingResult.status).toBe("loading");
    expect(loadingResult.profiles).toEqual([]);
    expect(loadingResult.retry).toBeUndefined();

    // 2. Failed background refresh (503) while cached profiles exist: discards cached profiles, retries profiles query via source.retry().
    const failedRefreshSource = buildRemoteSource({
      computer,
      facetsQuery: undefined,
      wsQuery: undefined,
      profilesQuery: {
        status: "error",
        isSuccess: false,
        isError: true,
        data: cachedProfiles,
        error: new ProfileApiError("Profiles temporarily unavailable", 503, "unavailable", ""),
        refetch: refetchProfiles,
      } as unknown as UseQueryResult<ProfilePayload[]>,
      includeProfiles: true,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: qc,
    });
    expect(failedRefreshSource.profilesStatus).toBe("error");
    expect(failedRefreshSource.profiles).toEqual([]);
    failedRefreshSource.retryProfiles?.();
    expect(refetchProfiles).toHaveBeenCalledTimes(1);
    failedRefreshSource.retry();
    expect(refetchProfiles).toHaveBeenCalledTimes(2);

    // 3. Denied background refresh (403) while cached profiles exist: discards cached profiles, disallows retry.
    refetchProfiles.mockClear();
    const deniedRefreshSource = buildRemoteSource({
      computer,
      facetsQuery: undefined,
      wsQuery: undefined,
      profilesQuery: {
        status: "error",
        isSuccess: false,
        isError: true,
        data: cachedProfiles,
        error: new ProfileApiError("Forbidden", 403, "remote_scope_denied", ""),
        refetch: refetchProfiles,
      } as unknown as UseQueryResult<ProfilePayload[]>,
      includeProfiles: true,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: qc,
    });
    expect(deniedRefreshSource.profilesStatus).toBe("forbidden");
    expect(deniedRefreshSource.profiles).toEqual([]);
    expect(deniedRefreshSource.retryProfiles).toBeUndefined();
    deniedRefreshSource.retry();
    expect(refetchProfiles).not.toHaveBeenCalled();

    // 4. Verified offline cached profiles remain available when not denied.
    const offlineDiscovery = resolveProfilesDiscovery({
      query: {
        status: "success",
        isSuccess: true,
        isError: false,
        data: cachedProfiles,
        error: null,
        refetch: refetchProfiles,
      } as unknown as UseQueryResult<ProfilePayload[]>,
      includeProfiles: true,
      offline: true,
      denied: false,
    });
    expect(offlineDiscovery.status).toBe("ok");
    expect(offlineDiscovery.profiles.map(p => p.name)).toEqual(["default", "work"]);

    qc.clear();
  });

  it("Should prevent implicit default catalog lookup on remote delayed load, recover two profiles on 503 -> Retry, and block retry on 403", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const remoteCatalogUrls: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) {
        return jsonResp([makeProfilePayload("default")]);
      }
      if (url.includes("/c/cmp_peer/api/session-labels")) {
        remoteCatalogUrls.push(url);
        const parsed = new URL(url, "http://localhost");
        const profile = parsed.searchParams.get("profile");
        if (profile === "work") return jsonResp(makeCatalogBody("PeerWork", "pw1"));
        if (profile === "default") return jsonResp(makeCatalogBody("PeerDefault", "pd1"));
        return jsonResp(makeCatalogBody("ImplicitDefaultLeak", "leak"));
      }
      if (url.includes("/api/session-labels")) {
        return jsonResp(makeCatalogBody("LocalDefault", "l1"));
      }
      return jsonResp({});
    });

    const localSource: ComputerSessionsSource = {
      key: LOCAL_COMPUTER_ID,
      isLocal: true,
      name: "This computer",
      computer: LOCAL_COMPUTER,
      read: "ok",
      detail: "This computer",
      canOperate: true,
      canCreate: true,
      facets: undefined,
      count: 1,
      needsYou: 0,
      working: 0,
      laterCount: 0,
      workspaces: [],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
      profiles: [{ id: "default", name: "default", archived: false }],
      profilesStatus: "ok",
    };

    const retryPeerProfiles = vi.fn();
    const { result, rerender } = renderHook(
      ({ peer }: { peer: ComputerSessionsSource }) =>
        useSessionLabelSources({ multiSources: [localSource, peer] }),
      {
        initialProps: {
          peer: makeRemoteComputerSource({
            profiles: [],
            profilesStatus: "loading",
          }),
        },
        wrapper: wrap(qc),
      }
    );

    // 1. Delayed remote profile load: status is loading, ZERO implicit default catalog fetches.
    await waitFor(() =>
      expect(
        result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "default"))?.status
      ).toBe("ok")
    );
    expect(result.current.sources.find(s => s.computerId === "cmp_peer")?.status).toBe("loading");
    expect(remoteCatalogUrls).toEqual([]);

    // 2. Remote profile discovery fails with 503: surfaces error, ZERO implicit default fetches, retrySource retries profiles query.
    rerender({
      peer: makeRemoteComputerSource({
        profiles: [],
        profilesStatus: "error",
        profilesError: "Profiles 503",
        retryProfiles: retryPeerProfiles,
      }),
    });
    const erroredPeer = result.current.sources.find(s => s.computerId === "cmp_peer");
    expect(erroredPeer?.status).toBe("error");
    expect(erroredPeer?.error).toBe("Profiles 503");
    expect(remoteCatalogUrls).toEqual([]);

    act(() => {
      result.current.retrySource?.(sourceCatalogKey("cmp_peer", ""));
    });
    expect(retryPeerProfiles).toHaveBeenCalledTimes(1);

    // 3. Profiles retry succeeds with two profiles (default + work): loads BOTH concrete catalogs cleanly.
    rerender({
      peer: makeRemoteComputerSource({
        profiles: [
          { id: "default", name: "default", archived: false },
          { id: "work", name: "work", archived: false },
        ],
        profilesStatus: "ok",
      }),
    });
    await waitFor(() => {
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "default"))?.status).toBe(
        "ok"
      );
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "work"))?.status).toBe(
        "ok"
      );
    });
    expect(
      result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "work"))?.labels[0]?.name
    ).toBe("PeerWork");
    expect(remoteCatalogUrls.every(url => url.includes("profile="))).toBe(true);

    // 4. Subsequent 403 on profile discovery: clears cached peer choices, surfaces forbidden, retrySource does nothing.
    retryPeerProfiles.mockClear();
    rerender({
      peer: makeRemoteComputerSource({
        profiles: [],
        profilesStatus: "forbidden",
        profilesError: "Forbidden",
        retryProfiles: undefined,
      }),
    });
    const peerSourcesAfter403 = result.current.sources.filter(s => s.computerId === "cmp_peer");
    expect(peerSourcesAfter403).toHaveLength(1);
    expect(peerSourcesAfter403[0]?.status).toBe("forbidden");
    expect(peerSourcesAfter403[0]?.labels).toEqual([]);
    act(() => {
      result.current.retrySource?.(sourceCatalogKey("cmp_peer", ""));
    });
    expect(retryPeerProfiles).not.toHaveBeenCalled();

    qc.clear();
  });

  it("Should gate local All profiles on real profile discovery (delayed load, 503 -> Retry, 403 after cache) while keeping concrete local scope working", async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let resolveInitialProfiles: ((resp: Response) => void) | null = null;
    let profilesMode: "pending" | "ok" | "503" | "403" = "pending";
    let profilesCalls = 0;
    const catalogUrls: string[] = [];

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) {
        profilesCalls += 1;
        if (profilesMode === "pending") {
          return new Promise<Response>(resolve => {
            resolveInitialProfiles = resolve;
          });
        }
        if (profilesMode === "503") {
          return jsonResp({ error: { code: "unavailable", message: "Profiles unavailable" } }, 503);
        }
        if (profilesMode === "403") {
          return jsonResp({ error: { code: "remote_scope_denied", message: "Forbidden" } }, 403);
        }
        return jsonResp([makeProfilePayload("default"), makeProfilePayload("work")]);
      }
      if (url.includes("/api/session-labels")) {
        catalogUrls.push(url);
        const parsed = new URL(url, "http://localhost");
        const profile = parsed.searchParams.get("profile");
        return jsonResp(makeCatalogBody(profile === "work" ? "LocalWork" : "LocalDefault", "c1"));
      }
      return jsonResp({});
    });

    setProfileView({ kind: "aggregate" });

    const { result } = renderHook(() => useSessionLabelSources(), { wrapper: wrap(qc) });

    // 1. Delayed local All profiles load: loading state, ZERO invented healthy "default" catalog fetches.
    expect(result.current.sources).toHaveLength(1);
    expect(result.current.sources[0]?.status).toBe("loading");
    expect(catalogUrls).toEqual([]);

    // 2. Profiles resolve with two profiles -> loads BOTH default and work catalogs.
    profilesMode = "ok";
    act(() => {
      resolveInitialProfiles?.(
        jsonResp([makeProfilePayload("default"), makeProfilePayload("work")])
      );
    });
    await waitFor(() => {
      expect(
        result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "default"))?.status
      ).toBe("ok");
      expect(
        result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "work"))?.status
      ).toBe("ok");
    });

    // 3. Background refresh 503 after cached profiles: discards stale choices, surfaces error, retrySource recovers both profiles.
    profilesMode = "503";
    await act(async () => {
      await qc.invalidateQueries({ queryKey: profileKeys.list() });
    });
    await waitFor(() => expect(result.current.sources[0]?.status).toBe("error"));
    expect(result.current.sources).toHaveLength(1);
    expect(result.current.sources[0]?.labels).toEqual([]);

    profilesMode = "ok";
    act(() => {
      result.current.retrySource?.(sourceCatalogKey(LOCAL_COMPUTER_ID, ""));
    });
    await waitFor(() => {
      expect(
        result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "work"))?.status
      ).toBe("ok");
    });

    // 4. Background refresh 403 after cached profiles: discards stale choices, surfaces forbidden, retrySource emits 0 calls.
    profilesMode = "403";
    await act(async () => {
      await qc.invalidateQueries({ queryKey: profileKeys.list() });
    });
    await waitFor(() => expect(result.current.sources[0]?.status).toBe("forbidden"));
    expect(result.current.sources[0]?.labels).toEqual([]);
    const callsAt403 = profilesCalls;
    act(() => {
      result.current.retrySource?.(sourceCatalogKey(LOCAL_COMPUTER_ID, ""));
    });
    expect(profilesCalls).toBe(callsAt403);

    // 5. Switching to concrete local profile "work" works immediately despite failed All-profiles discovery.
    act(() => {
      setProfileView({ kind: "profile", profile: "work" });
    });
    await waitFor(() => {
      expect(
        result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "work"))?.status
      ).toBe("ok");
    });
    expect(
      result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "work"))?.labels[0]?.name
    ).toBe("LocalWork");

    qc.clear();
  });
});
