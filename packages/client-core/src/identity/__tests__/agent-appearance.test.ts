// Invariant: the open appearance object of the wire never reaches a renderer unchecked, and the
// General agent keeps its own mark. Owning layer: client-core identity. The web agent suite owns
// `agentAvatarAppearance` and `humanizeAgentSlug`.
import { describe, expect, it } from "vitest";

import { defaultedAgentAppearance, parseAgentAppearance } from "../agent-appearance";

describe("parseAgentAppearance", () => {
  it.each([null, undefined, "icon", {}, { avatar: "photo" }])(
    "Should read %j as no appearance",
    value => {
      expect(parseAgentAppearance(value)).toBeNull();
    }
  );

  it("Should keep the known fields and drop the ones of the wrong type", () => {
    expect(
      parseAgentAppearance({ avatar: "icon", icon: "compass", color: 7, background: "none" })
    ).toMatchObject({ version: 1, avatar: "icon", icon: "compass", background: "none" });
    expect(parseAgentAppearance({ avatar: "icon", icon: "compass", color: 7 })?.color).toBe(
      undefined
    );
  });
});

describe("defaultedAgentAppearance", () => {
  it("Should give only the General agent a default mark, and a saved one wins", () => {
    const saved = { version: 1, avatar: "emoji", emoji: "🦊" } as const;
    expect(defaultedAgentAppearance(null, "general")).toMatchObject({ icon: "sparkles" });
    expect(defaultedAgentAppearance(null, "analyst")).toBeUndefined();
    expect(defaultedAgentAppearance(saved, "general")).toBe(saved);
  });
});
