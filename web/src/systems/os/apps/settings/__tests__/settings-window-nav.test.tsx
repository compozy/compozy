// Suite: Settings window nav
// Invariant: a plain click on a section link is window navigation handed to the shell (the router
// ignores a navigation to the current location), while modified clicks keep native link behavior.
// The active window's search shortcut also works from desktop focus, without taking a keystroke
// owned by a field, dialog, modified chord or another handler. The section area shows the
// section's own skeleton while its code loads, and keeps the page on screen while the next
// section's code loads. A section that fails to render shows its own error inside the section
// area; the nav keeps working and another section still opens. A window still stored at the old
// `/settings/layouts?command=<id>` shows Shortcuts focused on that command and replaces its route.
// The nav, which scrolls, shows the open section when the window opens, when another section opens
// and when a new width turns the strip into a rail.
// Owner: Settings window navigation.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { OsShellContext } from "../../../contexts/os-shell-context";
import { RoutingCoordinator } from "../../../lib/routing-coordinator";
import { windowManagerKeys } from "../../../lib/window-manager-query";
import {
  parseWindowManagerClientView,
  parseWindowManagerSnapshot,
} from "../../../lib/window-manager-schemas";
import { parseSettingsWindowManagerSection } from "../../../lib/window-manager-settings-section";
import {
  windowManagerClientFixture,
  windowManagerStorySnapshot,
  windowManagerStoryWindowId,
} from "../../../mocks/fixtures";
import { WindowManagerRuntime } from "../../../runtime/window-manager-runtime";
import { settingsWindowManagerSectionFixture } from "@/systems/settings/mocks/window-manager-fixtures";
import { statusOptions } from "@/systems/status/lib/query-options";
import { statusFixture } from "@/systems/status/mocks/fixtures";
import { SettingsWindow } from "../settings-window";
import { SettingsWindowNav } from "../settings-window-nav";

// The section's render-time failure is the only behavior under test: MCP rows read
// `env_keys` as an array, and a null from the daemon threw while rendering (v0.7.1).
vi.mock("@/routes/_app/settings/-mcp-settings-page", () => ({
  MCPSettingsPage: () => {
    const server = { env_keys: null as unknown as string[] };
    return <span>{[...server.env_keys].join(",")}</span>;
  },
}));

// Records the command the section receives, so the window's routing is what is under test.
vi.mock("@/routes/_app/settings/-shortcuts-settings-page", () => ({
  ShortcutsSettingsPage: ({ focusCommandId }: { focusCommandId?: string }) => (
    <span data-testid="shortcuts-focus">{focusCommandId ?? "none"}</span>
  ),
}));

// Records the initial owner query params forwarded to Settings → Labels.
vi.mock("@/routes/_app/settings/-labels-settings-page", () => ({
  LabelsSettingsPage: ({
    labelOwner,
  }: {
    labelOwner?: { computerId?: string; profile?: string };
  }) => (
    <span data-testid="labels-owner">
      {`${labelOwner?.computerId ?? "local"}:${labelOwner?.profile ?? "default"}`}
    </span>
  ),
}));

const cleanups: Array<() => void> = [];

afterEach(() => {
  for (const cleanup of cleanups.splice(0)) cleanup();
});

async function renderSettingsWindow(
  path = "/settings/appearance",
  beforeRender?: (manager: WindowManagerRuntime) => void
) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const snapshot = parseWindowManagerSnapshot(windowManagerStorySnapshot(path));
  const client = parseWindowManagerClientView(
    windowManagerClientFixture("client:settings-search", snapshot.workspaceId)
  );
  const snapshotKey = windowManagerKeys.snapshot(snapshot.workspaceId, "default");
  queryClient.setQueryData(snapshotKey, snapshot);
  queryClient.setQueryData(
    windowManagerKeys.config(snapshot.workspaceId, client.clientId),
    parseSettingsWindowManagerSection(settingsWindowManagerSectionFixture)
  );
  queryClient.setQueryData(statusOptions().queryKey, statusFixture);
  const manager = new WindowManagerRuntime(queryClient);
  manager.bind({
    workspaceId: snapshot.workspaceId,
    profileId: "default",
    clientId: client.clientId,
  });
  manager.start();
  manager.setClient(client);
  beforeRender?.(manager);
  cleanups.push(() => {
    manager.destroy();
    queryClient.clear();
  });
  const shell = {
    projection: manager.projectionAtom,
    manager,
    coordinator: new RoutingCoordinator(manager, { navigate: () => {}, replace: () => {} }),
  };
  const rootRoute = createRootRoute({
    component: () => (
      <QueryClientProvider client={queryClient}>
        <OsShellContext value={shell}>
          <div data-testid="desktop" tabIndex={-1}>
            <SettingsWindow windowId={windowManagerStoryWindowId} />
            <div role="dialog" aria-label="Another action">
              <button type="button">Dialog action</button>
            </div>
            <button type="button" onKeyDown={event => event.preventDefault()}>
              Handles its own keys
            </button>
          </div>
        </OsShellContext>
      </QueryClientProvider>
    ),
  });
  const router = createRouter({
    routeTree: rootRoute,
    history: createMemoryHistory({ initialEntries: [path] }),
  });
  render(<RouterProvider router={router} />);
  const search = await screen.findByRole("searchbox", { name: "Search settings" });
  return {
    search,
    desktop: screen.getByTestId("desktop"),
    manager,
    client,
    queryClient,
    snapshotKey,
    snapshot,
  };
}

