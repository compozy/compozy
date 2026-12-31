import {
  AGENT_AVATAR_TONES,
  AGENT_BODY_IDS,
  AGENT_CHARACTER_IDS,
  agentAvatarHue,
  contrastRatio,
  parseHexColor,
  type AgentAvatarAppearance,
  type AgentAvatarState,
} from "@compozy/client-core/identity";
import { render, screen, waitFor } from "@testing-library/react";
import { palette } from "blobatar";
import { MotionConfig } from "motion/react";
import { describe, expect, it, vi } from "vitest";

import { AgentHead, LookAvatar } from "../../../agent-looks";
import { BODIES, bodyForName } from "../../../agent-looks/bodies/library";
import { CHARACTERS } from "../../../agent-looks/library/characters";
import { AGENT_AVATAR_STATE_LABEL } from "../../../lib/agent-avatar";
import { agentAvatarColor } from "../../../lib/agent-avatar-uri";
import { AgentAvatar } from "../agent-avatar";
import BODY_OF_NAME from "./fixtures/agent-body-names.json";

const GENERATED: AgentAvatarAppearance = { avatar: "generated", seed: "triage", generation: 1 };
const CHARACTER: AgentAvatarAppearance = { avatar: "character", character: "robots/bolt" };
/** The heads of normal sessions. The library can draw them, but an agent cannot save them. */
const RESERVED_HEADS = new Set(["robots/orbit", "monsters/cyclops", "people/straw-hat"]);

function faceSrc(container: HTMLElement) {
  return container.querySelector("img")?.getAttribute("src") ?? "";
}

/** jsdom reports inline colors as `rgb(r, g, b)`. */
function rgbToHex(value: string) {
  const [r = 0, g = 0, b = 0] = value.match(/\d+/g)?.map(Number) ?? [];
  return `#${[r, g, b].map(part => part.toString(16).padStart(2, "0")).join("")}`;
}

function slot(container: HTMLElement, name: string) {
  return container.querySelector(`[data-slot="${name}"]`);
}

