// The OS controller maps window routes to Browser modes and preserves the window's scope on actions.
import { render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import {
  BrowserApiError,
  pendingBrowserAnnotationsStore,
  type BrowserWindowAppProps,
} from "@/systems/browser";
import { matchBrowserInstance } from "../../../lib/app-catalog";
import { browserTabTarget, subscribeBrowserTabOpen } from "../../../lib/browser-open-target";
import { BrowserWindow } from "../browser-window";

const harness = vi.hoisted(() => ({
  pathname: "/browser",
  open: vi.fn(),
  close: vi.fn(),
  focus: vi.fn(),
  jump: vi.fn(),
  app: vi.fn<(props: BrowserWindowAppProps) => null>(() => null),
  tab: { data: undefined as { tab_id: string } | undefined, error: null as Error | null },
}));

vi.mock("@/systems/browser", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/browser")>()),
  BrowserWindowApp: (props: BrowserWindowAppProps) => harness.app(props),
  useBrowserTab: () => harness.tab,
}));
vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/workspace")>()),
  useWindowDataWorkspace: () => ({ kind: "project", workspaceId: "ws_a" }),
  useWindowBindingSearch: () => ({ workspace: "ws_a" }),
  useActiveWorkspace: () => ({ focus: { kind: "user" }, pending: false }),
}));
vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session")>()),
  useSessionCatalog: () => ({
    sessions: [
      { id: "s1", state: "active", name: "Build", agent_name: "builder" },
      { id: "s2", state: "stopped", name: "Review", agent_name: "reviewer" },
      { id: "s3", state: "stopped", name: "Closed", agent_name: "builder" },
    ],
  }),
}));
vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useProfileReadScope: () => ({ destination: "work", aggregate: false }),
}));
vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    coordinator: { userOpen: harness.open, userClose: harness.close, userFocus: harness.focus },
  }),
}));
vi.mock("../../../hooks/use-attention-jump", () => ({ useAttentionJump: () => harness.jump }));
vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (select: (state: unknown) => unknown) =>
    select({
      windows: {
        browser: {
          id: "browser",
          app: "browser",
          route: { pathname: harness.pathname, search: { computer: "remote-a" } },
        },
        local: { app: "session", route: { pathname: "/agents/builder/sessions/s1", search: {} } },
        review: {
          app: "session",
          route: { pathname: "/agents/reviewer/sessions/s2", search: { computer: "remote-a" } },
        },
      },
      client: { focusOrder: ["browser", "local", "review"] },
    }),
}));

const scope = { profile: "work", workspaceId: "ws_a", computerId: "remote-a" };

function mount(pathname: string) {
  harness.pathname = pathname;
  render(<BrowserWindow windowId="browser" />);
  return harness.app.mock.calls.at(-1)![0];
}

