// Suite: window-manager client registration hook
// Invariant: browser registration reuses one stable client ID, omits active_desktop_id on a page's
// first registration and asks for the desktop it showed on a re-registration (falling back to the
// daemon's default when refused), never unregisters during React cleanup, and retries
// registration with bounded backoff.
// Owning layer: the browser-client registration lifecycle.
import { act, renderHook, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDeferred } from "@/test/event-recorder";

import {
  registerWindowManagerClient,
  unregisterWindowManagerClient,
  WindowManagerApiError,
} from "../../adapters/window-manager-api";
import type { WindowManagerRegisteredClientView } from "../../lib/window-manager-types";
import { isDesktopShell } from "../../lib/desktop-shell-bridge";
import { WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY } from "../../lib/window-manager-client-identity";
import { useWindowManagerClient } from "../use-window-manager-client";

vi.mock("../../adapters/window-manager-api", async importOriginal => ({
  WindowManagerApiError: (
    await importOriginal<typeof import("../../adapters/window-manager-api")>()
  ).WindowManagerApiError,
  registerWindowManagerClient: vi.fn(),
  unregisterWindowManagerClient: vi.fn(),
}));

vi.mock("../../lib/desktop-shell-bridge", () => ({
  isDesktopShell: vi.fn(() => false),
}));

function client(presentationRevision = 1): WindowManagerRegisteredClientView {
  return {
    workspaceId: "workspace:test",
    clientId: "client:stable",
    kind: "browser",
    presentationRevision,
    contextRevision: 1,
    activeDesktopId: "desktop:main",
    focusedWindowId: null,
    focusOrder: [],
    activeTab: {},
    paletteContext: {
      windowFocused: false,
      windowInSplit: false,
      desktopWindowCount: 0,
      scopeGlobal: false,
      shellDesktop: false,
      focusedSessionState: null,
      workspaceTrusted: true,
      destinationIntent: null,
    },
    connectedAt: "2026-07-22T00:00:00Z",
    attachmentToken: "attachment-token",
    globalShortcuts: [],
  };
}

beforeEach(() => {
  window.sessionStorage.clear();
  Reflect.set(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY, "client:stable");
  vi.mocked(isDesktopShell).mockReturnValue(false);
  // Matches the adapter's real shape: retiring a registration is awaited.
  vi.mocked(unregisterWindowManagerClient).mockResolvedValue(undefined);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  Reflect.deleteProperty(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY);
});

