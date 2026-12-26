import { act, fireEvent, render, screen } from "@testing-library/react";
import { Profiler } from "react";
import { describe, expect, it, vi } from "vitest";

import { LayoutDashboard, Play } from "../../../icons";
import { Topbar, TopbarSlotProvider } from "../topbar";
import { TopbarAction } from "../topbar-action";
import { useTopbarSlot, useTopbarSlotValue, type TopbarSlotValue } from "../hooks/use-topbar-slot";

function ProbeSlot({ slot, label }: { slot: TopbarSlotValue | null; label: string }) {
  useTopbarSlot(slot);
  return <span data-testid={`probe-${label}`} />;
}

function SlotInspector({ probeId }: { probeId: string }) {
  const slot = useTopbarSlotValue();
  return (
    <span data-testid={probeId}>
      actions:{slot?.actions ? "yes" : "no"} overflow:{slot?.overflow ? "yes" : "no"} crumb:
      {slot?.crumb ? "yes" : "no"} crumb-value:
      {typeof slot?.crumb === "string" ? slot.crumb : "no"} toolbar:
      {slot?.toolbar ? "yes" : "no"} status:
      {slot?.status ? "yes" : "no"} instance:{slot?.instanceKey}
    </span>
  );
}

describe("Topbar", () => {
  it("Should render left-aligned identity with the glyph well and title", () => {
    render(
      <TopbarSlotProvider>
        <Topbar
          controls={<span data-testid="window-controls">controls</span>}
          glyph={<LayoutDashboard data-testid="glyph" />}
          title="Tasks"
        />
      </TopbarSlotProvider>
    );
    expect(document.querySelector("[data-slot='topbar-controls']")).toContainElement(
      screen.getByTestId("window-controls")
    );
    expect(document.querySelector("[data-slot='topbar-glyph']")).toContainElement(
      screen.getByTestId("glyph")
    );
    const title = screen.getByRole("heading", { level: 1, name: "Tasks" });
    expect(title).toHaveAttribute("tabindex", "-1");
    expect(title).toHaveAttribute("data-slot", "topbar-title");
    expect(document.querySelector("[data-slot='topbar-breadcrumb']")).toBeNull();
  });

  it("Should let the surface name its own host context", () => {
    const { container, rerender } = render(
      <TopbarSlotProvider>
        <Topbar leading={<span>window host</span>} title="Session" />
        <ProbeSlot label="slot" slot={{ leading: <span>compozy</span> }} />
      </TopbarSlotProvider>
    );
    const leading = container.querySelector("[data-slot='topbar-leading']");
    expect(leading).toHaveTextContent("compozy");
    expect(leading).not.toHaveTextContent("window host");
    // Invariant: a leading-only change republishes the slot; owner: shared topbar.
    rerender(
      <TopbarSlotProvider>
        <Topbar leading={<span>window host</span>} title="Session" />
        <ProbeSlot label="slot" slot={{ leading: <span>checkout-api</span> }} />
      </TopbarSlotProvider>
    );
    expect(leading).toHaveTextContent("checkout-api");
    expect(leading).not.toHaveTextContent("compozy");
  });

  it("Should render host context before the identity only when supplied", () => {
    const { container, rerender } = render(
      <TopbarSlotProvider>
        <Topbar leading={<span data-testid="host">checkout-api</span>} title="Session" />
      </TopbarSlotProvider>
    );
    const leading = container.querySelector("[data-slot='topbar-leading']");
    expect(leading).toContainElement(screen.getByTestId("host"));
    expect(leading?.nextElementSibling).toHaveAttribute("data-slot", "topbar-identity");

    rerender(
      <TopbarSlotProvider>
        <Topbar title="Session" />
      </TopbarSlotProvider>
    );
    expect(container.querySelector("[data-slot='topbar-leading']")).toBeNull();
  });

  // Invariant: a published start control leads the head, ahead of the host context and the
  // identity, and keeps the window's own host context; owner: shared topbar.
  it("Should lead the head with published start controls, before the host context", () => {
    const { container } = render(
      <TopbarSlotProvider>
        <Topbar leading={<span>checkout-api</span>} title="Session" />
        <ProbeSlot label="slot" slot={{ start: <button type="button">Toggle list</button> }} />
      </TopbarSlotProvider>
    );
    const start = container.querySelector("[data-slot='topbar-start']");
    expect(start).toContainElement(screen.getByRole("button", { name: "Toggle list" }));
    expect(start?.nextElementSibling).toHaveAttribute("data-slot", "topbar-leading");
    expect(start?.nextElementSibling).toHaveTextContent("checkout-api");
  });

  it("Should render route identity without controls or slots", () => {
    const { container } = render(
      <TopbarSlotProvider>
        <Topbar title="Home" />
      </TopbarSlotProvider>
    );
    expect(container.querySelector("[data-slot='topbar']")).toBeInTheDocument();
    expect(screen.getByRole("heading", { level: 1, name: "Home" })).toBeInTheDocument();
    expect(container.querySelector("[data-slot='topbar-controls']")).toBeNull();
    expect(container.querySelector("[data-slot='topbar-actions']")).toBeNull();
  });

  it("Should render the published crumb as the leaf title", () => {
    function Setup() {
      useTopbarSlot({ crumb: "Nightly audit" });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );

    expect(screen.getByRole("heading", { level: 1, name: "Nightly audit" })).toBeInTheDocument();
  });

  it("Should render count and status from the slot", () => {
    function Setup() {
      useTopbarSlot({
        count: 6,
        status: <span data-testid="status-chip">2 running</span>,
      });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );
    expect(document.querySelector("[data-slot='topbar-count']")).toHaveTextContent("6");
    expect(screen.getByTestId("status-chip")).toBeInTheDocument();
  });

  // Invariant: the status/actions hairline shows when both zones are set, unless the publisher
  // groups its actions with the status; owner: shared topbar.
  it("Should drop the status/actions hairline only when the publisher opts out", () => {
    const slot = {
      status: <span>Always-on</span>,
      actions: <button type="button">Agent actions</button>,
    };
    const { container, rerender } = render(
      <TopbarSlotProvider>
        <Topbar title="Session" />
        <ProbeSlot label="slot" slot={slot} />
      </TopbarSlotProvider>
    );
    expect(container.querySelector("[data-slot='topbar-vsep']")).toBeInTheDocument();

    rerender(
      <TopbarSlotProvider>
        <Topbar title="Session" />
        <ProbeSlot label="slot" slot={{ ...slot, actionsDivider: false }} />
      </TopbarSlotProvider>
    );
    expect(container.querySelector("[data-slot='topbar-vsep']")).toBeNull();
    expect(screen.getByRole("button", { name: "Agent actions" })).toBeInTheDocument();
  });

  it("Should keep the head two-element: no nav zone even when legacy nav content is forced [UT-171]", () => {
    function Setup() {
      // Type-level: `nav` no longer exists on TopbarSlotValue (ADR-007/D3).
      // Runtime: even a forced legacy publication renders no head nav zone.
      useTopbarSlot({
        ...({ nav: <nav data-testid="route-tabs">List · Kanban</nav> } as Record<string, unknown>),
        toolbar: <nav data-testid="strip-views">List · Kanban</nav>,
      });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );
    expect(document.querySelector("[data-slot='topbar-nav']")).toBeNull();
    expect(screen.queryByTestId("route-tabs")).not.toBeInTheDocument();
  });

  it("Should omit any nav zone on drill-in heads", () => {
    function Setup() {
      useTopbarSlot({
        onBack: () => undefined,
        crumbs: [{ id: "tasks", label: "Tasks", onSelect: () => undefined }],
        crumb: "Run #128",
      });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );
    expect(document.querySelector("[data-slot='topbar-nav']")).toBeNull();
  });

  // Invariant: breadcrumb navigation preserves the published count, including zero.
  // Owner: shared Topbar; canonical suite: topbar.test.tsx.
  it("Should render drill-in back + crumbs without a workspace prefix (UT-092)", () => {
    const onBack = vi.fn();
    const onSelect = vi.fn();
    function Setup() {
      useTopbarSlot({
        onBack,
        crumbs: [{ id: "tasks", label: "Tasks", onSelect }],
        crumb: "Run #128",
        count: 0,
      });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );
    expect(document.querySelector("[data-slot='topbar-glyph']")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Back one level" }));
    expect(onBack).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Tasks" }));
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("heading", { level: 1, name: "Run #128" })).toBeInTheDocument();
    expect(screen.queryByText("compozy")).toBeNull();
    expect(document.querySelector("[data-slot=topbar-count]")).toHaveTextContent("0");
  });

  it("Should keep edge parents visible and expose collapsed middle parents as menu items", () => {
    const selectProjects = vi.fn();
    const selectWeb = vi.fn();
    const selectTasks = vi.fn();

    function Setup() {
      useTopbarSlot({
        crumbs: [
          { id: "docs", label: "Docs", onSelect: vi.fn() },
          { id: "projects", label: "Projects", onSelect: selectProjects },
          { id: "web", label: "Web", onSelect: selectWeb },
          { id: "tasks", label: "Tasks", onSelect: selectTasks },
        ],
        crumb: "streaming.md",
      });
      return null;
    }

    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Docs" />
      </TopbarSlotProvider>
    );

    expect(screen.queryByRole("button", { name: "Projects" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Tasks" }));
    expect(selectTasks).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole("button", { name: "Show hidden path levels" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "Projects" }));

    expect(selectProjects).toHaveBeenCalledTimes(1);
    expect(selectWeb).not.toHaveBeenCalled();
  });

  it("Should place window controls after the published trail", () => {
    function Setup() {
      useTopbarSlot({
        actions: <span data-testid="action-btn">action</span>,
      });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar controls={<span data-testid="window-controls">controls</span>} title="Tasks" />
      </TopbarSlotProvider>
    );
    const zones = Array.from(
      document.querySelectorAll<HTMLElement>(
        "[data-slot='topbar-identity'], [data-slot='topbar-actions'], [data-slot='topbar-controls']"
      )
    ).map(zone => zone.dataset.slot);
    expect(zones).toEqual(["topbar-identity", "topbar-actions", "topbar-controls"]);
    expect(document.querySelector("[data-slot='topbar-controls']")).toContainElement(
      screen.getByTestId("window-controls")
    );
    expect(document.querySelector("[data-slot='topbar-actions']")).toContainElement(
      screen.getByTestId("action-btn")
    );
  });

  it("Should expose actions and overflow slots in their zones", () => {
    function Setup() {
      useTopbarSlot({
        actions: <span data-testid="action-btn">action</span>,
        overflow: <span data-testid="overflow-trigger">…</span>,
      });
      return null;
    }
    render(
      <TopbarSlotProvider>
        <Setup />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );
    expect(document.querySelector("[data-slot='topbar-actions']")).toContainElement(
      screen.getByTestId("action-btn")
    );
    expect(screen.getByTestId("topbar-overflow")).toContainElement(
      screen.getByTestId("overflow-trigger")
    );
    // The ⋯ menu belongs to the identity, right after the title; actions stay in the trail.
    const identity = document.querySelector("[data-slot='topbar-identity']");
    expect(identity).toContainElement(screen.getByTestId("topbar-overflow"));
    expect(identity?.lastElementChild).toBe(screen.getByTestId("topbar-overflow"));
    expect(document.querySelector("[data-slot='topbar-trailing']")).not.toContainElement(
      screen.getByTestId("topbar-overflow")
    );
  });

  it("Should publish a slot without rerendering its producer subtree", () => {
    const onProducerRender = vi.fn();
    function Setup() {
      useTopbarSlot({ actions: <span data-testid="live-action" /> });
      return null;
    }

    render(
      <TopbarSlotProvider>
        <Profiler id="topbar-slot-producer" onRender={onProducerRender}>
          <Setup />
        </Profiler>
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );

    expect(screen.getByTestId("live-action")).toBeInTheDocument();
    expect(onProducerRender).toHaveBeenCalledTimes(1);
  });

  it("Should re-push the slot when the consumer's slot reference changes", () => {
    function Setup({ label }: { label: string }) {
      useTopbarSlot({ actions: <span>{label}</span> });
      return null;
    }
    const { rerender } = render(
      <TopbarSlotProvider>
        <Setup label="first" />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );
    expect(screen.getByText("first")).toBeInTheDocument();
    act(() => {
      rerender(
        <TopbarSlotProvider>
          <Setup label="second" />
          <Topbar title="Tasks" />
        </TopbarSlotProvider>
      );
    });
    expect(screen.getByText("second")).toBeInTheDocument();
  });

  it("Should clear slot subfields when the slot consumer unmounts", () => {
    function Harness({ mounted }: { mounted: boolean }) {
      return (
        <>
          {mounted ? (
            <ProbeSlot
              slot={{
                crumb: "loop-a",
                actions: <span data-testid="a" />,
                overflow: <span data-testid="o" />,
                toolbar: <span data-testid="tb" />,
              }}
              label="a"
            />
          ) : null}
          <SlotInspector probeId="inspector" />
        </>
      );
    }
    const { rerender } = render(
      <TopbarSlotProvider>
        <Harness mounted />
      </TopbarSlotProvider>
    );
    expect(screen.getByTestId("inspector")).toHaveTextContent("actions:yes");
    expect(screen.getByTestId("inspector")).toHaveTextContent("overflow:yes");
    expect(screen.getByTestId("inspector")).toHaveTextContent("crumb:yes");
    expect(screen.getByTestId("inspector")).toHaveTextContent("toolbar:yes");

    act(() => {
      rerender(
        <TopbarSlotProvider>
          <Harness mounted={false} />
        </TopbarSlotProvider>
      );
    });

    expect(screen.getByTestId("inspector")).toHaveTextContent("actions:no");
    expect(screen.getByTestId("inspector")).toHaveTextContent("overflow:no");
    expect(screen.getByTestId("inspector")).toHaveTextContent("crumb:no");
    expect(screen.getByTestId("inspector")).toHaveTextContent("toolbar:no");
  });

  it("Should publish a different item even when the title is unchanged", () => {
    const head = (instanceKey: string) => (
      <TopbarSlotProvider>
        <ProbeSlot label="item" slot={{ crumb: "Shell", instanceKey }} />
        <SlotInspector probeId="inspector" />
      </TopbarSlotProvider>
    );
    const { rerender } = render(head("first"));
    expect(screen.getByTestId("inspector")).toHaveTextContent("instance:first");
    rerender(head("second"));
    expect(screen.getByTestId("inspector")).toHaveTextContent("instance:second");
  });

  it("Should preserve the active slot when an older consumer unmounts", () => {
    function Harness({ showOlder }: { showOlder: boolean }) {
      return (
        <>
          {showOlder ? <ProbeSlot slot={{ crumb: "Older" }} label="older" /> : null}
          <ProbeSlot slot={{ crumb: "Active" }} label="active" />
          <SlotInspector probeId="inspector" />
        </>
      );
    }

    const { rerender } = render(
      <TopbarSlotProvider>
        <Harness showOlder />
      </TopbarSlotProvider>
    );
    expect(screen.getByTestId("inspector")).toHaveTextContent("crumb-value:Active");

    act(() => {
      rerender(
        <TopbarSlotProvider>
          <Harness showOlder={false} />
        </TopbarSlotProvider>
      );
    });

    expect(screen.getByTestId("inspector")).toHaveTextContent("crumb-value:Active");
  });

  it("Should not let a non-owning null consumer erase the active slot", () => {
    render(
      <TopbarSlotProvider>
        <ProbeSlot slot={{ crumb: "Active" }} label="active" />
        <ProbeSlot slot={null} label="inactive" />
        <SlotInspector probeId="inspector" />
      </TopbarSlotProvider>
    );

    expect(screen.getByTestId("inspector")).toHaveTextContent("crumb:yes");
  });

  it("Should publish replaced action handlers when only the callback identity changes", () => {
    const firstAction = vi.fn();
    const secondAction = vi.fn();

    function Harness({ onRun }: { onRun: () => void }) {
      useTopbarSlot({
        actions: (
          <button onClick={onRun} type="button">
            Run
          </button>
        ),
      });
      return null;
    }

    const { rerender } = render(
      <TopbarSlotProvider>
        <Harness onRun={firstAction} />
        <Topbar title="Tasks" />
      </TopbarSlotProvider>
    );

    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    expect(firstAction).toHaveBeenCalledTimes(1);
    expect(secondAction).not.toHaveBeenCalled();

    act(() => {
      rerender(
        <TopbarSlotProvider>
          <Harness onRun={secondAction} />
          <Topbar title="Tasks" />
        </TopbarSlotProvider>
      );
    });

    fireEvent.click(screen.getByRole("button", { name: "Run" }));
    expect(firstAction).toHaveBeenCalledTimes(1);
    expect(secondAction).toHaveBeenCalledTimes(1);
  });

  it("Should be a no-op when used outside a TopbarSlotProvider (test ergonomics)", () => {
    function Harness() {
      useTopbarSlot({ actions: <span data-testid="a" /> });
      return <span data-testid="probe">ok</span>;
    }
    expect(() => render(<Harness />)).not.toThrow();
    expect(screen.getByTestId("probe")).toHaveTextContent("ok");
  });
});

// Invariant: a head action keeps its full name at every width, also when it shows only its icon.
it("Should name a head action once and forward it to its button", () => {
  const onClick = vi.fn();
  const { rerender } = render(<TopbarAction icon={<Play />} label="Run loop" onClick={onClick} />);
  const action = screen.getByRole("button", { name: "Run loop" });
  expect(action).toHaveAttribute("title", "Run loop");
  fireEvent.click(action);
  expect(onClick).toHaveBeenCalledTimes(1);

  rerender(<TopbarAction disabled icon={<Play />} label="Run loop" onClick={onClick} />);
  expect(screen.getByRole("button", { name: "Run loop" })).toBeDisabled();
});

// Invariant: bounded window titles expose the complete label on keyboard focus.
// Owner: shared window head; canonical suite: topbar.
it("Should disclose the full title while preserving the route focus target", () => {
  const title = "Inspect session summaries — ação ".repeat(12);
  render(
    <TopbarSlotProvider>
      <Topbar title={title} />
    </TopbarSlotProvider>
  );
  const heading = screen.getByRole("heading", { name: title.trim() });
  expect(heading).toHaveAttribute("tabindex", "-1");
  const trigger = screen.getByRole("button", { name: `Show full title: ${title.trim()}` });
  trigger.focus();
  expect(trigger).toHaveFocus();
  fireEvent.click(trigger);
  expect(screen.getByRole("dialog", { name: "Full title" }).textContent).toBe(title);
});