afterEach(() => {
  pendingBrowserAnnotationsStore.clear("s2", scope);
  harness.tab = { data: undefined, error: null };
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("Browser window", () => {
  it.each([
    ["/browser", "start", undefined],
    ["/browser/journal", "journal", undefined],
    ["/browser/brw_123abc", "tab", "brw_123abc"],
  ] as const)("Should render %s in %s mode", (path, mode, tabId) => {
    const props = mount(path);
    expect(props.mode).toBe(mode);
    expect(props.tabId).toBe(tabId);
    expect(matchBrowserInstance(path)).toBe(tabId ?? null);
    expect(props).toMatchObject(scope);
  });

  it.each(["brw_", "brw_A", "brw_1/child", "brw_a?b", "brw_a-b", "%62rw_a", "journal"])(
    "Should reject %s as a tab route and a desktop tab request",
    value => {
      expect(matchBrowserInstance("/browser/" + value)).toBeNull();
      expect(browserTabTarget(value)).toBeNull();
    }
  );

  it.each(["compozyDesktop", "compozyShell"])(
    "Should route valid open_tab messages from %s and unsubscribe",
    bridge => {
      const unsubscribe = vi.fn();
      const on = vi.fn((_event: string, receive: (data: Record<string, unknown>) => void) => {
        receive({ tab_id: "journal" });
        receive({ tab_id: "brw_1", workspace_id: "ws_b" });
        return unsubscribe;
      });
      vi.stubGlobal(bridge, { browser: { on } });
      const stop = subscribeBrowserTabOpen(harness.open);
      expect(on).toHaveBeenCalledExactlyOnceWith("open_tab", expect.any(Function));
      expect(harness.open).toHaveBeenCalledExactlyOnceWith({
        app: "browser",
        instanceKey: "brw_1",
        route: { pathname: "/browser/brw_1", search: { workspace: "ws_b" } },
      });
      stop?.();
      expect(unsubscribe).toHaveBeenCalledOnce();
    }
  );

  it("Should reveal the original window for a PDF without opening a second tab", async () => {
    const props = mount("/browser/brw_1");
    await props.onReveal?.();
    expect(harness.focus).toHaveBeenCalledExactlyOnceWith("browser");
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("focuses the existing Journal in the same workspace and computer", () => {
    const props = mount("/browser/journal");
    props.onOpenJournal();
    expect(harness.focus).toHaveBeenCalledExactlyOnceWith("browser");
    expect(harness.open).not.toHaveBeenCalled();
  });

  it("Should keep the workspace and computer on linked windows", () => {
    const props = mount("/browser/brw_1");
    const search = { workspace: "ws_a", computer: "remote-a" };
    props.onOpenTab("brw_2");
    props.onOpenJournal();
    props.onOpenStart?.();
    props.onOpenSettings();
    props.onOpenVault();
    expect(harness.open.mock.calls.map(([target]) => target)).toEqual([
      { app: "browser", instanceKey: "brw_2", route: { pathname: "/browser/brw_2", search } },
      {
        app: "browser",
        instanceKey: "remote-a:ws_a:journal",
        route: { pathname: "/browser/journal", search },
      },
      {
        app: "browser",
        instanceKey: "remote-a:ws_a:start",
        route: { pathname: "/browser", search },
      },
      { app: "settings", route: { pathname: "/settings/browser", search } },
      { app: "vault", route: { pathname: "/vault", search: { ...search, namespace: "browser" } } },
    ]);
  });

  it("Should queue the annotation for the most recent matching session before activation", async () => {
    const props = mount("/browser/brw_1");
    expect(props.sessions).toEqual([
      { id: "s1", title: "Build" },
      { id: "s2", title: "Review" },
    ]);
    expect(props.targetSessionId).toBe("s2");
    const item = {
      ...scope,
      targetSessionId: "s2",
      annotation: {
        id: "a1",
        tab_id: "brw_1",
        kind: "region",
        comment: "Check this",
        target_summary: "Title",
        page_title: "Home",
        page_url: "https://example.org",
      },
    };
    harness.jump.mockImplementationOnce(() => {
      expect(pendingBrowserAnnotationsStore.get("s2", scope)).toEqual([item]);
    });
    await props.onSendAnnotation?.(item);
    expect(harness.jump).toHaveBeenCalledExactlyOnceWith({
      workspaceId: "ws_a",
      computerId: "remote-a",
      agentName: "reviewer",
      sessionId: "s2",
    });
    expect(pendingBrowserAnnotationsStore.get("s2", { ...scope, profile: "other" })).toEqual([]);
  });

  it("Should keep the window available for recovery after a missing-tab response", () => {
    harness.tab.error = new BrowserApiError("Tab unavailable", 404, "browser_tab_not_found");
    mount("/browser/brw_1");
    harness.tab.data = { tab_id: "brw_1" };
    mount("/browser");
    mount("/browser/journal");
    expect(harness.close).not.toHaveBeenCalled();
    mount("/browser/brw_1");
    expect(harness.close).not.toHaveBeenCalled();
  });
});
