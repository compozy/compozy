import { fireEvent, render, screen } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it } from "vitest";

import { TalkMap } from "../talk-map";
import { pairWeight, talkPairs } from "../talk-model";
import { TalkTable } from "../talk-table";
import type { TalkDirection, TalkMessage, TalkNode } from "../talk-types";

const NODES: readonly TalkNode[] = ["a", "b", "c", "d"].map(id => ({
  id,
  name: id,
  color: "var(--color-group-1)",
  state: "working",
  stateText: "Working",
}));

function message(seq: number, from: string, to: readonly string[]): TalkMessage {
  return { seq, at: seq, from, to, kind: "note", headline: `Message ${seq}` };
}

describe("TalkMap", () => {
  it("Should join both directions of two participants in one link with both counts", () => {
    const pairs = talkPairs([
      message(1, "a", ["b"]),
      message(2, "b", ["a"]),
      message(3, "a", ["b"]),
      message(4, "a", ["b"]),
    ]);

    expect(pairs).toEqual([{ a: "a", b: "b", ab: 3, ba: 1 }]);
    expect(pairs.map(pairWeight)).toEqual([4]);
  });

  it("Should show the empty state when no message has a reader", () => {
    render(
      <TalkMap messages={[message(1, "a", [])]} nodes={NODES} now={10} renderMark={id => id} />
    );

    expect(screen.getByText("No messages between members yet.")).toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });
});

describe("TalkTable", () => {
  function Table({ messages }: { messages: readonly TalkMessage[] }) {
    const [selected, setSelected] = useState<TalkDirection | null>(null);
    return (
      <TalkTable
        messages={messages}
        nodes={NODES}
        now={10}
        onSelect={setSelected}
        renderMark={() => null}
        selected={selected}
      />
    );
  }

  function cell(from: string, to: string) {
    return screen.getByRole("button", { name: `${from} to ${to}, 1 message` });
  }

  function press(key: string) {
    fireEvent.keyDown(document.activeElement ?? document.body, { key });
  }

  // `a` and `b` write to each other. `c` and `d` do too, so no row or column joins the two pairs.
  const APART = [
    message(1, "a", ["b"]),
    message(2, "b", ["a"]),
    message(3, "c", ["d"]),
    message(4, "d", ["c"]),
  ];

  it.each([
    { forward: "ArrowRight", back: "ArrowLeft" },
    { forward: "ArrowDown", back: "ArrowUp" },
  ])("Should reach each cell with $forward and $back from one tab stop", ({ forward, back }) => {
    render(<Table messages={APART} />);
    const order = [cell("a", "b"), cell("b", "a"), cell("c", "d"), cell("d", "c")];
    expect(screen.getAllByRole("button").filter(button => button.tabIndex === 0)).toEqual([
      order[0],
    ]);

    order[0]!.focus();
    for (const next of order.slice(1)) {
      press(forward);
      expect(next).toHaveFocus();
      expect(next.tabIndex).toBe(0);
    }
    press(forward);
    expect(order[3]).toHaveFocus();

    for (const previous of order.slice(0, 3).reverse()) {
      press(back);
      expect(previous).toHaveFocus();
    }
    press(back);
    expect(order[0]).toHaveFocus();
  });

  it("Should go to the cell on the same line before the next one in reading order", () => {
    render(<Table messages={[...APART, message(5, "d", ["b"])]} />);
    cell("a", "b").focus();

    press("ArrowDown");

    expect(cell("d", "b")).toHaveFocus();
  });

  it("Should keep one tab stop when a rewind removes the selected direction", () => {
    const stops = () => screen.getAllByRole("button").filter(button => button.tabIndex === 0);
    const { rerender } = render(<Table messages={APART} />);
    fireEvent.click(cell("d", "c"));
    expect(stops()).toEqual([cell("d", "c")]);

    // The other direction of the pair, and not the first cell of the table.
    rerender(<Table messages={APART.slice(0, 3)} />);
    expect(stops()).toEqual([cell("c", "d")]);

    rerender(<Table messages={APART.slice(0, 2)} />);
    expect(stops()).toEqual([cell("a", "b")]);
  });

  it("Should press one direction and clear it with a second click or Escape", () => {
    render(<Table messages={APART} />);
    const forward = cell("a", "b");

    fireEvent.click(forward);
    expect(forward).toHaveAttribute("aria-pressed", "true");
    expect(cell("b", "a")).toHaveAttribute("aria-pressed", "false");
    fireEvent.click(forward);
    expect(forward).toHaveAttribute("aria-pressed", "false");

    fireEvent.click(forward);
    fireEvent.keyDown(forward, { key: "Escape" });
    expect(forward).toHaveAttribute("aria-pressed", "false");
  });
});
