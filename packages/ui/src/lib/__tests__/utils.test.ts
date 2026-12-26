import { describe, expect, it } from "vitest";

import { TOKENS_CSS } from "../../__tests__/token-source";
import { fontSizeClasses, radiusScale, sizingScale } from "../font-size-classes.generated";
import { foldSearchText, searchTextIncludes } from "../search-text";
import { cn } from "../utils";

describe("cn", () => {
  it("Should keep a project font-size utility that shares a call with a color utility", () => {
    // tailwind-merge reads an unregistered `text-*` class as a color and drops it
    // as a conflict. This silently flattened blog article headings to body size.
    expect(cn("text-prose-h2 text-fg").split(" ")).toEqual(["text-prose-h2", "text-fg"]);
  });

  it("Should keep every generated font-size class alongside a color utility", () => {
    const dropped = fontSizeClasses.filter(
      size => !cn(`${size} text-muted-foreground`).split(" ").includes(size)
    );
    expect(dropped).toEqual([]);
  });

  it("Should still resolve two font-size utilities to the last one", () => {
    expect(cn("text-prose-h1 text-prose-h2")).toBe("text-prose-h2");
  });

  it("Should still resolve two color utilities to the last one", () => {
    expect(cn("text-fg text-muted-foreground")).toBe("text-muted-foreground");
  });

  it("Should let a caller's radius replace a variant's project radius", () => {
    // `rounded-pill` was unknown to tailwind-merge, so a pill Button restyled to
    // `rounded-xs` kept both classes and the radius came down to CSS order.
    expect(cn("rounded-pill rounded-xs")).toBe("rounded-xs");
    expect(cn("rounded-md rounded-icon-well")).toBe("rounded-icon-well");
  });

  it("Should resolve every generated radius against the pill radius", () => {
    const kept = radiusScale.filter(
      radius => cn(`rounded-${radius} rounded-pill`) !== "rounded-pill"
    );
    expect(kept).toEqual([]);
  });

  it("Should let a caller's sizing replace a primitive's named sizing token", () => {
    // `min-w-search-input` was unknown to tailwind-merge, so a caller's
    // `min-w-0` survived beside it and CSS order kept the 220px floor.
    expect(cn("min-w-search-input shrink-0", "min-w-0")).toBe("shrink-0 min-w-0");
    expect(cn("h-button-default", "h-8")).toBe("h-8");
    expect(cn("max-w-content-max", "max-w-md")).toBe("max-w-md");
  });

  it("Should resolve every generated sizing token against a size utility", () => {
    const kept = sizingScale.filter(stem => cn(`w-${stem} w-full`) !== "w-full");
    expect(kept).toEqual([]);
  });

  it("Should apply the last stacking level to dialogs and sheets", () => {
    expect(cn("z-50", "z-sheet")).toBe("z-sheet");
    expect(cn("z-sheet", "z-50")).toBe("z-50");
  });

  it("Should let a caller's duration replace any named motion tier", () => {
    const tiers = Array.from(
      TOKENS_CSS.matchAll(/--transition-duration-([a-z-]+)\s*:/g),
      m => m[1]
    );
    expect(tiers.length).toBeGreaterThan(0);
    const kept = tiers.filter(tier => cn(`duration-${tier}`, "duration-0") !== "duration-0");
    expect(kept).toEqual([]);
  });

  it("Should keep a font-family utility beside a font-weight utility", () => {
    expect(cn("font-sans font-semibold").split(" ")).toEqual(["font-sans", "font-semibold"]);
  });
});

describe("foldSearchText", () => {
  it("Should compare text without case, accents or the form of a final sigma", () => {
    expect(foldSearchText("Gestão de ORÇAMENTO")).toBe("gestao de orcamento");
    expect(foldSearchText("Gesta\u0303o")).toBe("gestao");
    expect(foldSearchText("İSTANBUL")).toBe("istanbul");
    expect(foldSearchText("ΟΔΟΣ")).toBe(foldSearchText("οδοσ"));
    expect(searchTextIncludes("Gestão de ORÇAMENTO", foldSearchText("orçamento"))).toBe(true);
    expect(searchTextIncludes("Gestão", foldSearchText("orçamento"))).toBe(false);
  });

  it("Should keep a mark that spells a different letter", () => {
    expect(foldSearchText("ガ")).not.toBe(foldSearchText("カ"));
  });
});
