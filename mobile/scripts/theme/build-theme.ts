// Builds the Uniwind theme for the mobile app from the shared web tokens.
//
// Input: `packages/ui/src/tokens.css` (dark values in `@theme` and `:root`) and
// `packages/ui/src/tokens-light.css` (light overrides). Output: one CSS file that
// Uniwind compiles at build time. Every custom property of tokens.css becomes a
// theme value. `var()` references, `calc()` over px/rem, and every color function
// (`oklch()`, `oklab()`, `color-mix()`, `rgb()`) resolve here, so the device never
// evaluates them: colors become sRGB hex and lengths become px.

import { isColorValue, parseColor, replaceColorFunctions, splitTopLevel, toHex } from "./color";

/** Phones read at a longer distance than desktops. 1.25 maps the desktop body
 * (13.5px) to 16.9pt, next to the iOS body size (17pt). Dynamic Type scales on top. */
export const MOBILE_TEXT_SCALE = 1.25;
const REM_PX = 16;

export type Origin = "theme" | "root";
export type Declaration = { name: string; value: string; origin: Origin };

export type ThemeInput = {
  /** Contents of packages/ui/src/tokens.css. */
  tokens: string;
  /** Contents of packages/ui/src/tokens-light.css. */
  light: string;
  /** Other token files read only to resolve `var()` references. */
  context?: string[];
};

export type ResolvedToken = {
  name: string;
  origin: Origin;
  dark: string;
  light: string;
};

