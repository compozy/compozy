import { render, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { TalkLadder } from "../talk-ladder";
import type { TalkMessage } from "../talk-types";

function message(seq: number, at: number): TalkMessage {
  return { seq, at, from: "a", to: ["b"], kind: "note", headline: `Message ${seq}` };
}

describe("TalkLadder", () => {
  it("Should keep the sequence order for messages with the same time", () => {
    render(
      <TalkLadder
        messages={[message(12, 2_000), message(3, 2_000), message(4, 1_000), message(9, 2_000)]}
        onSelect={vi.fn()}
        participants={["a", "b"].map(id => ({ id, name: id, color: "var(--color-group-1)" }))}
        renderMark={() => null}
      />
    );

    const headlines = within(screen.getByRole("list"))
      .getAllByRole("listitem")
      .map(row => within(row).getByText(/^Message \d+$/).textContent);
    expect(headlines).toEqual(["Message 4", "Message 3", "Message 9", "Message 12"]);
  });
});