async function renderLoadedSettingsWindow() {
  const view = await renderSettingsWindow();
  await screen.findByRole("radiogroup", { name: "Wallpaper" });
  return view;
}

async function renderNav(initialPath: string, activeSlug = "general") {
  const onNavigate = vi.fn();
  const rootRoute = createRootRoute({
    component: () => (
      <SettingsWindowNav activeSlug={activeSlug} connection="connected" onNavigate={onNavigate} />
    ),
  });
  const router = createRouter({
    routeTree: rootRoute,
    history: createMemoryHistory({ initialEntries: [initialPath] }),
  });
  render(<RouterProvider router={router} />);
  await screen.findByRole("link", { name: "Profiles" });
  return { onNavigate, router };
}

describe("SettingsWindowNav", () => {
  it("Should preserve the search field and match both languages during a locale change", async () => {
    const preference = getLocalePreference();
    const user = userEvent.setup();
    try {
      setLocalePreference("en");
      const { onNavigate } = await renderNav("/settings/general");
      const search = screen.getByRole("searchbox", { name: "Search settings" });
      await user.type(search, "Profiles");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("searchbox", { name: "Buscar nas configurações" })).toBe(search);
      expect(search).toHaveFocus();
      expect(search).toHaveValue("Profiles");
      expect(screen.getByRole("link", { name: "Perfis" })).toBeInTheDocument();
      await user.clear(search);
      await user.type(search, "Perfis");
      await user.click(screen.getByRole("link", { name: "Perfis" }));
      expect(onNavigate).toHaveBeenCalledWith({ pathname: "/settings/profiles", search: {} });
    } finally {
      act(() => {
        setLocalePreference(preference);
      });
    }
  });

  it("Should find Browser by cookie import and route the window below Terminal", async () => {
    const user = userEvent.setup();
    const { onNavigate } = await renderNav("/settings/general");
    const links = screen.getAllByRole("link");
    expect(links[links.indexOf(screen.getByRole("link", { name: "Terminal" })) + 1]).toBe(
      screen.getByRole("link", { name: "Browser" })
    );
    await user.type(screen.getByRole("searchbox", { name: "Search settings" }), "cookies");
    await user.click(screen.getByRole("link", { name: "Browser" }));
    expect(onNavigate).toHaveBeenCalledWith({ pathname: "/settings/browser", search: {} });
  });

  it("Should hand a plain click to the shell even when the location already reads the section", async () => {
    const user = userEvent.setup();
    const { onNavigate, router } = await renderNav("/settings/profiles");

    await user.click(screen.getByRole("link", { name: "Profiles" }));

    expect(onNavigate).toHaveBeenCalledOnce();
    expect(onNavigate).toHaveBeenCalledWith({ pathname: "/settings/profiles", search: {} });
    expect(router.state.location.pathname).toBe("/settings/profiles");
  });

  it("Should leave a modified click to the native link", async () => {
    const user = userEvent.setup();
    const { onNavigate } = await renderNav("/settings/general");
    const nativeNavigation = vi.fn((event: MouseEvent) => {
      const prevented = event.defaultPrevented;
      // Observe the browser handoff after React, then stop the native I/O
      // boundary: jsdom cannot navigate another document.
      event.preventDefault();
      return prevented;
    });
    document.addEventListener("click", nativeNavigation, { once: true });

    try {
      await user.keyboard("{Meta>}");
      await user.click(screen.getByRole("link", { name: "Profiles" }));
      await user.keyboard("{/Meta}");
    } finally {
      document.removeEventListener("click", nativeNavigation);
    }

    expect(onNavigate).not.toHaveBeenCalled();
    expect(nativeNavigation).toHaveBeenCalledOnce();
    expect(nativeNavigation).toHaveReturnedWith(false);
    expect(screen.getByRole("link", { name: "Profiles" })).toHaveAttribute(
      "href",
      "/settings/profiles"
    );
  });
});

