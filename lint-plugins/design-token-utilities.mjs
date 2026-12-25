/**
 * OXC/ESLint Plugin: Compozy design-system rules — utilities without a token.
 *
 * Tailwind drops a class it cannot resolve and reports nothing, so `bg-card-soft` or
 * `duration-quick` ships as a transparent card or a default 150 ms transition. This rule reads the
 * `@theme` blocks of `@compozy/ui` and reports a named utility that no token, no Tailwind default
 * and no `@utility` defines.
 */

import { readFileSync } from "node:fs";
import { dirname, resolve } from "node:path";
import { fileURLToPath } from "node:url";

import {
  extractStringValues,
  isTestOrStoryPath,
  normalizeFilename,
  splitClassTokens,
} from "./compozy-design-system-core-rules.mjs";

const UI_SOURCE = resolve(dirname(fileURLToPath(import.meta.url)), "../packages/ui/src");
const TOKEN_FILES = ["tokens.css", "terminal-tokens.css", "tokens-runtime.css"];

const words = value => value.split(" ");

/** Names Tailwind 4 resolves without a token of ours, per utility. */
const COLOR_KEYWORDS = words("transparent current inherit white black");
const PALETTE_RE =
  /^(?:red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|slate|gray|zinc|neutral|stone|mauve|olive|mist|taupe)-(?:50|[1-9]00|950)$/;
const LINE_STYLES = words("none solid dashed dotted double hidden");

/**
 * The utilities the rule judges: the theme namespaces each one reads (tailwindcss 4.3
 * `dist/lib.js`) and its own keywords. `sides` takes an optional side before the name.
 */
const UTILITIES = new Map([
  [
    "bg",
    {
      namespaces: ["color", "background-image"],
      names: words(
        "none auto cover contain fixed local scroll top bottom center left right repeat no-repeat repeat-x repeat-y repeat-round repeat-space"
      ),
      pattern:
        /^(?:(?:linear|radial|conic|gradient|blend|clip|origin|top|bottom|left|right)-|radial$|conic$)/,
    },
  ],
  [
    "text",
    {
      namespaces: ["color", "text"],
      names: words(
        "xs sm base lg xl left center right justify start end wrap nowrap balance pretty ellipsis clip"
      ),
      pattern: /^(?:[2-9]xl|shadow(?:-.+)?)$/,
    },
  ],
  [
    "border",
    {
      namespaces: ["color", "border-width"],
      names: [...LINE_STYLES, ...words("collapse separate")],
      pattern: /^(?:\d+$|spacing-)/,
      sides: /^(?:bs|be|[xytrblse])(?:-|$)/,
    },
  ],
  ["ring", { namespaces: ["color", "ring-width"], names: ["inset"], pattern: /^offset-/ }],
  // tw-animate-css, which tokens.css imports, owns `fill-mode-*`.
  ["fill", { namespaces: ["color", "fill"], names: ["none"], pattern: /^mode-/ }],
  ["stroke", { namespaces: ["color", "stroke", "stroke-width"], names: ["none"] }],
  ["shadow", { namespaces: ["color", "shadow"], names: words("none 2xs xs sm md lg xl 2xl") }],
  ["duration", { namespaces: ["transition-duration"], names: ["initial"] }],
]);

/** A named utility behind any variant chain: `hover:bg-card/60` gives `bg` and `card`. */
const NAMED_UTILITY_RE = new RegExp(
  `^(?:.*:)?!?(?<utility>${[...UTILITIES.keys()].join("|")})-(?<name>[a-z][a-z0-9-]*)(?:/[^\\s:]+)?!?$`
);

/** Collects `--<namespace>-<name>` declarations and `@utility <name>` names from CSS. */
function parseDesignTokens(css) {
  return {
    variables: new Set([...css.matchAll(/^\s*--([a-z0-9-]+)\s*:/gm)].map(match => match[1])),
    utilities: new Set([...css.matchAll(/^@utility\s+([a-z0-9-]+)\s*\{/gm)].map(match => match[1])),
  };
}

let cachedTokens = null;

function designTokens() {
  if (cachedTokens) return cachedTokens;
  try {
    cachedTokens = parseDesignTokens(
      TOKEN_FILES.map(file => readFileSync(resolve(UI_SOURCE, file), "utf8")).join("\n")
    );
  } catch (error) {
    throw new Error(
      `compozy-design-system: cannot read the design tokens in ${UI_SOURCE}. ` +
        "If a file moved, update lint-plugins/design-token-utilities.mjs in the same change.",
      { cause: error }
    );
  }
  return cachedTokens;
}

function resolvesToCss(utility, name, tokens) {
  const { namespaces, names, pattern, sides } = UTILITIES.get(utility);
  if (tokens.utilities.has(`${utility}-${name}`)) return true;
  const candidates = sides ? [name, name.replace(sides, "")] : [name];
  return candidates.some(
    candidate =>
      candidate === "" ||
      names.includes(candidate) ||
      pattern?.test(candidate) ||
      namespaces.some(namespace => tokens.variables.has(`${namespace}-${candidate}`)) ||
      (namespaces.includes("color") &&
        (COLOR_KEYWORDS.includes(candidate) || PALETTE_RE.test(candidate)))
  );
}

/** The utilities in a class string that generate no CSS. */
function findUnknownUtilities(value, tokens) {
  return splitClassTokens(value).filter(token => {
    const groups = NAMED_UTILITY_RE.exec(token)?.groups;
    return groups ? !resolvesToCss(groups.utility, groups.name, tokens) : false;
  });
}

/** The product surfaces that load only the `@compozy/ui` theme. Drafts are throwaway. */
function isTokenConsumerPath(filename) {
  return (
    (filename.includes("/web/src/") && !filename.includes("/web/src/drafts/")) ||
    filename.includes("/packages/ui/src/")
  );
}

export const noUnknownDesignUtility = {
  meta: {
    type: "problem",
    docs: {
      description:
        "Forbid a named color, text, shadow or duration utility that no @theme token defines. Tailwind drops it without an error.",
      recommended: false,
    },
    messages: {
      unknownUtility:
        '"{{utility}}" generates no CSS: no token in packages/ui/src/tokens.css has this name. Use a token that exists. See DESIGN.md §2 and §3.',
    },
    schema: [],
  },
  create(context) {
    const filename = normalizeFilename(context.filename || "");
    if (!isTokenConsumerPath(filename) || isTestOrStoryPath(filename)) {
      return {};
    }
    return {
      JSXAttribute(node) {
        if (!node.name || node.name.name !== "className") return;
        const unknown = new Set(
          extractStringValues(node.value).flatMap(value =>
            findUnknownUtilities(value, designTokens())
          )
        );
        for (const utility of unknown) {
          context.report({ node, messageId: "unknownUtility", data: { utility } });
        }
      },
    };
  },
};
