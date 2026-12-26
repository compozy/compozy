// Suite: profile identity normalization
// Invariant: starter and stored symbols always resolve to one valid, mutually exclusive identity.
// Owning layer: web/src/systems/profiles/lib/profile-identity.ts.
import { describe, expect, it } from "vitest";

import { profileSpriteUrl, starterIdentity, symbolOf, symbolPatch } from "../profile-identity";

describe("profile identity normalization", () => {
  it("Should rotate starter identities deterministically and clamp negative counts", () => {
    expect(starterIdentity(-1)).toEqual(starterIdentity(0));
    expect(starterIdentity(1)).not.toEqual(starterIdentity(0));
    expect(starterIdentity(8)).toEqual(starterIdentity(0));
  });

  it("Should prefer a trimmed emoji and fall back to a normalized icon", () => {
    expect(symbolOf({ emoji: " 🚀 ", icon: "rocket" })).toEqual({
      kind: "emoji",
      value: "🚀",
    });
    expect(symbolOf({ emoji: " ", icon: " megaphone " })).toEqual({
      kind: "icon",
      value: "megaphone",
    });
    expect(symbolOf({ emoji: null, icon: null })).toEqual({
      kind: "icon",
      value: "user-round",
    });
  });

  it("Should render saved aliases from a single external sprite without other letter files", () => {
    const sprites = import.meta.glob<string>("../../assets/lucide/*.svg", {
      eager: true,
      query: "?raw",
      import: "default",
    });
    const parser = new DOMParser();
    const missing: string[] = [];
    for (const [path, source] of Object.entries(sprites)) {
      const svg = parser.parseFromString(source, "image/svg+xml");
      expect(svg.querySelector("parsererror"), path).toBeNull();
      for (const use of svg.querySelectorAll("use")) {
        const reference = use.getAttribute("href");
        if (!reference?.startsWith("#") || !svg.getElementById(reference.slice(1))) {
          missing.push(`${path} → ${reference}`);
        }
      }
    }
    expect(missing).toEqual([]);
    for (const name of ["area-chart", "x-circle", "verified"]) {
      expect(profileSpriteUrl(name)).not.toBe("");
      const source = sprites[`../../assets/lucide/lucide-${name[0]}.svg`];
      expect(source).toContain(`<symbol id="${name}"`);
    }
  });

  it("Should serialize exactly one symbol field", () => {
    expect(symbolPatch({ kind: "emoji", value: "🎯" })).toEqual({ emoji: "🎯" });
    expect(symbolPatch({ kind: "icon", value: "target" })).toEqual({ icon: "target" });
  });
});