describe("Settings nav scroll position", () => {
  it("Should show the open section when the window opens and when another section opens", async () => {
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    cleanups.push(() => scroll.mockRestore());

    const { queryClient, snapshotKey } = await renderSettingsWindow("/settings/shortcuts");
    expect(scroll.mock.contexts).toContain(screen.getByTestId("settings-section-shortcuts"));
    await screen.findByTestId("shortcuts-focus");

    act(() => {
      queryClient.setQueryData(
        snapshotKey,
        parseWindowManagerSnapshot(windowManagerStorySnapshot("/settings/labels"))
      );
    });
    expect(scroll.mock.contexts).toContain(screen.getByTestId("settings-section-labels"));
    await screen.findByTestId("labels-owner");
  });

  it("Should show the open section again only when the strip turns into a rail", async () => {
    const callbacks = new Map<Element, ResizeObserverCallback>();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(private readonly callback: ResizeObserverCallback) {}
        observe(target: Element) {
          callbacks.set(target, this.callback);
        }
        unobserve() {}
        disconnect() {}
      }
    );
    cleanups.push(() => vi.unstubAllGlobals());
    await renderNav("/settings/profiles", "profiles");
    const nav = screen.getByTestId("settings-section-nav");
    const open = screen.getByTestId("settings-section-profiles");
    const scroll = vi.spyOn(open, "scrollIntoView");
    const resize = () => callbacks.get(nav)?.([], {} as ResizeObserver);

    resize();
    expect(scroll).not.toHaveBeenCalled();

    // jsdom applies no container query, so the nav starts as a row, which is the strip. In a browser
    // the query of the takeover width changes the direction.
    nav.style.flexDirection = "column";
    resize();
    resize();
    expect(scroll).toHaveBeenCalledOnce();
  });
});

describe("Settings window search shortcut", () => {
  it.each(["body", "desktop"])("Should focus search from %s focus", async target => {
    const user = userEvent.setup();
    const { search, desktop } = await renderLoadedSettingsWindow();
    if (target === "desktop") desktop.focus();
    else expect(document.body).toHaveFocus();

    await user.keyboard("/");

    expect(search).toHaveFocus();
    expect(search).toHaveValue("");
  });

  it("Should leave search typing, dialog actions and handled keys alone", async () => {
    const user = userEvent.setup();
    const { search } = await renderLoadedSettingsWindow();
    await user.type(search, "/");
    expect(search).toHaveFocus();
    expect(search).toHaveValue("/");

    for (const name of ["Dialog action", "Handles its own keys"]) {
      const button = screen.getByRole("button", { name });
      await user.click(button);
      await user.keyboard("/");
      expect(button).toHaveFocus();
    }
  });

  it("Should preserve modifier chords", async () => {
    await renderLoadedSettingsWindow();
    const control = screen.getByRole("radio", { name: "Flat" });
    control.focus();

    for (const modifier of ["metaKey", "ctrlKey", "altKey"]) {
      expect(fireEvent.keyDown(control, { key: "/", [modifier]: true })).toBe(true);
      expect(control).toHaveFocus();
    }
  });

  it("Should enable the shortcut only while its window is active", async () => {
    const user = userEvent.setup();
    const { desktop, search, manager, client } = await renderLoadedSettingsWindow();
    desktop.focus();
    act(() =>
      manager.setClient({
        ...client,
        focusedWindowId: null,
        presentationRevision: client.presentationRevision + 1,
      })
    );
    await user.keyboard("/");
    expect(desktop).toHaveFocus();

    act(() =>
      manager.setClient({ ...client, presentationRevision: client.presentationRevision + 2 })
    );
    await user.keyboard("/");
    expect(search).toHaveFocus();

    desktop.focus();
    act(() =>
      manager.setClient({
        ...client,
        activeDesktopId: "desktop:elsewhere",
        presentationRevision: client.presentationRevision + 3,
      })
    );
    await user.keyboard("/");
    expect(desktop).toHaveFocus();
  });
});

