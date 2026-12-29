// Invariant: an agent keeps one identity on every surface, and a mark without text names itself.
// Owning layer: the shared mobile components. The tones and the appearance rules belong to
// packages/client-core and to the web suite of `agentAvatarAppearance`.
import { AGENT_CHARACTER_IDS, parseAgentAppearance } from "@compozy/client-core/identity";
import { render, screen } from "@testing-library/react-native";

import { AgentFace, type AgentFaceProps } from "../agent-face";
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

describe("AgentFace with a character", () => {
  /** What the phone draws for the appearance that a computer sends. */
  async function drawn(wire: object | null, props: Partial<AgentFaceProps> = {}) {
    const appearance = parseAgentAppearance(wire && { version: 1, ...wire });
    const view = await render(
      <AgentFace agent={{ name: "triage", appearance }} size={34} {...props} />
    );
    const drawing = JSON.stringify(view.toJSON());
    await view.unmount();
    return drawing;
  }
  const bolt = { avatar: "character", character: "robots/bolt" };

  it("Should draw a different head for each character, in a list row and in a small row", async () => {
    for (const size of [34, 18]) {
      const heads = new Set([await drawn(null, { size })]);
      for (const character of AGENT_CHARACTER_IDS)
        heads.add(await drawn({ avatar: "character", character }, { size }));
      expect(heads.size).toBe(AGENT_CHARACTER_IDS.size + 1);
    }
  });

  it("Should show each mood with the face, and the states without a mood as awake", async () => {
    const face = (state: AgentFaceProps["state"]) => drawn(bolt, { state, decorative: true });
    const awake = await face("idle");
    const moods = [awake];
    for (const state of ["working", "needs-you", "failed", "paused"] as const)
      moods.push(await face(state));
    expect(new Set(moods).size).toBe(5);
    expect(await face("starting")).toBe(awake);
    expect(await face("unknown")).toBe(awake);
  });

  it("Should wear the saved color, and ignore the body", async () => {
    const own = await drawn(bolt);
    expect(await drawn({ ...bolt, color: "#e56aa2" })).not.toBe(own);
    expect(await drawn({ ...bolt, body: { id: "rides/saucer" } })).toBe(own);
  });

  it("Should give the default face to a character that the app does not have", async () => {
    const unknown = { avatar: "character", character: "robots/not-here", color: "#e56aa2" };
    expect(await drawn(unknown)).toBe(await drawn(null));
  });

  it("Should keep the drawing of an icon and of an emoji", async () => {
    const icon = await drawn({ avatar: "icon", icon: "compass", color: "#2aa8a8" });
    const emoji = await drawn({ avatar: "emoji", emoji: "🦊", color: "#2aa8a8" });
    expect(new Set([icon, emoji, await drawn(bolt), await drawn(null)]).size).toBe(4);
    expect(emoji).toContain("🦊");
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
