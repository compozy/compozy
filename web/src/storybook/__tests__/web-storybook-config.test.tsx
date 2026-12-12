import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { afterEach, describe, expect, it, vi } from "vitest";

import { HelpTip } from "@compozy/ui";

const workerStart = vi.fn(async () => {});
const setupWorker = vi.fn(() => ({ start: workerStart, use: vi.fn(), resetHandlers: vi.fn() }));
const mswLoader = vi.fn(() => async () => ({}));

vi.mock("msw/browser", () => ({ setupWorker }));
vi.mock("msw-storybook-addon/csf3", () => ({ mswLoader }));

const webPreviewModule = await import("../../../.storybook/preview");
const {
  createStorybookQueryClient,
  createStorybookRouter,
  isBypassableStorybookRequest,
  isStorybookLocalApiRequest,
  queryClientDecorator,
  routerDecorator,
  storybookAppStateLoader,
  storybookDecorators,
  storybookUnhandledRequest,
  storybookSystemHandlers,
} = webPreviewModule;
const { StorybookWorkspaceSetup } = await import("../route-story");
const { activeWorkspaceStore, setActiveWorkspaceId } =
  await import("@/systems/workspace/hooks/use-active-workspace-store");

afterEach(() => {
  cleanup();
  document.documentElement.className = "";
  setActiveWorkspaceId(null);
});

function QueryClientProbe() {
  const queryClient = useQueryClient();
  const queryOptions = queryClient.getDefaultOptions().queries;

  return createElement(
    "output",
    { "data-testid": "query-client-defaults" },
    `${String(queryOptions?.retry)}|${String(queryOptions?.staleTime)}`
  );
}

describe("web Storybook config", () => {
  it("registers MSW and exposes router decorators with system handlers", async () => {
    vi.resetModules();
    const preview = await import("../../../.storybook/preview");
    expect(mswLoader).toHaveBeenCalledWith(preview.createStorybookMswWorker);

    await preview.createStorybookMswWorker();

    expect(workerStart).toHaveBeenCalledWith({ onUnhandledFrame: preview.storybookUnhandledFrame });
    expect(storybookSystemHandlers.length).toBeGreaterThan(0);
    expect(storybookDecorators).toContain(routerDecorator);
    expect(storybookDecorators).not.toContain(queryClientDecorator);
  });

  it("fails local unhandled API requests while bypassing assets and third-party calls", () => {
    const print = {
      error: vi.fn(),
      warn: vi.fn(),
    };
    const localApiUrl = new URL(`${location.origin}/api/storybook-unhandled-request`);
    const storybookConsolePipeUrl = new URL(`${location.origin}/__tsd/console-pipe`);
    const storyAssetUrl = new URL(`${location.origin}/src/main.tsx`);
    const thirdPartyUrl = new URL("https://cdn.example.com/library.js");
    const localUnknownUrl = new URL(`${location.origin}/unexpected-route`);

    expect(isStorybookLocalApiRequest(localApiUrl)).toBe(true);
    expect(isBypassableStorybookRequest(storybookConsolePipeUrl)).toBe(true);
    expect(isBypassableStorybookRequest(storyAssetUrl)).toBe(true);
    expect(isBypassableStorybookRequest(thirdPartyUrl)).toBe(true);

    storybookUnhandledRequest(new Request(localApiUrl.href), print);
    storybookUnhandledRequest(new Request(storybookConsolePipeUrl.href), print);
    storybookUnhandledRequest(new Request(storyAssetUrl.href), print);
    storybookUnhandledRequest(new Request(thirdPartyUrl.href), print);
    storybookUnhandledRequest(new Request(localUnknownUrl.href), print);

    expect(print.error).toHaveBeenCalledTimes(1);
    expect(print.warn).toHaveBeenCalledTimes(1);
  });

  it("creates story-scoped query clients with retry disabled and infinite stale time", () => {
    const queryClient = createStorybookQueryClient();
    const queryOptions = queryClient.getDefaultOptions().queries;

    expect(queryOptions?.retry).toBe(false);
    expect(queryOptions?.staleTime).toBe(Number.POSITIVE_INFINITY);
  });

  it("wraps stories in a QueryClientProvider with the expected defaults", () => {
    render(queryClientDecorator(() => createElement(QueryClientProbe)));

    expect(screen.getByTestId("query-client-defaults")).toHaveTextContent("false|Infinity");
  });

  it("creates a memory router stub rooted at slash for story decorators", async () => {
    const router = createStorybookRouter();

    await router.load();

    expect(router.state.location.pathname).toBe("/");
    expect(storybookDecorators).toContain(routerDecorator);
  });

  it("includes placeholder routes for linked app surfaces used by stories", async () => {
    const router = createStorybookRouter();

    await router.navigate({ to: "/session/$id", params: { id: "sess-storybook" } });
    expect(router.state.location.pathname).toBe("/session/sess-storybook");

    await router.navigate({ to: "/automations" });
    expect(router.state.location.pathname).toBe("/automations");

    await router.navigate({ to: "/automations/jobs/$jobId", params: { jobId: "morning-digest" } });
    expect(router.state.location.pathname).toBe("/automations/jobs/morning-digest");

    await router.navigate({ to: "/loops" });
    expect(router.state.location.pathname).toBe("/loops");

    await router.navigate({ to: "/loop-runs/$runId", params: { runId: "looprun_001" } });
    expect(router.state.location.pathname).toBe("/loop-runs/looprun_001");
  });

  it("creates an app router rooted in the real route tree for nested settings stories", async () => {
    const router = createStorybookRouter(
      undefined,
      {
        kind: "app",
        initialEntries: ["/settings/providers"],
      },
      createStorybookQueryClient()
    );

    await router.load();

    expect(router.state.location.pathname).toBe("/settings/providers");
  });

  it("Should reset app state before rendering an app-route story", async () => {
    setActiveWorkspaceId("workspace:stale");
    storybookAppStateLoader({
      parameters: { router: { kind: "app", initialEntries: ["/sessions"] } },
    });

    expect(activeWorkspaceStore.getSnapshot().context.selectedWorkspaceId).toBeNull();

    render(createElement(StorybookWorkspaceSetup));
    await waitFor(() => {
      expect(activeWorkspaceStore.getSnapshot().context.selectedWorkspaceId).toBeTruthy();
    });
  });

  it("Should animate help inside the routed content to full opacity", async () => {
    const user = userEvent.setup();
    render(routerDecorator(() => <HelpTip label="About refresh">Refresh on demand.</HelpTip>));

    await user.click(await screen.findByRole("button", { name: "About refresh" }));
    const hint = await screen.findByText("Refresh on demand.");
    await waitFor(() => expect(hint).toHaveStyle({ opacity: "1" }));
  });

  it("renders stories through the router decorator stub with a query client available", async () => {
    render(
      routerDecorator(() =>
        createElement(
          "div",
          null,
          createElement("div", { "data-testid": "router-story" }, "Story"),
          createElement(QueryClientProbe)
        )
      )
    );

    expect(await screen.findByTestId("router-story")).toHaveTextContent("Story");
    expect(await screen.findByTestId("query-client-defaults")).toHaveTextContent("false|Infinity");
  });
});