describe("Settings window section area", () => {
  beforeAll(async () => {
    // Warm module evaluation without rendering the lazy sections or preloading Hooks.
    await Promise.all([
      import("../appearance-settings-pane"),
      import("@/routes/_app/settings/-terminal-settings-page"),
      import("@/routes/_app/settings/-mcp-settings-page"),
    ]);
  }, 30_000);

  it("Should show the section's own skeleton, not a spinner, while its code loads", async () => {
    await renderSettingsWindow("/settings/hooks");

    const loading = screen.getByTestId("settings-page-hooks-loading");
    expect(loading).toHaveAttribute("role", "status");
    expect(loading).toHaveTextContent("Loading Hooks");
    expect(loading.querySelector('[data-slot="skeleton"]')).not.toBeNull();
  });

  it("Should keep the current page, not a loading frame, while the next section's code loads", async () => {
    const { queryClient, snapshotKey } = await renderLoadedSettingsWindow();
    const outlet = screen.getByTestId("settings-shell-outlet");
    const wallpaper = screen.getByRole("radiogroup", { name: "Wallpaper" });
    expect(outlet).not.toHaveAttribute("aria-busy");

    act(() => {
      queryClient.setQueryData(
        snapshotKey,
        parseWindowManagerSnapshot(windowManagerStorySnapshot("/settings/terminal"))
      );
    });

    // The nav follows the route at once; the page the user was on stays until the next is ready.
    expect(screen.getByTestId("settings-section-terminal")).toHaveAttribute("aria-current", "page");
    expect(outlet).toHaveAttribute("aria-busy", "true");
    expect(outlet).toContainElement(wallpaper);
    expect(outlet.querySelector('[data-slot="skeleton"]')).toBeNull();

    await act(async () => vi.dynamicImportSettled());
    expect(outlet).not.toContainElement(wallpaper);
    expect(outlet).not.toHaveAttribute("aria-busy");
  });

  it("Should contain a section render failure to the section and still open another section", async () => {
    const consoleError = vi.spyOn(console, "error").mockImplementation(() => undefined);
    cleanups.push(() => consoleError.mockRestore());
    const { queryClient, snapshotKey } = await renderSettingsWindow("/settings/mcp");
    const outlet = screen.getByTestId("settings-shell-outlet");

    const failure = await screen.findByRole("alert");
    expect(outlet).toContainElement(failure);
    expect(failure).toHaveTextContent("MCP servers couldn't open");
    expect(screen.getByTestId("settings-section-appearance")).toBeInTheDocument();

    act(() => {
      queryClient.setQueryData(
        snapshotKey,
        parseWindowManagerSnapshot(windowManagerStorySnapshot("/settings/appearance"))
      );
    });

    expect(await screen.findByRole("radiogroup", { name: "Wallpaper" })).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("Should show Shortcuts for an old Layouts command link and replace the window's route", async () => {
    const navigateWindow = vi.fn(() => ({ accepted: true, completion: Promise.resolve(true) }));
    await renderSettingsWindow("/settings/layouts?command=palette.open", manager => {
      manager.navigateWindow = navigateWindow;
    });

    expect(screen.getByTestId("settings-section-shortcuts")).toHaveAttribute(
      "aria-current",
      "page"
    );
    expect(await screen.findByTestId("shortcuts-focus")).toHaveTextContent("palette.open");
    expect(navigateWindow).toHaveBeenCalledWith(
      windowManagerStoryWindowId,
      { pathname: "/settings/shortcuts", search: { command: "palette.open" } },
      "replace"
    );
  });

  it("Should not retry a refused replacement when the old Layouts link comes back", async () => {
    const navigateWindow = vi.fn(() => ({ accepted: true, completion: Promise.resolve(false) }));
    const { queryClient, snapshotKey } = await renderSettingsWindow(
      "/settings/layouts?command=palette.open",
      manager => {
        manager.navigateWindow = navigateWindow;
      }
    );
    expect(navigateWindow).toHaveBeenCalledOnce();

    // The accepted replacement shows Shortcuts until the daemon refuses it and the old route returns.
    for (const route of [
      "/settings/shortcuts?command=palette.open",
      "/settings/layouts?command=palette.open",
    ]) {
      act(() => {
        queryClient.setQueryData(
          snapshotKey,
          parseWindowManagerSnapshot(windowManagerStorySnapshot(route))
        );
      });
    }
    await act(async () => vi.dynamicImportSettled());

    expect(navigateWindow).toHaveBeenCalledOnce();
    expect(screen.getByTestId("settings-section-shortcuts")).toHaveAttribute(
      "aria-current",
      "page"
    );
  });

  it("Should keep a plain Layouts route on Layouts", async () => {
    const navigateWindow = vi.fn(() => ({ accepted: true, completion: Promise.resolve(true) }));
    await renderSettingsWindow("/settings/layouts", manager => {
      manager.navigateWindow = navigateWindow;
    });

    expect(screen.getByTestId("settings-section-layouts")).toHaveAttribute("aria-current", "page");
    await act(async () => vi.dynamicImportSettled());
    expect(navigateWindow).not.toHaveBeenCalled();
  });

  it("Should open Settings -> Labels and forward computer and profile owner params", async () => {
    await renderSettingsWindow("/settings/labels?computer=remote-studio&profile=work");

    expect(screen.getByTestId("settings-section-labels")).toHaveAttribute("aria-current", "page");
    expect(await screen.findByTestId("labels-owner")).toHaveTextContent("remote-studio:work");
  });
});
