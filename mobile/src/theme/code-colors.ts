/**
 * Syntax colors: the `vitesse-light` and `vitesse-dark` pair that the web colors code and diffs
 * with (`packages/ui/src/lib/code-theme.ts`). When the web changes its pair, copy the
 * `tokenColors` of the new themes here.
 */
export const CODE_COLORS = {
  light: {
    text: "#393a34",
    comment: "#a0ada0",
    punctuation: "#999999",
    keyword: "#1e754f",
    storage: "#ab5959",
    function: "#59873a",
    type: "#2e8f82",
    variable: "#b07d48",
    constant: "#a65e2b",
    property: "#998418",
    "property-quote": "#99841877",
    string: "#b56959",
    quote: "#b5695977",
    number: "#2f798a",
    regex: "#ab5e3f",
    link: "#393a3490",
    citation: "#2e808f",
    heading: "#1c6b48",
    inserted: "#22863a",
    deleted: "#b31d28",
    range: "#6f42c1",
  },
  dark: {
    text: "#dbd7caee",
    comment: "#758575dd",
    punctuation: "#666666",
    keyword: "#4d9375",
    storage: "#cb7676",
    function: "#80a665",
    type: "#5da994",
    variable: "#bd976a",
    constant: "#c99076",
    property: "#b8a965",
    "property-quote": "#b8a96577",
    string: "#c98a7d",
    quote: "#c98a7d77",
    number: "#4c9a91",
    regex: "#c4704f",
    link: "#dedcd590",
    citation: "#5d99a9",
    heading: "#4d9375",
    inserted: "#85e89d",
    deleted: "#fdaeb7",
    range: "#b392f0",
  },
} as const;

export type CodeScheme = keyof typeof CODE_COLORS;
/** What a piece of code is. Each ink has one color in each scheme. */
export type CodeInk = keyof (typeof CODE_COLORS)["light"];
