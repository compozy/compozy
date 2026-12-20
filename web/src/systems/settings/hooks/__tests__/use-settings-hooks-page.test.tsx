import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { buildHooksDisplayRows } from "@/systems/settings/lib/retired-hooks";
import type { HookCatalogEntry } from "@/systems/settings/types";

import { useSettingsHooksPage } from "../use-settings-hooks-page";

const scope = vi.hoisted(() => ({ destination: "marketing" }));
const workspace = vi.hoisted(() => ({ activeWorkspaceId: "ws-a" as string | null }));
const catalog = vi.hoisted(() => ({ hooks: [] as HookCatalogEntry[] }));
const mutations = vi.hoisted(() => ({
  putHook: vi.fn(),
}));

vi.mock("../use-settings-page", () => ({
  useSettingsPage: () => ({ restart: null }),
}));

vi.mock("@/systems/profiles", () => ({
  useProfileReadScope: () => ({
    destination: scope.destination,
    destinationOwner: null,
  }),
}));

vi.mock("@/systems/workspace", () => ({
  useActiveWorkspace: () => ({ activeWorkspaceId: workspace.activeWorkspaceId }),
}));

vi.mock("@/systems/settings", () => ({
  SettingsApiError: Error,
  buildHooksDisplayRows: (...args: Parameters<typeof buildHooksDisplayRows>) =>
    buildHooksDisplayRows(...args),
  useHookCatalog: () => ({
    data: { hooks: catalog.hooks },
    error: null,
    isLoading: false,
    refetch: vi.fn(),
  }),
  usePutSettingsHook: () => ({ error: null, mutate: mutations.putHook }),
  useSettingsHooks: () => ({
    data: {
      hooks: [
        {
          declaration: { enabled: false, event: "loop.execution.completed", matcher: {} },
          name: "build",
        },
      ],
    },
    error: null,
    isLoading: false,
    refetch: vi.fn(),
  }),
  useSettingsHooksExtensions: () => ({
    data: { transport_parity: { settings_http: true } },
    error: null,
    isLoading: false,
    refetch: vi.fn(),
  }),
}));

describe("useSettingsHooksPage", () => {
  beforeEach(() => {
    scope.destination = "marketing";
    workspace.activeWorkspaceId = "ws-a";
    catalog.hooks = [];
    for (const mutation of Object.values(mutations)) mutation.mockReset();
  });

  it("Should isolate pending hook mutations by destination and request", () => {
    const { result, rerender } = renderHook(() => useSettingsHooksPage());
    const hook = result.current.hooks[0];
    if (!hook) throw new Error("Expected the hook fixture.");

    act(() => result.current.toggleHookEnabled(hook, true));
    expect(result.current.pendingHookName).toBe("build");
    const firstSettled = mutations.putHook.mock.calls[0]?.[1]?.onSettled;
    if (typeof firstSettled !== "function") throw new Error("Expected the first settlement.");

    workspace.activeWorkspaceId = "ws-b";
    rerender();
    expect(result.current.pendingHookName).toBeNull();

    act(() => result.current.toggleHookEnabled(hook, true));
    expect(result.current.pendingHookName).toBe("build");
    const secondSettled = mutations.putHook.mock.calls[1]?.[1]?.onSettled;
    if (typeof secondSettled !== "function") throw new Error("Expected the second settlement.");

    void act(() => firstSettled());
    expect(result.current.pendingHookName).toBe("build");

    void act(() => secondSettled());
    expect(result.current.pendingHookName).toBeNull();
  });

  it("Should count retired catalog hooks separately from live hooks", () => {
    catalog.hooks = [
      {
        name: "legacy-notify",
        event: "task.run.completed",
        mode: "async",
        source: "config",
        order: 0,
        priority: 100,
        required: false,
        matcher: {},
        retired: true,
        retirement_replacement: "loop.execution.completed",
      },
    ];
    const { result } = renderHook(() => useSettingsHooksPage());
    expect(result.current.hooksCounts).toEqual({ enabled: 0, retired: 1, total: 1 });
    expect(result.current.catalogHooks).toHaveLength(1);
  });
});
