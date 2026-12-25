/**
 * Syntax colors: the `vitesse-light` and `vitesse-dark` pair that the web colors code and diffs
 * with, with the inks that `packages/ui/src/lib/code-themes.ts` corrects for contrast. When the
 * web changes its pair, copy the `tokenColors` of the new themes here.
 */
export const CODE_COLORS = {
  light: {
    text: "#393a34",
    comment: "#627162",
    punctuation: "#6d6d6d",
    keyword: "#1e754f",
    storage: "#a65555",
    function: "#4f7733",
    type: "#27796e",
    variable: "#8d643a",
    constant: "#a25a27",
    property: "#7d6c14",
    "property-quote": "#7d6c14",
    string: "#a35849",
    quote: "#a35849",
    number: "#2c7687",
    regex: "#a2593c",
    link: "#696a65",
    citation: "#2b7684",
    heading: "#1c6b48",
    inserted: "#207c36",
    deleted: "#b31d28",
    range: "#6f42c1",
  },
  dark: {
    text: "#dbd7caee",
    comment: "#859585",
    punctuation: "#8c8c8c",
    keyword: "#53997a",
    storage: "#cb7676",
    function: "#80a665",
    type: "#5da994",
    variable: "#bd976a",
    constant: "#c99076",
    property: "#b8a965",
    "property-quote": "#9a8b48",
    string: "#c98a7d",
    quote: "#b97b6e",
    number: "#4c9a91",
    regex: "#c97554",
    link: "#dedcd590",
    citation: "#5d99a9",
    heading: "#53997a",
    inserted: "#85e89d",
    deleted: "#fdaeb7",
    range: "#b392f0",
  },
} as const;

export type CodeScheme = keyof typeof CODE_COLORS;
/** What a piece of code is. Each ink has one color in each scheme. */
export type CodeInk = keyof (typeof CODE_COLORS)["light"];
