// Suite: desktop app activity strip
// Invariant: while an agent uses a desktop app, every screen names it and offers Stop. Stop takes the
// strip away at once, asks the daemon one time, and a failed Stop brings the strip back.
// Owner: the strip host that the app shell mounts above its windows.
import { Toaster, toast } from "@compozy/ui";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { storyAgentNames } from "@/storybook/fintech-scenario";
import { handlers as agentHandlers } from "@/systems/agent/mocks";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { createMswFetch } from "@/test/msw-fetch";

import { nativeAppKeys } from "../../lib/query-keys";
import { nativeAppActivityFixture, nativeAppStatusFixture } from "../../mocks";
import type { NativeAppActivity } from "../../types";
import { NativeAppActivityHost } from "../native-app-activity-strip";

const AGENT = storyAgentNames.cfo;

describe("NativeAppActivityHost", () => {
  let active: Record<string, NativeAppActivity | null>;
  let stopCode: number;
  let stops: number;
  let releaseStop: () => void;
  let queryClient: QueryClient;

  beforeEach(() => {
    active = { default: nativeAppActivityFixture };
    stopCode = 200;
    stops = 0;
    resetProfileViews();
    const held = new Promise<void>(resolve => {
      releaseStop = resolve;
    });
    const handlers = [
      http.get("*/api/native-apps/status", ({ request }) => {
        const profile = new URL(request.url).searchParams.get("profile") ?? "";
        return HttpResponse.json({
          status: { ...nativeAppStatusFixture, active: active[profile] ?? null },
        });
      }),
      http.post("*/api/native-apps/stop", async () => {
        stops += 1;
        await held;
        if (stopCode === 200) active = {};
        return HttpResponse.json(
          stopCode === 200 ? {} : { error: { code: "native_apps_unavailable" } },
          { status: stopCode }
        );
      }),
      ...profileHandlers,
      ...agentHandlers,
    ];
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const router = createRouter({
      routeTree: createRootRoute({
        component: () => (
          <>
            <NativeAppActivityHost />
            <Toaster />
          </>
        ),
      }),
      history: createMemoryHistory({ initialEntries: ["/"] }),
    });
    render(
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    );
  });

  afterEach(() => {
    act(() => {
      toast.dismiss();
    });
    resetProfileViews();
    vi.unstubAllGlobals();
  });

  /** The name of Stop holds the label of the agent, so the agent list is on the screen too. */
  const strip = async () => {
    await screen.findByRole("button", { name: `Stop ${AGENT}` });
    return screen.getByRole("group", { name: "An agent uses a desktop app" });
  };
  const reread = () =>
    act(() => queryClient.invalidateQueries({ queryKey: nativeAppKeys.statuses() }));

  it("Should name the agent and the app, and announce a short wait no second time", async () => {
    expect(await strip()).toHaveTextContent(`${AGENT} uses Numbers`);
    const announcement = screen.getByText(`${AGENT} uses Numbers`, { selector: '[role="status"]' });

    active = { default: { ...nativeAppActivityFixture, waiting: true } };
    await reread();

    await waitFor(async () =>
      expect(await strip()).toHaveTextContent(`${AGENT} waits while you use this computer`)
    );
    expect(announcement).toHaveTextContent(`${AGENT} uses Numbers`);

    active = {};
    await reread();
    await waitFor(() => expect(screen.queryByTestId("desktop-apps-strip")).toBeNull());
    expect(announcement).toBeEmptyDOMElement();
  });

  it("Should disappear at once after Stop and link the stopped session", async () => {
    fireEvent.click(within(await strip()).getByRole("button", { name: `Stop ${AGENT}` }));
    await waitFor(() => expect(screen.queryByTestId("desktop-apps-strip")).toBeNull());
    await waitFor(() => expect(stops).toBe(1));

    releaseStop();
    expect(
      await screen.findByText(`You stopped ${AGENT}, until your next message`)
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open session" })).toBeInTheDocument();
    expect(screen.queryByTestId("desktop-apps-strip")).toBeNull();
    expect(stops).toBe(1);
  });

  it("Should come back with the reason when Stop fails", async () => {
    stopCode = 503;
    releaseStop();
    fireEvent.click(within(await strip()).getByRole("button", { name: `Stop ${AGENT}` }));
    await waitFor(() => expect(stops).toBe(1));
    expect(await strip()).toBeInTheDocument();
    await waitFor(() => expect(document.querySelector("[data-sonner-toast]")).not.toBeNull());
  });

  it("Should show no activity of the last profile, and each profile in the aggregate", async () => {
    await strip();
    act(() => {
      setProfileView({ kind: "profile", profile: "marketing" });
    });
    await waitFor(() => expect(screen.queryByTestId("desktop-apps-strip")).toBeNull());
    act(() => {
      setProfileView({ kind: "aggregate" });
    });
    expect(await strip()).toHaveTextContent(`${AGENT} uses Numbers`);
  });
});
