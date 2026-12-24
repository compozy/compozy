import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { TalkMap } from "../talk-map";
import { pairWeight, talkPairs } from "../talk-model";
import type { TalkMessage, TalkNode } from "../talk-types";

const NODES: readonly TalkNode[] = ["a", "b"].map(id => ({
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
