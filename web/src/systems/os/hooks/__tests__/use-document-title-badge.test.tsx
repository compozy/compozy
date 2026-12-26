// Suite: document title badge
// Invariant: the tab title and, in the desktop app, the app icon badge carry the
// cross-workspace needs-you total while it is above zero, return to clean at zero
// and on unmount, and the title never accumulates the count into its own base.
// Owning layer: unit (systems/os/hooks + lib)
import { act, renderHook } from "@testing-library/react";
import { focusManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/systems/profiles", () => ({
  useProfileReadScope: () => ({ destination: "default" }),
}));
vi.mock("@/systems/notifications/adapters/attention-api", () => ({
  listAttentionNotifications: vi.fn(),
  acknowledgeAttentionNotifications: vi.fn(),
}));

import { listAttentionNotifications } from "@/systems/notifications/adapters/attention-api";
import { useBellNotifications } from "../use-bell-notifications";

import { formatTitleBadge, resetDocumentTitleBase } from "../../lib/document-title";
import { useDocumentTitleBadge } from "../use-document-title-badge";

const BASE_TITLE = "CompozyOS";

beforeEach(() => {
  resetDocumentTitleBase();
  document.title = BASE_TITLE;
});

describe("useDocumentTitleBadge (UT-054)", () => {
  it("Should refresh unread counts and clear the title while the tab stays hidden", async () => {
    vi.useFakeTimers();
    const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    focusManager.setFocused(false);
    const client = new QueryClient();
    let count = 2;
    vi.mocked(listAttentionNotifications).mockImplementation(async () => ({
      snapshot: "snapshot",
      total: count,
      needs_you: count,
      finished: 0,
      items: [],
    }));
    const { unmount } = renderHook(
      () => useDocumentTitleBadge(useBellNotifications(new Set()).count),
      {
        wrapper: ({ children }: { children: ReactNode }) =>
          createElement(QueryClientProvider, { client }, children),
      }
    );
    try {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1);
      });
      expect(document.title).toBe("(2) CompozyOS");
      count = 3;
      // Hidden, the bell keeps only the title current, on its slow cadence.
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5_001);
      });
      expect(document.title).toBe("(2) CompozyOS");
      await act(async () => {
        await vi.advanceTimersByTimeAsync(25_000);
      });
      expect(document.title).toBe("(3) CompozyOS");
      count = 0;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(30_001);
      });
      expect(document.title).toBe(BASE_TITLE);
    } finally {
      unmount();
      client.clear();
      visibility.mockRestore();
      focusManager.setFocused(undefined);
      vi.useRealTimers();
    }
  });

  it("Should replace the count rather than nest it as the count changes", () => {
    const { rerender } = renderHook(({ count }) => useDocumentTitleBadge(count), {
      initialProps: { count: 1 },
    });

    rerender({ count: 2 });
    rerender({ count: 12 });

    expect(document.title).toBe("(12) CompozyOS");
  });

  it("Should restore the clean title on unmount", () => {
    const { unmount } = renderHook(() => useDocumentTitleBadge(2));
    expect(document.title).toBe("(2) CompozyOS");

    unmount();

    expect(document.title).toBe(BASE_TITLE);
  });

  it("Should mirror the count onto the desktop app icon and clear it on unmount", () => {
    const setBadgeCount = vi.fn(async (_count: number) => undefined);
    window.compozyShell = { attention: { setBadgeCount } } as unknown as Window["compozyShell"];
    try {
      const { rerender, unmount } = renderHook(({ count }) => useDocumentTitleBadge(count), {
        initialProps: { count: 2 },
      });
      expect(setBadgeCount).toHaveBeenLastCalledWith(2);

      rerender({ count: 0 });
      expect(setBadgeCount).toHaveBeenLastCalledWith(0);
      rerender({ count: 7 });
      expect(setBadgeCount).toHaveBeenLastCalledWith(7);

      unmount();
      expect(setBadgeCount).toHaveBeenLastCalledWith(0);
    } finally {
      delete window.compozyShell;
    }
  });

  it("Should update tray activity when the attention count stays at zero", () => {
    const setBadgeCount = vi.fn(async () => undefined);
    window.compozyShell = {
      attention: { tray: true, setBadgeCount },
    } as unknown as Window["compozyShell"];
    try {
      const { rerender, unmount } = renderHook(
        ({ working }) => useDocumentTitleBadge(0, working, "tray"),
        {
          initialProps: { working: false },
        }
      );
      expect(setBadgeCount).toHaveBeenLastCalledWith(0, false, "tray");
      rerender({ working: true });
      expect(setBadgeCount).toHaveBeenLastCalledWith(0, true, "tray");
      unmount();
      expect(setBadgeCount).toHaveBeenLastCalledWith(0, false, "quit");
    } finally {
      delete window.compozyShell;
    }
  });

  it("Should format over whatever base title the document declares", () => {
    expect(formatTitleBadge("CompozyOS", 0)).toBe("CompozyOS");
    expect(formatTitleBadge("CompozyOS", 5)).toBe("(5) CompozyOS");
  });
});
