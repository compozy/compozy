// Suite: Loops window lazy sub-route Suspense topbar guard
// Invariant: navigating to a lazy Loop sub-route clears the previous route's topbar-back action
// synchronously while the destination suspends, so a stale back handler from the previous route
// can never stay clickable during Suspense. Strip-backed fallbacks (runs/catalog) keep their
// toolbar skeleton while clearing prior drill-in controls.
// Boundary IN: LoopsWindow Suspense boundary and fallback topbar slot publication inside OsWindowSurface.
// Boundary OUT: Individual Loop location implementations and query states, owned by their own suites.

import { use } from "react";
import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { useTopbarSlot } from "@compozy/ui";

import { OsWindowSurface } from "../../../components/os-window-surface";
import type { OsWindowRoute } from "../../../lib/os-types";

const WINDOW_ID = "win-loops";

const state = vi.hoisted(() => ({
  route: { pathname: "/loops/tab-local-nav-loop", search: {} } as OsWindowRoute,
  detailBack: vi.fn(),
  openLoops: vi.fn(),
  runFormBack: vi.fn(),
  runFormPromise: null as Promise<void> | null,
  runsPromise: null as Promise<void> | null,
}));

vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (
    selector: (snapshot: { windows: Record<string, { route: OsWindowRoute }> }) => unknown
  ) => selector({ windows: { [WINDOW_ID]: { route: state.route } } }),
}));

vi.mock("../loop-detail-location", () => ({
  LoopDetailLocation: ({ name }: { name: string }) => {
    useTopbarSlot({
      onBack: state.detailBack,
      crumbs: [{ id: "loops", label: "Loops", onSelect: state.detailBack }],
      crumb: name,
    });
    return <div data-testid="mock-loop-detail">{name}</div>;
  },
}));

vi.mock("../loop-run-form-location", () => ({
  LoopRunFormLocation: ({ name }: { name: string }) => {
    if (state.runFormPromise) use(state.runFormPromise);
    useTopbarSlot({
      onBack: state.runFormBack,
      crumbs: [
        { id: "loops", label: "Loops", onSelect: state.openLoops },
        { id: "loop", label: name, onSelect: state.runFormBack },
      ],
      crumb: "Run",
    });
    return <div data-testid="mock-loop-run-form">{name}</div>;
  },
}));

vi.mock("../loop-runs-location", () => ({
  LoopRunsLocation: () => {
    if (state.runsPromise) use(state.runsPromise);
    useTopbarSlot({ crumb: "Runs" });
    return <div data-testid="mock-loop-runs" />;
  },
}));

const { LoopsWindow } = await import("../loops-window");

function deferred() {
  let resolve!: () => void;
  const promise = new Promise<void>(next => {
    resolve = next;
  });
  return { promise, resolve };
}

describe("LoopsWindow", () => {
  beforeEach(() => {
    state.route = { pathname: "/loops/tab-local-nav-loop", search: {} };
    state.detailBack.mockReset();
    state.openLoops.mockReset();
    state.runFormBack.mockReset();
    state.runFormPromise = null;
    state.runsPromise = null;
  });

  afterEach(() => {
    cleanup();
  });

  it("Should clear the previous route's topbar-back while a lazy destination route is suspended", async () => {
    const gate = deferred();
    const { container, rerender } = render(
      <OsWindowSurface title="Loops">
        <LoopsWindow windowId={WINDOW_ID} />
      </OsWindowSurface>
    );

    expect(await screen.findByTestId("mock-loop-detail")).toHaveTextContent("tab-local-nav-loop");
    const detailBackButton = container.querySelector('[data-slot="topbar-back"]');
    expect(detailBackButton).not.toBeNull();
    fireEvent.click(detailBackButton!);
    expect(state.detailBack).toHaveBeenCalledTimes(1);

    state.runFormPromise = gate.promise;
    state.route = { pathname: "/loops/tab-local-nav-loop/run", search: {} };
    rerender(
      <OsWindowSurface title="Loops">
        <LoopsWindow windowId={WINDOW_ID} />
      </OsWindowSurface>
    );

    expect(await screen.findByTestId("loop-run-form-loading")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="topbar-back"]')).toBeNull();

    // Even after lazy module resolution settles, the suspended destination still must not expose
    // the previous route's back button.
    await act(async () => {
      await Promise.resolve();
    });
    expect(screen.getByTestId("loop-run-form-loading")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="topbar-back"]')).toBeNull();

    await act(async () => {
      state.runFormPromise = null;
      gate.resolve();
      await gate.promise;
    });

    expect(await screen.findByTestId("mock-loop-run-form")).toHaveTextContent("tab-local-nav-loop");
    const runFormBackButton = container.querySelector('[data-slot="topbar-back"]');
    expect(runFormBackButton).not.toBeNull();
    fireEvent.click(runFormBackButton!);
    expect(state.runFormBack).toHaveBeenCalledTimes(1);
    expect(state.detailBack).toHaveBeenCalledTimes(1);
  });

  it("Should preserve the toolbar skeleton while clearing stale drill-in controls on runs fallback", async () => {
    const gate = deferred();
    const { container, rerender } = render(
      <OsWindowSurface title="Loops">
        <LoopsWindow windowId={WINDOW_ID} />
      </OsWindowSurface>
    );

    expect(await screen.findByTestId("mock-loop-detail")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="topbar-back"]')).not.toBeNull();

    state.runsPromise = gate.promise;
    state.route = { pathname: "/loop-runs", search: {} };
    rerender(
      <OsWindowSurface title="Loops">
        <LoopsWindow windowId={WINDOW_ID} />
      </OsWindowSurface>
    );

    expect(await screen.findByRole("status")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="topbar-back"]')).toBeNull();
    expect(
      container.querySelector('[data-slot="os-window-toolbar"] [data-slot="toolbar-skeleton"]')
    ).not.toBeNull();

    await act(async () => {
      state.runsPromise = null;
      gate.resolve();
      await gate.promise;
    });

    expect(await screen.findByTestId("mock-loop-runs")).toBeInTheDocument();
  });
});