function stripComments(css: string): string {
  return css.replace(/\/\*[\s\S]*?\*\//g, "");
}

/** Returns the top-level blocks of a stylesheet as selector/body pairs. */
export function topLevelBlocks(css: string): { selector: string; body: string }[] {
  const source = stripComments(css);
  const blocks: { selector: string; body: string }[] = [];
  let depth = 0;
  let selectorStart = 0;
  let bodyStart = 0;
  let quote: string | null = null;
  for (let index = 0; index < source.length; index += 1) {
    const char = source[index];
    if (quote) {
      if (char === quote) quote = null;
      continue;
    }
    if (char === '"' || char === "'") quote = char;
    else if (char === ";" && depth === 0) selectorStart = index + 1;
    else if (char === "{") {
      if (depth === 0) bodyStart = index + 1;
      depth += 1;
    } else if (char === "}") {
      depth -= 1;
      if (depth === 0) {
        blocks.push({
          selector: source.slice(selectorStart, bodyStart - 1).trim(),
          body: source.slice(bodyStart, index),
        });
        selectorStart = index + 1;
      }
    }
  }
  return blocks;
}

/** Reads the custom property declarations of one block body, skipping nested rules. */
export function declarations(body: string): { name: string; value: string }[] {
  const result: { name: string; value: string }[] = [];
  let depth = 0;
  let quote: string | null = null;
  let current = "";
  const flush = () => {
    const match = /^\s*(--[\w-]+)\s*:([\s\S]*)$/.exec(current);
    if (match?.[1] && match[2] !== undefined) {
      result.push({ name: match[1], value: match[2].replace(/\s+/g, " ").trim() });
    }
    current = "";
  };
  for (const char of body) {
    if (quote) {
      if (char === quote) quote = null;
      if (depth === 0) current += char;
      continue;
    }
    if (char === '"' || char === "'") quote = char;
    if (char === "{") {
      depth += 1;
      current = "";
      continue;
    }
    if (char === "}") {
      depth -= 1;
      current = "";
      continue;
    }
    if (depth > 0) continue;
    if (char === ";" && !/\([^)]*$/.test(current)) {
      flush();
      continue;
    }
    current += char;
  }
  flush();
  return result;
}

/** Collects every custom property declared in tokens.css `@theme` and `:root`. */
export function sourceDeclarations(tokens: string): Declaration[] {
  const result: Declaration[] = [];
  for (const block of topLevelBlocks(tokens)) {
    const origin: Origin | null =
      block.selector === "@theme" ? "theme" : block.selector === ":root" ? "root" : null;
    if (!origin) continue;
    for (const declaration of declarations(block.body)) result.push({ ...declaration, origin });
  }
  return result;
}

function lightDeclarations(light: string): Map<string, string> {
  const map = new Map<string, string>();
  for (const block of topLevelBlocks(light)) {
    if (!block.selector.includes('data-theme="light"')) continue;
    for (const declaration of declarations(block.body))
      map.set(declaration.name, declaration.value);
  }
  return map;
}

function contextDeclarations(css: string): Map<string, string> {
  const map = new Map<string, string>();
  for (const block of topLevelBlocks(css)) {
    if (block.selector !== "@theme" && block.selector !== ":root") continue;
    for (const declaration of declarations(block.body))
      map.set(declaration.name, declaration.value);
  }
  return map;
}

function findClosingParen(value: string, open: number): number {
  let depth = 0;
  for (let index = open; index < value.length; index += 1) {
    if (value[index] === "(") depth += 1;
    if (value[index] === ")") {
      depth -= 1;
      if (depth === 0) return index;
    }
  }
  throw new Error(`Unbalanced parentheses in "${value}"`);
}

function substituteVars(
  value: string,
  lookup: (name: string) => string | undefined,
  trail: string[]
): string {
  let output = value;
  for (;;) {
    const start = output.indexOf("var(");
    if (start === -1) return output;
    const end = findClosingParen(output, start + 3);
    const [rawName, ...fallback] = splitTopLevel(output.slice(start + 4, end));
    const name = (rawName ?? "").trim();
    if (trail.includes(name))
      throw new Error(`Circular token reference: ${[...trail, name].join(" → ")}`);
    const found = lookup(name);
    const replacement =
      found === undefined
        ? fallback.length > 0
          ? fallback.join(", ")
          : undefined
        : substituteVars(found, lookup, [...trail, name]);
    if (replacement === undefined) throw new Error(`Unresolved token reference var(${name})`);
    output = output.slice(0, start) + replacement + output.slice(end + 1);
  }
}

type Quantity = { value: number; unit: "" | "px" };

function evaluateCalc(expression: string): Quantity | null {
  const tokens = expression.match(/-?\d*\.?\d+(?:e-?\d+)?(?:px|rem)?|[()+\-*/]/g);
  if (!tokens || tokens.join("") !== expression.replace(/\s+/g, "")) return null;
  let position = 0;
  const peek = () => tokens[position];
  const next = () => tokens[position++];
  const primary = (): Quantity => {
    const token = next();
    if (token === "(") {
      const inner = sum();
      next();
      return inner;
    }
    if (token === undefined) throw new Error("Unexpected end of calc()");
    if (token.endsWith("rem")) return { value: Number.parseFloat(token) * REM_PX, unit: "px" };
    if (token.endsWith("px")) return { value: Number.parseFloat(token), unit: "px" };
    return { value: Number.parseFloat(token), unit: "" };
  };
  const product = (): Quantity => {
    let left = primary();
    while (peek() === "*" || peek() === "/") {
      const operator = next();
      const right = primary();
      if (operator === "/" && right.unit) throw new Error("Division by a length");
      left = {
        value: operator === "*" ? left.value * right.value : left.value / right.value,
        unit: left.unit || right.unit,
      };
    }
    return left;
  };
  const sum = (): Quantity => {
    let left = product();
    while (peek() === "+" || peek() === "-") {
      const operator = next();
      const right = product();
      if (left.unit !== right.unit) throw new Error("Mixed units");
      left = {
        value: operator === "+" ? left.value + right.value : left.value - right.value,
        unit: left.unit,
      };
    }
    return left;
  };
  try {
    const result = sum();
    return position === tokens.length ? result : null;
  } catch {
    return null;
  }
}

const formatNumber = (value: number) => String(Number(value.toFixed(4)));

function resolveCalcs(value: string): string {
  let output = value;
  let searchFrom = 0;
  for (;;) {
    const start = output.indexOf("calc(", searchFrom);
    if (start === -1) return output;
    const end = findClosingParen(output, start + 4);
    const inner = resolveCalcs(output.slice(start + 5, end));
    const result = evaluateCalc(inner.trim());
    const replacement = result ? formatNumber(result.value) + result.unit : `calc(${inner})`;
    output = output.slice(0, start) + replacement + output.slice(end + 1);
    searchFrom = start + replacement.length;
  }
}

function remToPx(value: string): string {
  return value.replace(/(^|[\s,(])(-?\d*\.?\d+)rem\b/g, (_match, lead: string, amount: string) => {
    return `${lead}${formatNumber(Number.parseFloat(amount) * REM_PX)}px`;
  });
}

/** Native text accepts weights in steps of 100. 450 reads as regular on a phone. */
function nativeFontWeight(name: string, value: string): string {
  if (!name.includes("font-weight")) return value;
  const weight = Number(value);
  return Number.isNaN(weight) ? value : String(Math.round((weight - 1) / 100) * 100);
}

/** Resolves one declared value to what Uniwind can compile without `var()`. */
export function resolveValue(
  name: string,
  value: string,
  lookup: (name: string) => string | undefined
): string {
  const substituted = substituteVars(value, lookup, [name]);
  if (isColorValue(substituted)) return toHex(parseColor(substituted));
  const lengths = remToPx(resolveCalcs(substituted));
  return nativeFontWeight(name, replaceColorFunctions(lengths));
}

/** Resolves every tokens.css custom property for the dark and light themes. */
export function resolveTokens(input: ThemeInput): ResolvedToken[] {
  const source = sourceDeclarations(input.tokens);
  const context = new Map<string, string>();
  for (const css of input.context ?? []) {
    for (const [name, value] of contextDeclarations(css)) context.set(name, value);
  }
  const dark = new Map(context);
  for (const declaration of source) dark.set(declaration.name, declaration.value);
  dark.set("--user-text-scale", String(MOBILE_TEXT_SCALE));
  const light = new Map(dark);
  for (const [name, value] of lightDeclarations(input.light)) light.set(name, value);
  light.set("--user-text-scale", String(MOBILE_TEXT_SCALE));

  return source.map(({ name, origin }) => {
    const darkValue = resolveValue(name, dark.get(name) ?? "", key => dark.get(key));
    const lightValue = resolveValue(name, light.get(name) ?? "", key => light.get(key));
    return { name, origin, dark: darkValue, light: lightValue };
  });
}

const HEADER = `/* Generated by mobile/scripts/generate-theme.ts from packages/ui/src/tokens.css
   and packages/ui/src/tokens-light.css. Do not edit. Run \`make codegen\`. */`;

function block(indent: string, entries: [string, string][]): string {
  return entries.map(([name, value]) => `${indent}${name}: ${value};`).join("\n");
}

/** Renders the resolved tokens as a Uniwind theme stylesheet. */
export function renderTheme(tokens: ResolvedToken[]): string {
  const staticTheme: [string, string][] = [];
  const staticRoot: [string, string][] = [];
  const light: [string, string][] = [];
  const dark: [string, string][] = [];
  for (const token of tokens) {
    if (token.light === token.dark) {
      (token.origin === "theme" ? staticTheme : staticRoot).push([token.name, token.dark]);
    } else {
      light.push([token.name, token.light]);
      dark.push([token.name, token.dark]);
    }
  }
  return [
    HEADER,
    "",
    "@theme {",
    block("  ", staticTheme),
    "}",
    "",
    "@layer theme {",
    "  :root {",
    block("    ", staticRoot),
    "",
    "    @variant light {",
    block("      ", light),
    "    }",
    "",
    "    @variant dark {",
    block("      ", dark),
    "    }",
    "  }",
    "}",
    "",
  ].join("\n");
}

/** Builds the full theme stylesheet from the token sources. */
export function buildTheme(input: ThemeInput): string {
  return renderTheme(resolveTokens(input));
}
