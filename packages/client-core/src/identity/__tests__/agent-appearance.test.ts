// Invariant: the open appearance object of the wire never reaches a renderer unchecked, and the
// General agent keeps its own mark. A head and a body fall back apart. Owning layer: client-core
// identity. The web agent suite owns `humanizeAgentSlug` and the faces of a catalog.
import { describe, expect, it } from "vitest";

import {
  agentAvatarAppearance,
  defaultedAgentAppearance,
  parseAgentAppearance,
} from "../agent-appearance";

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

describe("the head and the body of a saved look", () => {
  const read = (wire: object, name = "triage") =>
    agentAvatarAppearance(parseAgentAppearance({ version: 1, ...wire }), name);
  const body = { id: "rides/saucer", color: "#e0a458" };

  it("Should read a character with its color, and without one leave the color to the character", () => {
    expect(read({ avatar: "character", character: "robots/bolt", color: "#5b8def" })).toEqual({
      avatar: "character",
      character: "robots/bolt",
      color: "#5b8def",
    });
    expect(read({ avatar: "character", character: "robots/bolt" })).toEqual({
      avatar: "character",
      character: "robots/bolt",
    });
  });

  it.each([
    { avatar: "character", character: "people/chef" },
    { avatar: "generated", seed: "triage.2" },
    { avatar: "icon", icon: "compass", color: "#2aa8a8" },
    { avatar: "emoji", emoji: "🦊", color: "#e8b04a" },
  ])("Should keep the body beside each kind of head: %o", head => {
    expect(read({ ...head, body })).toMatchObject({ ...head, body });
    expect(read({ ...head, body: { id: body.id } }).body).toEqual({ id: body.id });
  });

  // `robots/orbit` is reserved for normal sessions, so no agent wears it.
  it.each(["robots/not-here", "robots/orbit", 7, undefined])(
    "Should give the default face for the character %j and keep a valid body",
    character => {
      const saved = { avatar: "character", character, color: "#5b8def", body };
      expect(read(saved)).toEqual({ ...agentAvatarAppearance(null, "triage"), body });
      expect(read(saved, "general")).toMatchObject({ avatar: "icon", icon: "sparkles", body });
    }
  );

  it.each([{ id: "rides/not-here" }, { color: "#e0a458" }, "rides/saucer", null])(
    "Should drop the body %j and keep a valid head",
    unknown => {
      const saved = { avatar: "character", character: "robots/bolt" };
      expect(read({ ...saved, body: unknown })).toEqual(saved);
    }
  );

  it("Should check a look that did not go through the wire reader", () => {
    const wire = { version: 1, avatar: "character", character: "robots/not-here", body: { id: 4 } };
    expect(agentAvatarAppearance(wire as never, "triage")).toEqual(
      agentAvatarAppearance(null, "triage")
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
