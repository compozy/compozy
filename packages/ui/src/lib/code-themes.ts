import vitesseDark from "@shikijs/themes/vitesse-dark";
import vitesseLight from "@shikijs/themes/vitesse-light";
import type { ThemeRegistration } from "shiki/core";

import type { CodeBlockResolvedTheme } from "./code-theme";

/**
 * Vitesse inks that miss the text contrast floor (DESIGN.md §2), each with the nearest ink of the
 * same hue that clears it on the code plate, on the canvas and on both diff tints. A quote mark is
 * text too, so its translucent ink becomes opaque.
 */
const LIGHT_INKS: Readonly<Record<string, string>> = {
  "#a0ada0": "#627162", // comment
  "#999999": "#6d6d6d", // punctuation
  "#ab5959": "#a65555", // storage, operator
  "#59873a": "#4f7733", // function
  "#2e8f82": "#27796e", // type
  "#b05a78": "#a7506f", // namespace
  "#b07d48": "#8d643a", // variable, attribute
  "#a65e2b": "#a25a27", // constant
  "#998418": "#7d6c14", // property
  "#99841877": "#7d6c14", // property quote
  "#b56959": "#a35849", // string
  "#b5695977": "#a35849", // string quote
  "#2f798a": "#2c7687", // number
  "#ab5e3f": "#a2593c", // regular expression
  "#bda437": "#7c6c24", // regular expression escape
  "#393a3490": "#696a65", // Markdown link target
  "#2e808f": "#2b7684", // Markdown quote
  "#22863a": "#207c36", // inserted
  "#e36209": "#b44e07", // changed
};

const DARK_INKS: Readonly<Record<string, string>> = {
  "#758575dd": "#859585", // comment
  "#666666": "#8c8c8c", // punctuation
  "#4d9375": "#53997a", // keyword, tag
  "#b8a96577": "#9a8b48", // property quote
  "#c98a7d77": "#b97b6e", // string quote
  "#c4704f": "#c97554", // regular expression
  "#6872ab": "#7d88c2", // regular expression class
};

function withInks(
  theme: ThemeRegistration,
  inks: Readonly<Record<string, string>>
): ThemeRegistration {
  return {
    ...theme,
    tokenColors: theme.tokenColors?.map(rule => {
      const foreground = rule.settings.foreground && inks[rule.settings.foreground.toLowerCase()];
      return foreground ? { ...rule, settings: { ...rule.settings, foreground } } : rule;
    }),
  };
}

/**
 * The Shiki themes behind the names of `COMPOZY_CODE_THEMES`. They keep the stock names, so a host
 * that resolves the bundled pair by name (the site) still finds it.
 */
export const codeThemes: Readonly<Record<CodeBlockResolvedTheme, ThemeRegistration>> = {
  light: withInks(vitesseLight, LIGHT_INKS),
  dark: withInks(vitesseDark, DARK_INKS),
};