describe("AgentAvatar", () => {
  it("Should render generated, icon and emoji appearances", () => {
    const { container, rerender } = render(<AgentAvatar appearance={GENERATED} label="Triage" />);
    expect(container.querySelector("img")).not.toBeNull();

    rerender(
      <AgentAvatar
        appearance={{ avatar: "icon", icon: "compass", color: "#2aa8a8" }}
        label="Release"
        spriteUrl="/sprite.svg"
      />
    );
    expect(container.querySelector("img")).toBeNull();
    expect(container.querySelector("use")?.getAttribute("href")).toBe("/sprite.svg#compass");

    rerender(
      <AgentAvatar appearance={{ avatar: "emoji", emoji: "🦊", color: "#e8b04a" }} label="Scout" />
    );
    expect(screen.getByText("🦊")).toBeTruthy();
  });

  // Invariant: a symbol drops its tinted plate only when asked, and its ink stays readable alone.
  it("Should draw an icon on its plate by default and alone in readable ink without one", () => {
    const icon = { avatar: "icon", icon: "code-xml", color: "#8a8f98" } as const;
    const { container, rerender } = render(
      <AgentAvatar appearance={icon} label="Builder" spriteUrl="/sprite.svg" />
    );
    const plate = container.querySelector<HTMLElement>("[data-background]");
    expect(plate?.dataset.background).toBe("plate");
    expect(plate?.style.backgroundColor).not.toBe("");

    rerender(
      <AgentAvatar
        appearance={{ ...icon, background: "none" }}
        label="Builder"
        spriteUrl="/sprite.svg"
      />
    );
    const bare = container.querySelector<HTMLElement>("[data-background]");
    expect(bare?.dataset.background).toBe("none");
    expect(bare?.style.backgroundColor).toBe("");
    const ink = parseHexColor(rgbToHex(bare!.style.color));
    expect(contrastRatio(ink!, parseHexColor("#1a1a1a")!)).toBeGreaterThanOrEqual(4.5);
  });

  it("Should speak the name, scope and state, and claim nothing when the state is unknown", () => {
    const { rerender } = render(
      <AgentAvatar appearance={GENERATED} label="Triage" scope="compozy" state="paused" />
    );
    expect(screen.getByRole("img", { name: "Triage, compozy, Paused" })).toBeTruthy();

    rerender(<AgentAvatar appearance={GENERATED} label="Triage" scope="compozy" state="unknown" />);
    expect(screen.getByRole("img", { name: "Triage, compozy" })).toBeTruthy();
  });

  it("Should badge the provider only from 24 px", () => {
    const { container, rerender } = render(
      <AgentAvatar appearance={GENERATED} label="Triage" provider="claude" size={24} />
    );
    expect(slot(container, "agent-avatar-provider")).not.toBeNull();

    rerender(<AgentAvatar appearance={GENERATED} label="Triage" provider="claude" size={20} />);
    expect(slot(container, "agent-avatar-provider")).toBeNull();

    rerender(<AgentAvatar appearance={GENERATED} label="Triage" provider={null} size={32} />);
    expect(slot(container, "agent-avatar-provider")).toBeNull();
  });

  it("Should change the pose with the state and keep unknown on the idle face", () => {
    const pose = (state: AgentAvatarState) =>
      faceSrc(render(<AgentAvatar appearance={GENERATED} label="T" state={state} />).container);

    const faces = (["working", "needs-you", "failed", "paused", "idle"] as const).map(pose);
    expect(new Set(faces).size).toBe(faces.length);
    expect(pose("unknown")).toBe(pose("idle"));
    expect(pose("starting")).toBe(pose("idle"));
  });

  it("Should cap the needs-you triangle at 18 px and show it only then", () => {
    const { container, rerender } = render(
      <AgentAvatar appearance={GENERATED} label="T" size={112} state="needs-you" />
    );
    expect(slot(container, "agent-avatar-needs-you")?.getAttribute("width")).toBe("18");
    // Needs you wears the amber attention ink, never the volt brand (UT-014).
    expect(slot(container, "agent-avatar-needs-you")).toHaveClass("text-attn");
    expect(slot(container, "agent-avatar-needs-you")?.getAttribute("class")).not.toContain("brand");
    expect(slot(container, "agent-avatar-dot")).toBeNull();

    rerender(<AgentAvatar appearance={GENERATED} label="T" size={112} state="idle" />);
    expect(slot(container, "agent-avatar-needs-you")).toBeNull();
  });

  it("Should animate only the working pose, and hold it still under reduced motion", () => {
    const face = (state: AgentAvatarState, reducedMotion: "always" | "never") =>
      faceSrc(
        render(
          <MotionConfig reducedMotion={reducedMotion}>
            <AgentAvatar appearance={GENERATED} label="T" state={state} />
          </MotionConfig>
        ).container
      );

    const states = Object.keys(AGENT_AVATAR_STATE_LABEL) as AgentAvatarState[];
    const moving = states.filter(state => face(state, "never") !== face(state, "always"));
    expect(moving).toEqual(["working"]);
  });

  it("Should give a character the mood of the state, and the marks of the other looks", () => {
    const { container, rerender } = render(<AgentAvatar appearance={CHARACTER} label="Bolt" />);
    const mood = (state: AgentAvatarState) => {
      rerender(<AgentAvatar appearance={CHARACTER} label="Bolt" provider="claude" state={state} />);
      return container.querySelector("[data-mood]")?.getAttribute("data-mood");
    };

    expect(mood("working")).toBe("working");
    expect(mood("failed")).toBe("problem");
    expect(mood("paused")).toBe("asleep");
    expect([mood("idle"), mood("starting"), mood("unknown")]).toEqual(["awake", "awake", "awake"]);

    expect(mood("needs-you")).toBe("asks");
    expect(screen.getByRole("img", { name: "Bolt, Needs you" })).toBeTruthy();
    expect(slot(container, "agent-avatar-needs-you")).not.toBeNull();
    expect(slot(container, "agent-avatar-provider")).not.toBeNull();
  });

  it.each([16, 20, 24, 32, 112])("Should draw a character at the full %i px of its box", size => {
    const { container } = render(<AgentAvatar appearance={CHARACTER} label="Bolt" size={size} />);
    const head = container.querySelector("[data-mood]");
    expect(head?.getAttribute("width")).toBe(String(size));
    expect(head?.childElementCount).toBeGreaterThan(0);
  });

  // Invariant: the drawings load after the app starts, and their arrival moves nothing.
  it("Should hold the box and the color of a character until its drawing is here", async () => {
    vi.resetModules();
    const { AgentAvatar: FreshAvatar } = await import("../agent-avatar");
    const box = (head: Element | null) => ["width", "height"].map(name => head?.getAttribute(name));
    const { container } = render(<FreshAvatar appearance={CHARACTER} label="Bolt" size={20} />);
    const plain = slot(container, "agent-head-plain");
    expect(box(plain)).toEqual(["20", "20"]);
    expect(plain?.querySelector("circle")).toHaveAttribute("fill", "#4f8fe0");

    await waitFor(() => expect(slot(container, "agent-head-plain")).toBeNull());
    expect(box(container.querySelector(".avatar-character"))).toEqual(["20", "20"]);

    // The next head has no plain step.
    const next = render(<FreshAvatar appearance={CHARACTER} label="Bolt" size={20} />);
    expect(slot(next.container, "agent-head-plain")).toBeNull();
    expect(next.container.querySelector(".avatar-character")).not.toBeNull();
  });

  // Invariant: only the map and the look chooser draw a body.
  it("Should draw the same head with and without a saved body", () => {
    const { container, rerender } = render(<AgentAvatar appearance={CHARACTER} label="Bolt" />);
    const head = container.innerHTML;
    rerender(
      <AgentAvatar appearance={{ ...CHARACTER, body: { id: "rides/saucer" } }} label="Bolt" />
    );
    expect(container.innerHTML).toBe(head);
  });

  // Invariant: the reader in client-core and the drawings know the same looks.
  it("Should have a drawing for each look that an agent can save, and no other", () => {
    const heads = Object.values(CHARACTERS)
      .flat()
      .map(({ id }) => id)
      .filter(id => !RESERVED_HEADS.has(id));
    expect(heads.sort()).toEqual([...AGENT_CHARACTER_IDS].sort());
    expect(BODIES.map(({ id }) => id).sort()).toEqual([...AGENT_BODY_IDS].sort());
  });

  it("Should derive the same body hue from a saved color", () => {
    expect(agentAvatarHue("#7c5cff")).toBeCloseTo(agentAvatarHue("#7C5CFF"));
  });

  it("Should resolve a representative hex color for every appearance kind", () => {
    const generated = agentAvatarColor(GENERATED);
    const otherGenerated = agentAvatarColor({
      avatar: "generated",
      seed: "billing",
      generation: 1,
    });
    expect(generated).toMatch(/^#[0-9a-f]{6}$/i);
    expect(otherGenerated).toMatch(/^#[0-9a-f]{6}$/i);
    expect(generated).not.toBe(otherGenerated);
    expect(agentAvatarColor({ ...GENERATED, color: "#2aa8a8" })).toBe("#2aa8a8");

    expect(agentAvatarColor(CHARACTER)).toBe("#4f8fe0");
    expect(agentAvatarColor({ ...CHARACTER, color: "#d8475c" })).toBe("#d8475c");

    expect(agentAvatarColor({ avatar: "icon", icon: "compass", color: "#2aa8a8" })).toBe("#2aa8a8");
    expect(agentAvatarColor({ avatar: "emoji", emoji: "🦊" })).toBe("#7c5cff");
  });
});

describe("agent looks", () => {
  // Invariant (UT-016): the web app and the daemon give one body to one name. A Go test in
  // internal/config reads the same file.
  it("Should give each name of the shared list its body", () => {
    const resolved = BODY_OF_NAME.map(({ name }) => ({ name, body: bodyForName(name).id }));
    expect(resolved).toEqual(BODY_OF_NAME);
  });

  it("Should give a character the name, the state and the marks of the other looks", () => {
    const { container } = render(
      <LookAvatar
        label="Triage"
        look={{ avatar: "character", character: "robots/bolt" }}
        provider="claude"
        scope="compozy"
        state="needs-you"
      />
    );
    expect(screen.getByRole("img", { name: "Triage, compozy, Needs you" })).toBeTruthy();
    expect(slot(container, "agent-avatar-needs-you")).not.toBeNull();
    expect(slot(container, "agent-avatar-provider")).not.toBeNull();
    expect(slot(container, "agent-avatar-dot")).toBeNull();
  });

  it("Should draw an icon head from the sprite of the caller", () => {
    const { container } = render(
      <AgentHead look={{ avatar: "icon", icon: "compass" }} size={32} spriteUrl="/sprite.svg" />
    );
    expect(container.querySelector("use")?.getAttribute("href")).toBe("/sprite.svg#compass");
  });
});

describe("agent avatar tones", () => {
  const SURFACES = { dark: "#131313", light: "#ffffff" } as const;
  // Large marks, read with a face on top: the bar is "stays visible", not text contrast.
  const TARGET = 2;

  it("Should keep every generation's tones visible on both themes", () => {
    let worst = Number.POSITIVE_INFINITY;
    for (const generation of Object.values(AGENT_AVATAR_TONES)) {
      for (const theme of ["dark", "light"] as const) {
        for (const tone of generation[theme]) {
          for (let hue = 0; hue < 360; hue += 30) {
            const head = parseHexColor(palette(hue, false, tone).head!)!;
            worst = Math.min(worst, contrastRatio(head, parseHexColor(SURFACES[theme])!));
          }
        }
      }
    }
    expect(worst).toBeGreaterThanOrEqual(TARGET);
  });
});
