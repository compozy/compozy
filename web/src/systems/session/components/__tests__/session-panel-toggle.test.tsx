import { fireEvent, render as renderBare, screen } from "@testing-library/react";
import type { ReactElement } from "react";
import { describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { SIDE_CHAT_PANEL_TOGGLE } from "../../lib/session-side";
import { SessionPanelToggle } from "../session-panel-toggle";

function render(ui: ReactElement) {
  return renderBare(ui, { wrapper: UIProvider });
}

// Suite: SessionPanelToggle, the session head toggle shared by host panels, side chats and
// extension panels (UT-050).
// Invariant: the accessible name carries name, count and "needs you"; `aria-pressed` follows
// `open`; a toggle without a count is icon-only; an icon token outside the registry falls back to
// the generic `puzzle` glyph and the toggle stays usable.
describe("SessionPanelToggle", () => {
  it("Should name the panel with its count and attention and follow open with aria-pressed", () => {
    const { rerender } = render(
      <SessionPanelToggle
        attention
        count={2}
        icon="network"
        name="Swarm"
        onToggle={vi.fn()}
        open={false}
        testId="swarm-toggle"
      />
    );

    const toggle = screen.getByRole("button", { name: "Swarm, 2, needs you" });
    expect(toggle).toHaveAttribute("aria-pressed", "false");
    expect(toggle).toHaveAttribute("data-size", "sm");
    expect(screen.getByTestId("swarm-toggle-count")).toHaveTextContent("2");
    expect(screen.getByTestId("swarm-toggle-attention")).toBeInTheDocument();

    rerender(
      <SessionPanelToggle
        attention
        count={2}
        icon="network"
        name="Swarm"
        onToggle={vi.fn()}
        open
        testId="swarm-toggle"
      />
    );
    expect(screen.getByRole("button", { name: "Swarm, 2, needs you" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
  });

  it("Should render the icon-only size when there is no count", () => {
    render(<SessionPanelToggle icon="network" name="Swarm" onToggle={vi.fn()} open={false} />);

    const toggle = screen.getByRole("button", { name: "Swarm" });
    expect(toggle).toHaveAttribute("data-size", "icon-sm");
    expect(screen.queryByTestId("session-panel-toggle-count")).not.toBeInTheDocument();
  });

  it("Should render the puzzle glyph for an icon token the registry does not list", () => {
    const onToggle = vi.fn();
    const { container } = render(
      <SessionPanelToggle icon="hexagon-sparkle" name="Swarm" onToggle={onToggle} open={false} />
    );

    expect(container.querySelector('[data-icon="puzzle"]')).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Swarm" }));
    expect(onToggle).toHaveBeenCalledTimes(1);
  });

  it("Should render a listed icon token with its own glyph", () => {
    const { container } = render(
      <SessionPanelToggle {...SIDE_CHAT_PANEL_TOGGLE} onToggle={vi.fn()} open={false} />
    );

    expect(container.querySelector('[data-icon="messages-square"]')).toBeInTheDocument();
    expect(screen.getByTestId("session-side-toggle")).toHaveAccessibleName("Side chats");
  });

  it("Should cap a large count at 99+ while the name keeps the exact count", () => {
    render(
      <SessionPanelToggle count={140} icon="network" name="Swarm" onToggle={vi.fn()} open={false} />
    );

    expect(screen.getByRole("button", { name: "Swarm, 140" })).toBeInTheDocument();
    expect(screen.getByTestId("session-panel-toggle-count")).toHaveTextContent("99+");
  });

  it("Should name the reason and hide the count when the panel is unhealthy", () => {
    const onToggle = vi.fn();
    render(
      <SessionPanelToggle
        count={3}
        icon="network"
        name="Swarm"
        onToggle={onToggle}
        open={false}
        unhealthyReason="The extension stopped. It restarts in 4 s."
      />
    );

    const toggle = screen.getByRole("button", {
      name: "Swarm, unavailable: The extension stopped. It restarts in 4 s.",
    });
    expect(toggle).toHaveAttribute("data-unhealthy", "true");
    expect(screen.getByTestId("session-panel-toggle-unhealthy")).toBeInTheDocument();
    expect(screen.queryByTestId("session-panel-toggle-count")).not.toBeInTheDocument();
    fireEvent.click(toggle);
    expect(onToggle).toHaveBeenCalledTimes(1);
  });

  it("Should keep the open and close name of a fixed host panel", () => {
    render(<SessionPanelToggle onToggle={vi.fn()} open panel="sidebar" />);

    expect(screen.getByTestId("session-sidebar-toggle")).toHaveAccessibleName(
      "Close sessions sidebar"
    );
  });
});
