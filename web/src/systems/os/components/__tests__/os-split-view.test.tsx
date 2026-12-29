// Suite: OS split view
// Invariant: a tab's split tree lays out its members by the snapshot's weights with read-only
// separators, and a collapsed split keeps every member mounted while its switcher names them and
// asks the shell to show the picked one. Configured gaps lay out exactly as the projection allots
// them — outer gaps pad the content and each seam spans the inner gap — so drop zones and seams
// drawn from the projection sit on the panes; a seam keeps a box to grab even at a zero gap. A
// caller composing the seam (the Settings layout editor) can name it and overlay its own readout, but the shell's gap and limit label still win.
// Owning layer: OsSplitView rendering a TabProjection's collapsed set. Projection math: lib/tab-projection.
// The head's edge follows the window's own scroller, never a box inside the scrolled content.
// Boundary OUT: window panes (renderWindow) and focus commands (onShowMember).
import { fireEvent, render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { LocaleProvider } from "@compozy/i18n/react";
import { UIProvider } from "@compozy/ui";

import type { OsWindow } from "../../lib/os-types";
import type { ProjectionGaps } from "../../lib/tab-projection-types";
import type { CollapsedSplit, LayoutNode } from "../../lib/window-manager-types";
import { OsSplitSeam, OsSplitView } from "../os-split-view";
import { OsWindowSurface } from "../os-window-surface";

function win(id: string, app: OsWindow["app"]): OsWindow {
  return {
    id,
    app,
    instanceKey: null,
    route: { pathname: `/${app}`, search: {} },
    navStack: [],
    desktopId: "desktop:main",
    tabId: "tab:main",
    nodeId: `leaf:${id}`,
    pinned: false,
    inSplit: true,
    tabActive: true,
    shown: true,
  };
}

const WINDOWS: Record<string, OsWindow> = {
  "w-dashboard": win("w-dashboard", "dashboard"),
  "w-agents": win("w-agents", "agents"),
  "w-loops": win("w-loops", "loops"),
};

const ROOT: LayoutNode = {
  id: "split:root",
  kind: "split",
  axis: "horizontal",
  weights: [0.6, 0.4],
  children: [
    { id: "leaf:w-dashboard", kind: "leaf", windowId: "w-dashboard" },
    {
      id: "split:right",
      kind: "split",
      axis: "vertical",
      weights: [0.5, 0.5],
      children: [
        { id: "leaf:w-agents", kind: "leaf", windowId: "w-agents" },
        { id: "leaf:w-loops", kind: "leaf", windowId: "w-loops" },
      ],
    },
  ],
};

function renderSplit(collapsed: CollapsedSplit[] = [], gaps?: ProjectionGaps) {
  const onShowMember = vi.fn();
  const { container } = render(
    <OsSplitView
      collapsed={collapsed}
      gaps={gaps}
      onShowMember={onShowMember}
      renderWindow={windowId => <div data-testid={`pane-${windowId}`} />}
      root={ROOT}
      sessionOf={() => undefined}
      windows={WINDOWS}
    />
  );
  return { container, onShowMember };
}

/** The layout space a seam takes along its split's axis: its box plus its (negative) margins. */
function layoutSpan(seam: HTMLElement, axis: "horizontal" | "vertical"): number {
  const { style } = seam;
  return axis === "horizontal"
    ? parseFloat(style.width) + parseFloat(style.marginLeft) + parseFloat(style.marginRight)
    : parseFloat(style.height) + parseFloat(style.marginTop) + parseFloat(style.marginBottom);
}

describe("OsSplitView", () => {
  it("Should lay out members by the split's weights with read-only separators", () => {
    const { container } = renderSplit();

    const root = container.querySelector('[data-split-id="split:root"]')!;
    const members = Array.from(root.children).filter(
      child => child.getAttribute("data-slot") === "os-split-member"
    ) as HTMLElement[];
    expect(members.map(member => member.style.flex)).toEqual(["0.6 1 0px", "0.4 1 0px"]);

    const separators = screen.getAllByRole("separator");
    expect(separators.map(seam => seam.getAttribute("aria-orientation"))).toEqual([
      "vertical",
      "horizontal",
    ]);
    for (const seam of separators) expect(seam).not.toHaveAttribute("tabindex");
    expect(screen.queryByRole("group", { name: "Windows in this split" })).toBeNull();
  });

  it("Should keep a collapsed split's members mounted and show the picked one through the shell", () => {
    const { container, onShowMember } = renderSplit([
      {
        splitId: "split:right",
        windowIds: ["w-agents", "w-loops"],
        shownWindowId: "w-agents",
        rect: { x: 0, y: 0, w: 300, h: 600 },
      },
    ]);

    expect(container.querySelector('[data-split-id="split:right"]')).toBeNull();
    expect(screen.getByTestId("pane-w-agents")).toBeInTheDocument();
    expect(screen.getByTestId("pane-w-loops")).toBeInTheDocument();

    const switcher = screen.getByRole("group", { name: "Windows in this split" });
    expect(within(switcher).getByRole("button", { name: "Agents" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    fireEvent.click(within(switcher).getByRole("button", { name: "Loops" }));

    expect(onShowMember).toHaveBeenCalledWith("w-loops");
  });

  it("Should pad the content by the outer gaps and space members by the inner gap", () => {
    const { container } = renderSplit([], { inner: 8, top: 4, right: 6, bottom: 4, left: 6.4 });

    const view = container.querySelector<HTMLElement>('[data-slot="os-split-view"]')!;
    expect([
      view.style.paddingTop,
      view.style.paddingRight,
      view.style.paddingBottom,
      view.style.paddingLeft,
    ]).toEqual(["4px", "6px", "4px", "6px"]);
    const [vertical, horizontal] = screen.getAllByRole("separator");
    expect(layoutSpan(vertical!, "horizontal")).toBe(8);
    expect(layoutSpan(horizontal!, "vertical")).toBe(8);
  });

  it("Should take no layout space for a seam without an inner gap yet keep a box to grab", () => {
    renderSplit();
    const [vertical, horizontal] = screen.getAllByRole("separator");
    expect(layoutSpan(vertical!, "horizontal")).toBe(0);
    expect(parseFloat(vertical!.style.width)).toBeGreaterThan(0);
    expect(layoutSpan(horizontal!, "vertical")).toBe(0);
    expect(parseFloat(horizontal!.style.height)).toBeGreaterThan(0);
  });

  it("Should keep the shell's gap and limit label over a composing caller's props", () => {
    const { rerender } = render(
      <OsSplitSeam
        aria-valuetext="1/2 and 1/2"
        axis="horizontal"
        data-testid="editor-seam"
        gap={8}
        style={{ width: 99 }}
        valueNow={50}
        onPointerDown={vi.fn()}
      >
        <span>readout</span>
      </OsSplitSeam>
    );

    const seam = screen.getByTestId("editor-seam");
    expect(seam).toHaveAttribute("role", "separator");
    expect(seam).toHaveAttribute("aria-valuetext", "1/2 and 1/2");
    expect(seam).toHaveAttribute("aria-valuenow", "50");
    expect(layoutSpan(seam, "horizontal")).toBe(8);
    expect(within(seam).getByText("readout")).toBeInTheDocument();

    rerender(
      <OsSplitSeam
        axis="horizontal"
        data-testid="editor-seam"
        state="limit"
        onPointerDown={vi.fn()}
      >
        <span>readout</span>
      </OsSplitSeam>
    );

    expect(within(screen.getByTestId("editor-seam")).getByText("Minimum size")).toBeInTheDocument();
    expect(screen.queryByText("readout")).not.toBeInTheDocument();
  });

  it("Should render strictly Move to new tab and Close window controls in a split window head [US-018]", () => {
    const { container } = render(
      <UIProvider reducedMotion="never" skipAnimations>
        <OsWindowSurface title="Loops" onUnsplit={vi.fn()} onClose={vi.fn()}>
          <div>body</div>
        </OsWindowSurface>
      </UIProvider>
    );

    const labels = Array.from(container.querySelectorAll('[data-slot="os-window-control"]')).map(
      node => node.getAttribute("aria-label")
    );
    expect(labels).toEqual(["Move to new tab", "Close window"]);
  });

  it("Should keep Hide terminal separate from Close window across a language change", () => {
    const hide = vi.fn();
    const close = vi.fn();
    const head = (locale: "en" | "pt-BR") => (
      <LocaleProvider locale={locale}>
        <UIProvider reducedMotion="never" skipAnimations>
          <OsWindowSurface title="Terminal" onHideTerminal={hide} onClose={close} />
        </UIProvider>
      </LocaleProvider>
    );
    const { rerender } = render(head("en"));
    const button = screen.getByRole("button", { name: "Hide terminal" });
    fireEvent.click(button);
    expect(hide).toHaveBeenCalledTimes(1);
    expect(close).not.toHaveBeenCalled();

    rerender(head("pt-BR"));
    expect(button).toHaveAccessibleName("Ocultar terminal");
    fireEvent.click(button);
    expect(hide).toHaveBeenCalledTimes(2);
    expect(close).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Fechar janela" }));
    expect(close).toHaveBeenCalledTimes(1);
    expect(hide).toHaveBeenCalledTimes(2);
  });

  it("Should take the head's edge from the window's scroller, not from a box inside it", () => {
    const { container } = render(
      <UIProvider reducedMotion="never" skipAnimations>
        <OsWindowSurface title="Session">
          <div data-testid="strip" style={{ overflowX: "auto" }} />
          <div data-testid="transcript" style={{ overflowY: "auto" }}>
            <pre data-testid="output" style={{ overflowY: "auto" }} />
          </div>
        </OsWindowSurface>
      </UIProvider>
    );
    const transcript = screen.getByTestId("transcript");
    const output = screen.getByTestId("output");
    for (const scroller of [transcript, output]) {
      Object.defineProperty(scroller, "scrollHeight", { configurable: true, value: 2_000 });
      Object.defineProperty(scroller, "clientHeight", { configurable: true, value: 400 });
    }
    const scrollTo = (scroller: HTMLElement, top: number) => {
      scroller.scrollTop = top;
      fireEvent.scroll(scroller);
    };
    const scrolledHead = () => container.querySelector("[data-scrolled]");

    // A tool output scrolls while the transcript rests at its top.
    scrollTo(output, 300);
    expect(scrolledHead()).toBeNull();

    scrollTo(transcript, 600);
    expect(scrolledHead()).not.toBeNull();

    // The output returns to its top and a strip scrolls sideways: the transcript did not move.
    scrollTo(output, 0);
    fireEvent.scroll(screen.getByTestId("strip"));
    expect(scrolledHead()).not.toBeNull();

    scrollTo(transcript, 0);
    expect(scrolledHead()).toBeNull();
  });
});
