// Suite: operator session presence lifecycle
// Invariant: one mounted session window owns at most one acquire/renew request
// at a time, so a slow request cannot leak a second presence lease.
// Owning layer: session presence hook. No prior suite owned this lifecycle.
import { QueryClient, QueryClientProvider, useMutation } from "@tanstack/react-query";
import type { PropsWithChildren } from "react";
import { sessionKeys } from "../../lib/query-keys";
import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("../../adapters/session-presence-api", () => ({
  acquireSessionPresence: vi.fn(),
  releaseSessionPresence: vi.fn(() => Promise.resolve()),
  renewSessionPresence: vi.fn(() => Promise.resolve("renewed")),
}));

import {
  acquireSessionPresence,
  releaseSessionPresence,
  renewSessionPresence,
} from "../../adapters/session-presence-api";
import { SessionApiError } from "../../adapters/session-api-errors";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import {
  PRESENCE_LEASE_TTL_MS,
  PRESENCE_RENEW_INTERVAL_MS,
  PRESENCE_RETRY_INTERVAL_MS,
  useSessionPresence,
} from "../use-session-presence";

let client: QueryClient;
function wrapper({ children }: PropsWithChildren) {
  return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
}

describe("useSessionPresence", () => {
  it("Should stop acquiring a lease after the session is removed", async () => {
    vi.mocked(acquireSessionPresence).mockRejectedValue(
      new SessionApiError("gone", 404, undefined, { code: "session_not_found" })
    );
    renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true), { wrapper });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(30000);
    });
    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);
    expect(renewSessionPresence).not.toHaveBeenCalled();
  });

  beforeEach(() => {
    client = new QueryClient();
    vi.useFakeTimers();
    vi.mocked(acquireSessionPresence).mockReset();
    vi.mocked(acquireSessionPresence).mockResolvedValue("lease-alpha");
    vi.mocked(releaseSessionPresence).mockReset();
    vi.mocked(releaseSessionPresence).mockResolvedValue();
    vi.mocked(renewSessionPresence).mockReset();
    vi.mocked(renewSessionPresence).mockResolvedValue("renewed");
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  it.each([
    new SessionApiError("Starting", 503, undefined, { code: "daemon_starting" }),
    new SessionApiError("404 page not found", 404),
  ])("Should resume remote presence after a temporary refusal %s", async error => {
    vi.mocked(acquireSessionPresence).mockRejectedValueOnce(error);
    renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true, "cmp_remote"), { wrapper });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_RENEW_INTERVAL_MS * 2);
    });
    expect(acquireSessionPresence).toHaveBeenCalledTimes(2);
    expect(renewSessionPresence).toHaveBeenCalledExactlyOnceWith(
      "ws-alpha",
      "sess-alpha",
      "lease-alpha",
      expect.any(AbortSignal),
      "cmp_remote"
    );
  });

  it("Should pause presence during deletion and recover after a rejected deletion", async () => {
    let rejectDelete!: (error: Error) => void;
    const { result } = renderHook(
      () => {
        useSessionPresence("ws-alpha", "sess-alpha", true);
        return useMutation({
          mutationKey: sessionKeys.deletions(),
          mutationFn: (_target: { id: string }) =>
            new Promise<void>((_resolve, reject) => {
              rejectDelete = reject;
            }),
        });
      },
      { wrapper }
    );
    await act(async () => {
      await Promise.resolve();
    });
    await act(async () => {
      result.current.mutate({ id: "sess-alpha" });
      await vi.advanceTimersByTimeAsync(1);
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });
    expect(renewSessionPresence).not.toHaveBeenCalled();
    expect(releaseSessionPresence).not.toHaveBeenCalled();
    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);
    await act(async () => {
      rejectDelete(new Error("Deletion refused"));
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(acquireSessionPresence).toHaveBeenCalledTimes(2);
  });

  it("Should release the original session lease when switching to a deleting session", async () => {
    const { result, rerender } = renderHook(
      ({ sessionId }) => {
        useSessionPresence("ws-alpha", sessionId, true);
        return useMutation({
          mutationKey: sessionKeys.deletions(),
          mutationFn: (_target: { id: string }) => new Promise<void>(() => undefined),
        });
      },
      { wrapper, initialProps: { sessionId: "sess-alpha" } }
    );
    await act(async () => Promise.resolve());
    await act(async () => {
      result.current.mutate({ id: "sess-beta" });
      await vi.advanceTimersByTimeAsync(1);
    });
    rerender({ sessionId: "sess-beta" });
    expect(releaseSessionPresence).toHaveBeenCalledExactlyOnceWith(
      "ws-alpha",
      "sess-alpha",
      "lease-alpha"
    );
    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);
  });

  it("Should not overlap lease acquisition while the first request is pending", async () => {
    vi.mocked(acquireSessionPresence).mockReturnValue(new Promise(() => undefined));

    renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true), { wrapper });

    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(15_000);
    });

    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);
  });

  it("Should not overlap lease renewal while the current request is pending", async () => {
    vi.mocked(acquireSessionPresence).mockResolvedValue("lease-alpha");
    vi.mocked(renewSessionPresence).mockReturnValue(new Promise(() => undefined));

    renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true), { wrapper });
    await act(async () => Promise.resolve());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(20_000);
    });

    expect(renewSessionPresence).toHaveBeenCalledTimes(1);
  });

  it("Should retain and retry the current lease after a transient renewal failure", async () => {
    vi.mocked(renewSessionPresence)
      .mockResolvedValueOnce("retryable-error")
      .mockResolvedValueOnce("renewed");

    renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true), { wrapper });
    await act(async () => Promise.resolve());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_RENEW_INTERVAL_MS + PRESENCE_RETRY_INTERVAL_MS);
    });

    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);
    expect(renewSessionPresence).toHaveBeenCalledTimes(2);
    expect(renewSessionPresence).toHaveBeenNthCalledWith(
      2,
      "ws-alpha",
      "sess-alpha",
      "lease-alpha",
      expect.any(AbortSignal)
    );
  });

  it("Should acquire a new lease after the daemon rejects the current lease", async () => {
    vi.mocked(renewSessionPresence).mockResolvedValueOnce("lease-invalid");

    renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true), { wrapper });
    await act(async () => Promise.resolve());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_RENEW_INTERVAL_MS + PRESENCE_RETRY_INTERVAL_MS);
    });

    expect(renewSessionPresence).toHaveBeenCalledTimes(1);
    expect(acquireSessionPresence).toHaveBeenCalledTimes(2);
  });

  it("Should release a lease that arrives after the watcher unmounts", async () => {
    let resolveAcquire: ((leaseId: string) => void) | undefined;
    vi.mocked(acquireSessionPresence).mockReturnValue(
      new Promise(resolve => {
        resolveAcquire = resolve;
      })
    );
    const { unmount } = renderHook(() => useSessionPresence("ws-alpha", "sess-alpha", true), {
      wrapper,
    });

    unmount();
    await act(async () => resolveAcquire?.("lease-late"));

    expect(releaseSessionPresence).toHaveBeenCalledExactlyOnceWith(
      "ws-alpha",
      "sess-alpha",
      "lease-late"
    );
  });

  it("Should share one lease across concurrent watchers and release only when the last unmounts", async () => {
    const first = renderHook(() => useSessionPresence("ws-alpha", "sess-shared", true), {
      wrapper,
    });
    const second = renderHook(() => useSessionPresence("ws-alpha", "sess-shared", true), {
      wrapper,
    });
    await act(async () => Promise.resolve());

    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);

    first.unmount();
    expect(releaseSessionPresence).not.toHaveBeenCalled();

    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_RENEW_INTERVAL_MS);
    });
    expect(renewSessionPresence).toHaveBeenCalledTimes(1);

    second.unmount();
    expect(releaseSessionPresence).toHaveBeenCalledExactlyOnceWith(
      "ws-alpha",
      "sess-shared",
      "lease-alpha"
    );
  });

  it("Should acquire once then pause renewals for a stopped session without live subagents and resume when active", async () => {
    const stopped: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-stopped",
      workspace_id: "ws-alpha",
      state: "stopped",
      subagent_summary: { attention: 0, failed: 0, live: 0, most_urgent: "", total: 1 },
    };
    client.setQueryData(sessionKeys.byId("sess-stopped", "default"), stopped);

    const { unmount } = renderHook(() => useSessionPresence("ws-alpha", "sess-stopped", true), {
      wrapper,
    });
    await act(async () => Promise.resolve());
    expect(acquireSessionPresence).toHaveBeenCalledTimes(1);

    // No redundant renewals while stopped and idle across multiple TTLs.
    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_LEASE_TTL_MS * 4);
    });
    expect(renewSessionPresence).not.toHaveBeenCalled();

    // Resuming the session immediately re-acquires presence and resumes renewals.
    act(() => {
      client.setQueryData(sessionKeys.byId("sess-stopped", "default"), {
        ...stopped,
        state: "active",
      });
    });
    await act(async () => Promise.resolve());
    expect(acquireSessionPresence).toHaveBeenCalledTimes(2);

    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_RENEW_INTERVAL_MS);
    });
    expect(renewSessionPresence).toHaveBeenCalledTimes(1);

    unmount();
  });

  it("Should skip redundant release POST after a paused stopped-session lease has expired", async () => {
    const stopped: SessionPayload = {
      ...primarySessionFixture,
      id: "sess-stopped-release",
      workspace_id: "ws-alpha",
      state: "stopped",
      subagent_summary: { attention: 0, failed: 0, live: 0, most_urgent: "", total: 0 },
    };
    client.setQueryData(sessionKeys.detail("ws-alpha", "sess-stopped-release"), stopped);

    const { unmount } = renderHook(
      () => useSessionPresence("ws-alpha", "sess-stopped-release", true),
      { wrapper }
    );
    await act(async () => Promise.resolve());
    await act(async () => {
      await vi.advanceTimersByTimeAsync(PRESENCE_LEASE_TTL_MS + 1_000);
    });
    unmount();
    expect(releaseSessionPresence).not.toHaveBeenCalled();
  });

  it("Should pause renewals while the document is hidden and resume when visible again", async () => {
    const descriptor = Object.getOwnPropertyDescriptor(document, "visibilityState");
    let state: DocumentVisibilityState = "visible";
    Object.defineProperty(document, "visibilityState", {
      configurable: true,
      get: () => state,
    });
    try {
      const { unmount } = renderHook(() => useSessionPresence("ws-alpha", "sess-vis", true), {
        wrapper,
      });
      await act(async () => Promise.resolve());
      expect(acquireSessionPresence).toHaveBeenCalledTimes(1);

      state = "hidden";
      document.dispatchEvent(new Event("visibilitychange"));
      await act(async () => {
        await vi.advanceTimersByTimeAsync(PRESENCE_LEASE_TTL_MS * 2);
      });
      expect(renewSessionPresence).not.toHaveBeenCalled();

      state = "visible";
      document.dispatchEvent(new Event("visibilitychange"));
      await act(async () => Promise.resolve());
      expect(acquireSessionPresence).toHaveBeenCalledTimes(2);
      unmount();
    } finally {
      if (descriptor) Object.defineProperty(document, "visibilityState", descriptor);
      else Reflect.deleteProperty(document, "visibilityState");
    }
  });
});
