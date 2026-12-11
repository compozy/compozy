import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { DagNodeCard } from "../dag-node-card";

describe("DagNodeCard", () => {
  it("Should name its status and show the title, code and group", () => {
    render(<DagNodeCard code="S2" group="Backend" status="running" title="Queue" />);

    expect(screen.getByRole("img", { name: "Running" })).toBeInTheDocument();
    expect(screen.getByText("Queue")).toBeInTheDocument();
    expect(screen.getByText("S2")).toBeInTheDocument();
    expect(screen.getByText("Backend")).toBeInTheDocument();
  });

  it("Should announce the return count only when work came back", () => {
    const { rerender } = render(<DagNodeCard returns={2} status="done" title="Writer" />);
    expect(screen.getByText("Sent back for 2 fixes")).toBeInTheDocument();

    rerender(<DagNodeCard returns={1} status="done" title="Writer" />);
    expect(screen.getByText("Sent back for 1 fix")).toBeInTheDocument();

    rerender(<DagNodeCard status="done" title="Writer" />);
    expect(screen.queryByText(/Sent back/)).not.toBeInTheDocument();
  });

  it("Should hide the owner row in compact mode", () => {
    const { rerender } = render(
      <DagNodeCard avatar={<span>Ada</span>} meta="a1b2c3d" status="queued" title="Docs" />
    );
    expect(screen.getByText("a1b2c3d")).toBeInTheDocument();
    expect(screen.getByText("Ada")).toBeInTheDocument();

    rerender(
      <DagNodeCard avatar={<span>Ada</span>} compact meta="a1b2c3d" status="queued" title="Docs" />
    );
    expect(screen.queryByText("a1b2c3d")).not.toBeInTheDocument();
    expect(screen.queryByText("Ada")).not.toBeInTheDocument();
  });

  it("Should show a short title and keep the full name for the tooltip and screen readers", () => {
    const { container } = render(
      <DagNodeCard
        fullTitle="Async export queue runner and retry policy"
        status="running"
        title="Async export queue"
        width={152}
      />
    );
    const card = container.querySelector<HTMLElement>('[data-slot="dag-node-card"]');
    const title = container.querySelector('[data-slot="dag-node-card-title"]');

    expect(screen.getByText("Async export queue")).toHaveAttribute("aria-hidden", "true");
    expect(screen.getByText("Async export queue runner and retry policy")).toHaveClass("sr-only");
    // A long name ends with an ellipsis inside the card instead of a hard cut.
    expect(title).toHaveClass("truncate");
    expect(card?.style.width).toBe("152px");
  });

  it("Should expose selection, critical and status state for the host canvas", () => {
    const { container } = render(
      <DagNodeCard critical selected status="attention" title="Schema" />
    );
    const card = container.querySelector('[data-slot="dag-node-card"]');

    expect(card).toHaveAttribute("data-status", "attention");
    expect(card).toHaveAttribute("data-critical", "true");
    expect(card).toHaveAttribute("data-selected", "true");
    expect(screen.getByRole("img", { name: "Needs you" })).toBeInTheDocument();
  });
});
