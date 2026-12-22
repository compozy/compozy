// Invariant: an agent keeps one identity on every surface, and a mark without text names itself.
// Owning layer: the shared mobile components. The tones and the appearance rules belong to
// packages/client-core and to the web suite of `agentAvatarAppearance`.
import { render, screen } from "@testing-library/react-native";

import { AgentFace } from "../agent-face";
import { faceMarks } from "../agent-face-marks";
import { DiffStat } from "../diff-stat";
import { PullRequestChip } from "../label-chip";
import { StateGlyph } from "../state-glyph";

describe("AgentFace", () => {
  it("Should name the agent and its state, and stay silent beside a visible name", async () => {
    await render(<AgentFace agent={{ name: "release-watch" }} size={34} state="needs-you" />);
    expect(screen.getByRole("image", { name: "Release Watch, Needs you" })).toBeTruthy();

    await screen.rerender(<AgentFace agent={{ name: "release-watch" }} size={34} decorative />);
    expect(screen.queryByRole("image")).toBeNull();
  });

  it("Should draw the emoji that the agent saved", async () => {
    const appearance = { version: 1, avatar: "emoji", emoji: "🦊" } as const;
    await render(<AgentFace agent={{ name: "analyst", appearance }} size={34} />);
    expect(screen.getByText("🦊")).toBeTruthy();
  });

  it("Should reuse the shapes of a face and change them with the state and the seed", () => {
    const analyst = { avatar: "generated", seed: "analyst" } as const;
    const first = faceMarks(analyst, "idle", "light");
    expect(faceMarks({ ...analyst }, "idle", "light")).toBe(first);
    expect(faceMarks(analyst, "working", "light").marks).not.toEqual(first.marks);
    expect(faceMarks({ ...analyst, seed: "ledger" }, "idle", "light").marks).not.toEqual(
      first.marks
    );
  });

  it("Should ignore a saved color that is not a color", () => {
    const plain = faceMarks({ avatar: "generated", seed: "analyst" }, "idle", "light");
    const broken = { avatar: "generated", seed: "analyst", color: "teal" } as const;
    expect(faceMarks(broken, "idle", "light").marks).toEqual(plain.marks);
  });
});

describe("Marks without text", () => {
  it("Should say the state that a color and a shape show", async () => {
    await render(
      <>
        <StateGlyph state="failed" label="Failed" />
        <PullRequestChip number={2307} state="merged" />
        <DiffStat additions={1} deletions={41} />
        <DiffStat additions={0} deletions={0} />
      </>
    );
    expect(screen.getByLabelText("Failed")).toBeTruthy();
    expect(screen.getByLabelText("Pull request 2307, merged")).toBeTruthy();
    expect(screen.getByLabelText("1 line added, 41 lines removed")).toBeTruthy();
    expect(screen.queryByLabelText("0 lines added, 0 lines removed")).toBeNull();
  });
});