describe("useWindowManagerClient", () => {
  it("Should wait for the document lock before registering the client", async () => {
    const ready = createDeferred<void>();
    vi.stubGlobal("navigator", {
      locks: {
        request: async (
          _name: string,
          _options: LockOptions,
          claim: LockGrantedCallback<unknown>
        ) => {
          await ready.promise;
          return claim({ name: "test", mode: "exclusive" });
        },
      },
    });
    vi.mocked(registerWindowManagerClient).mockResolvedValue(client());
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));

    expect(registerWindowManagerClient).not.toHaveBeenCalled();
    await act(async () => ready.resolve());
    await waitFor(() => expect(result.current.client).toEqual(client()));
    expect(registerWindowManagerClient).toHaveBeenCalledOnce();
    window.dispatchEvent(new Event("pagehide"));
  });

  it("Should register once with the stable ID and no active desktop hint", async () => {
    vi.mocked(registerWindowManagerClient).mockResolvedValue(client());
    const { result, rerender, unmount } = renderHook(
      ({ workspaceId }: { workspaceId: string | null }) =>
        useWindowManagerClient(workspaceId, "marketing"),
      { initialProps: { workspaceId: "workspace:test" } }
    );

    await waitFor(() => expect(result.current.client).toEqual(client()));
    rerender({ workspaceId: "workspace:test" });
    unmount();

    expect(registerWindowManagerClient).toHaveBeenCalledOnce();
    expect(registerWindowManagerClient).toHaveBeenCalledWith(
      "workspace:test",
      "marketing",
      "client:stable",
      undefined,
      "browser",
      expect.any(AbortSignal)
    );
    expect(unregisterWindowManagerClient).not.toHaveBeenCalled();
  });

  it("Should retry a failed registration with the same stable ID", async () => {
    vi.useFakeTimers();
    vi.mocked(registerWindowManagerClient)
      .mockRejectedValueOnce(new Error("daemon restarting"))
      .mockResolvedValueOnce(client());
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));

    await act(async () => {
      await Promise.resolve();
    });
    expect(result.current.status).toBe("error");

    await act(() => vi.advanceTimersByTimeAsync(500));
    await act(async () => {
      await Promise.resolve();
    });

    expect(result.current.status).toBe("registered");
    expect(registerWindowManagerClient).toHaveBeenCalledTimes(2);
    expect(vi.mocked(registerWindowManagerClient).mock.calls.map(call => call.slice(0, 4))).toEqual(
      [
        ["workspace:test", "marketing", "client:stable", undefined],
        ["workspace:test", "marketing", "client:stable", undefined],
      ]
    );
  });

  it("Should register in the profile it enters without unregistering anywhere", async () => {
    vi.mocked(registerWindowManagerClient).mockImplementation(async (_workspace, profile) => ({
      ...client(),
      activeDesktopId: profile,
    }));
    const { result, rerender } = renderHook(
      ({ profileId }: { profileId: string }) => useWindowManagerClient("workspace:test", profileId),
      { initialProps: { profileId: "marketing" } }
    );
    await waitFor(() => expect(result.current.status).toBe("registered"));

    rerender({ profileId: "research" });
    await waitFor(() => expect(result.current.client?.activeDesktopId).toBe("research"));

    // Registering is the whole gesture: the daemon's claim moves the attachment, so
    // this side never issues a delete that could outlive the switch it followed.
    expect(vi.mocked(registerWindowManagerClient).mock.calls.map(call => call[1])).toEqual([
      "marketing",
      "research",
    ]);
    expect(unregisterWindowManagerClient).not.toHaveBeenCalled();
  });

  it("Should notify dependent reads before React observes the current registration", async () => {
    const previous = createDeferred<WindowManagerRegisteredClientView>();
    const current = createDeferred<WindowManagerRegisteredClientView>();
    vi.mocked(registerWindowManagerClient)
      .mockReturnValueOnce(previous.promise)
      .mockReturnValueOnce(current.promise);
    const events: string[] = [];
    const onRegistered = (clientId: string) => {
      events.push(`accepted:${clientId}`);
    };
    const { rerender } = renderHook(
      ({ profileId }: { profileId: string }) => {
        const registration = useWindowManagerClient("workspace:test", profileId, onRegistered);
        useEffect(() => {
          if (registration.client) events.push(`rendered:${registration.client.activeDesktopId}`);
        }, [registration.client]);
      },
      { initialProps: { profileId: "marketing" } }
    );

    rerender({ profileId: "research" });
    await act(async () => previous.resolve({ ...client(), activeDesktopId: "marketing" }));
    expect(events).toEqual([]);

    await act(async () => current.resolve({ ...client(), activeDesktopId: "research" }));
    expect(events).toEqual(["accepted:client:stable", "rendered:research"]);
  });

  it("Should survive a rapid switch back without deleting the current attachment", async () => {
    vi.mocked(registerWindowManagerClient).mockImplementation(async (_workspace, profile) => ({
      ...client(),
      activeDesktopId: profile,
    }));
    const { result, rerender } = renderHook(
      ({ profileId }: { profileId: string }) => useWindowManagerClient("workspace:test", profileId),
      { initialProps: { profileId: "marketing" } }
    );
    await waitFor(() => expect(result.current.status).toBe("registered"));

    // A → B → A faster than any request completes. A stale delete for A landing
    // after the second A registration would drop the attachment the operator is
    // actually looking at, so no delete is issued at all.
    rerender({ profileId: "research" });
    rerender({ profileId: "marketing" });

    await waitFor(() => expect(result.current.client?.activeDesktopId).toBe("marketing"));
    expect(unregisterWindowManagerClient).not.toHaveBeenCalled();
    expect(result.current.status).toBe("registered");
  });

  it("Should leave the client unregistered when the profile it enters refuses", async () => {
    vi.mocked(registerWindowManagerClient)
      .mockResolvedValueOnce(client())
      .mockRejectedValueOnce(new Error("daemon restarting"));
    const { result, rerender } = renderHook(
      ({ profileId }: { profileId: string }) => useWindowManagerClient("workspace:test", profileId),
      { initialProps: { profileId: "marketing" } }
    );
    await waitFor(() => expect(result.current.status).toBe("registered"));

    rerender({ profileId: "research" });
    await waitFor(() => expect(result.current.status).toBe("error"));

    // A failed claim leaves this client presenting nothing, which its retry repairs
    // — never the profile the operator already left.
    expect(result.current.client).toBeNull();
    expect(unregisterWindowManagerClient).not.toHaveBeenCalled();
  });

  it.each(["timer", "visibility", "explicit"] as const)(
    "Should retain the failure during %s recovery until registration succeeds",
    async recovery => {
      vi.useFakeTimers();
      let visibilityState: DocumentVisibilityState = "visible";
      vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibilityState);
      const failure = new Error("profile needs recovery");
      let resolveRetry!: (view: WindowManagerRegisteredClientView) => void;
      vi.mocked(registerWindowManagerClient)
        .mockRejectedValueOnce(failure)
        .mockImplementationOnce(() => new Promise(resolve => (resolveRetry = resolve)));
      const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));
      await act(async () => {
        await Promise.resolve();
      });
      expect(result.current.error).toBe(failure);

      if (recovery === "timer") {
        await act(() => vi.advanceTimersByTimeAsync(500));
      } else if (recovery === "visibility") {
        for (const next of ["hidden", "visible"] as const) {
          act(() => {
            visibilityState = next;
            document.dispatchEvent(new Event("visibilitychange"));
          });
        }
      } else {
        act(() => result.current.reregister());
      }
      expect(result.current.status).toBe("registering");
      expect(result.current.error).toBe(failure);
      await act(async () => resolveRetry(client()));
      expect(result.current.status).toBe("registered");
      expect(result.current.error).toBeNull();
    }
  );

  it("Should pause failed-registration retries while the document is hidden", async () => {
    vi.useFakeTimers();
    let visibilityState: DocumentVisibilityState = "visible";
    vi.spyOn(document, "visibilityState", "get").mockImplementation(() => visibilityState);
    vi.mocked(registerWindowManagerClient)
      .mockRejectedValueOnce(new Error("daemon restarting"))
      .mockResolvedValueOnce(client());
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));

    await act(async () => {
      await Promise.resolve();
    });
    expect(result.current.status).toBe("error");

    act(() => {
      visibilityState = "hidden";
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await act(() => vi.advanceTimersByTimeAsync(8_000));
    expect(registerWindowManagerClient).toHaveBeenCalledOnce();

    act(() => {
      visibilityState = "visible";
      document.dispatchEvent(new Event("visibilitychange"));
    });
    await act(async () => {
      await Promise.resolve();
    });

    expect(registerWindowManagerClient).toHaveBeenCalledTimes(2);
    expect(result.current.status).toBe("registered");
  });

  it("Should perform one stable-ID registration for one explicit recovery request", async () => {
    vi.mocked(registerWindowManagerClient)
      .mockResolvedValueOnce(client(1))
      .mockResolvedValueOnce(client(2));
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));

    await waitFor(() => expect(result.current.status).toBe("registered"));
    act(() => result.current.reregister());
    expect(result.current.registrationEpoch).toBe(1);
    expect(result.current.client).toBeNull();
    await waitFor(() => expect(result.current.client?.presentationRevision).toBe(2));

    expect(registerWindowManagerClient).toHaveBeenCalledTimes(2);
    expect(result.current.clientId).toBe("client:stable");
  });

  it("Should ask for the desktop it showed and report its focus on a re-registration", async () => {
    vi.mocked(registerWindowManagerClient)
      .mockResolvedValueOnce(client(1))
      .mockResolvedValueOnce({ ...client(2), activeDesktopId: "desktop:two" });
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));
    await waitFor(() => expect(result.current.status).toBe("registered"));
    expect(result.current.restoredFocus).toBeNull();

    // The daemon restarted and forgot this client's view.
    act(() =>
      result.current.reregister({ activeDesktopId: "desktop:two", focusedWindowId: "win-w" })
    );
    expect(result.current.restoredFocus).toBeNull();
    await waitFor(() => expect(result.current.client?.activeDesktopId).toBe("desktop:two"));

    expect(vi.mocked(registerWindowManagerClient).mock.calls.map(call => call[3])).toEqual([
      undefined,
      "desktop:two",
    ]);
    expect(result.current.restoredFocus).toBe("win-w");
    act(() => result.current.restoreSettled("win-other"));
    expect(result.current.restoredFocus).toBe("win-w");
    act(() => result.current.restoreSettled("win-w"));
    expect(result.current.restoredFocus).toBeNull();
  });

  it("Should keep a pending restore through a second loss before it settles", async () => {
    vi.mocked(registerWindowManagerClient)
      .mockResolvedValueOnce(client(1))
      .mockResolvedValueOnce({ ...client(2), activeDesktopId: "desktop:two" })
      .mockResolvedValueOnce({ ...client(3), activeDesktopId: "desktop:two" });
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));
    await waitFor(() => expect(result.current.status).toBe("registered"));

    act(() =>
      result.current.reregister({ activeDesktopId: "desktop:two", focusedWindowId: "win-w" })
    );
    await waitFor(() => expect(result.current.client?.presentationRevision).toBe(2));
    // Lost again before the focus applied: the view it reads now is the daemon's default.
    act(() =>
      result.current.reregister({ activeDesktopId: "desktop:default", focusedWindowId: null })
    );
    await waitFor(() => expect(result.current.client?.presentationRevision).toBe(3));

    expect(vi.mocked(registerWindowManagerClient).mock.calls.map(call => call[3])).toEqual([
      undefined,
      "desktop:two",
      "desktop:two",
    ]);
    expect(result.current.restoredFocus).toBe("win-w");
  });

  it("Should register without the desktop hint when the daemon refuses it", async () => {
    const refused = new WindowManagerApiError("window manager desktop not found", 404, {
      error: "window manager desktop not found",
      code: "window_manager_desktop_not_found",
      workspaceId: "workspace:test",
      currentRevision: null,
      conflicts: [],
      diagnostics: [],
    });
    vi.mocked(registerWindowManagerClient)
      .mockResolvedValueOnce(client(1))
      .mockRejectedValueOnce(refused)
      .mockResolvedValueOnce(client(2));
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));
    await waitFor(() => expect(result.current.status).toBe("registered"));

    act(() =>
      result.current.reregister({ activeDesktopId: "desktop:gone", focusedWindowId: "win-w" })
    );
    await waitFor(() => expect(result.current.client?.presentationRevision).toBe(2));

    expect(vi.mocked(registerWindowManagerClient).mock.calls.map(call => call[3])).toEqual([
      undefined,
      "desktop:gone",
      undefined,
    ]);
    // The refusal surfaces no error; the window is still refocused if it exists.
    expect(result.current.error).toBeNull();
    expect(result.current.status).toBe("registered");
    expect(result.current.restoredFocus).toBe("win-w");
  });

  it("Should hide a registered client immediately when the workspace changes", async () => {
    let resolveNext!: (view: WindowManagerRegisteredClientView) => void;
    vi.mocked(registerWindowManagerClient)
      .mockResolvedValueOnce(client())
      .mockImplementationOnce(() => new Promise(resolve => (resolveNext = resolve)));
    const { result, rerender } = renderHook(
      ({ workspaceId }: { workspaceId: string }) =>
        useWindowManagerClient(workspaceId, "marketing"),
      { initialProps: { workspaceId: "workspace:test" } }
    );

    await waitFor(() => expect(result.current.status).toBe("registered"));
    rerender({ workspaceId: "workspace:next" });

    expect(result.current.client).toBeNull();
    expect(result.current.status).toBe("registering");

    resolveNext({ ...client(2), workspaceId: "workspace:next" });
    await waitFor(() => expect(result.current.client?.workspaceId).toBe("workspace:next"));
  });

  it("Should register as a shell client when the desktop bridge is present", async () => {
    vi.mocked(isDesktopShell).mockReturnValue(true);
    vi.mocked(registerWindowManagerClient).mockResolvedValue({ ...client(), kind: "shell" });
    const { result } = renderHook(() => useWindowManagerClient("workspace:test", "marketing"));

    await waitFor(() => expect(result.current.status).toBe("registered"));
    expect(registerWindowManagerClient).toHaveBeenCalledWith(
      "workspace:test",
      "marketing",
      "client:stable",
      undefined,
      "shell",
      expect.any(AbortSignal)
    );
  });
});
