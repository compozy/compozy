/**
 * @jest-environment node
 */
// UT-080: the token generator turns every custom property in tokens.css into a
// theme value; oklch() and color-mix() inputs become sRGB hex.
import { readFileSync } from "node:fs";
import { join } from "node:path";

import {
  buildTheme,
  MOBILE_TEXT_SCALE,
  resolveTokens,
  sourceDeclarations,
} from "../theme/build-theme";
import { parseColor, toHex } from "../theme/color";

const uiSource = join(__dirname, "..", "..", "..", "packages", "ui", "src");
const read = (name: string) => readFileSync(join(uiSource, name), "utf8");
const realInput = () => ({
  tokens: read("tokens.css"),
  light: read("tokens-light.css"),
  context: [read("tokens-runtime.css"), read("terminal-tokens.css")],
});

const declared = (css: string) =>
  new Set([...css.matchAll(/^\s*(--[\w-]+):/gm)].map(match => match[1]));

describe("UT-080 theme generator", () => {
  it("Should emit a theme value for every custom property in tokens.css", () => {
    const input = realInput();
    const output = buildTheme(input);
    const emitted = declared(output);
    const missing = sourceDeclarations(input.tokens)
      .map(declaration => declaration.name)
      .filter(name => !emitted.has(name));
    expect(missing).toEqual([]);
  });

  it("Should leave no var(), oklch(), oklab() or color-mix() in the output", () => {
    const output = buildTheme(realInput());
    expect(output).not.toMatch(/var\(|oklch\(|oklab\(|color-mix\(/);
  });

  it("Should resolve oklch() colors to sRGB hex", () => {
    expect(toHex(parseColor("oklch(1 0 0)"))).toBe("#ffffff");
    expect(toHex(parseColor("oklch(0 0 0)"))).toBe("#000000");
    expect(toHex(parseColor("oklch(0.6279 0.2577 29.23)"))).toBe("#ff0000");
    expect(toHex(parseColor("oklch(1 0 0 / 50%)"))).toBe("#ffffff80");
  });

  it("Should resolve color-mix() in srgb, oklab and oklch to sRGB hex", () => {
    expect(toHex(parseColor("color-mix(in srgb, #000000, #ffffff)"))).toBe("#808080");
    expect(toHex(parseColor("color-mix(in oklab, #ff0000 30%, transparent)"))).toBe("#ff00004d");
    expect(toHex(parseColor("color-mix(in oklch, #ffffff 62%, transparent)"))).toBe("#ffffff9e");
    expect(toHex(parseColor("color-mix(in srgb, #ff0000 25%, #0000ff)"))).toBe("#4000bf");
  });

  it("Should split theme-scoped values into light and dark variants", () => {
    const tokens = `@theme {
      --color-canvas: #131313;
      --color-background: var(--color-canvas);
      --color-tint: color-mix(in oklab, var(--color-brand) 50%, transparent);
      --color-brand: oklch(0.6 0.2 240);
      --radius-md: 10px;
      --text-body: calc(0.875rem * var(--user-text-scale));
    }
    :root { --user-text-scale: 1; }`;
    const light = `[data-theme="light"]:root { --color-canvas: #ffffff; }`;
    const tokensByName = new Map(
      resolveTokens({ tokens, light }).map(token => [token.name, token])
    );

    expect(tokensByName.get("--color-background")).toMatchObject({
      dark: "#131313",
      light: "#ffffff",
    });
    expect(tokensByName.get("--color-tint")?.dark).toMatch(/^#[0-9a-f]{6}80$/);
    expect(tokensByName.get("--radius-md")).toMatchObject({ dark: "10px", light: "10px" });
    expect(tokensByName.get("--text-body")?.dark).toBe(`${14 * MOBILE_TEXT_SCALE}px`);

    const css = buildTheme({ tokens, light });
    const lightBlock = css.slice(css.indexOf("@variant light"), css.indexOf("@variant dark"));
    expect(lightBlock).toContain("--color-background: #ffffff;");
    expect(css.slice(0, css.indexOf("@layer theme"))).toContain("--radius-md: 10px;");
  });

  it("Should match the committed generated file", () => {
    const committed = readFileSync(
      join(__dirname, "..", "..", "src", "theme", "tokens.generated.css"),
      "utf8"
    );
    expect(committed).toBe(buildTheme(realInput()));
  });
});
