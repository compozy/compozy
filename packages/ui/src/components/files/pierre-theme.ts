import { registerCustomTheme } from "@pierre/diffs";

import {
  COMPOZY_CODE_THEMES,
  type CodeBlockResolvedTheme,
  type CompozyCodeThemeName,
} from "../../lib/code-theme";

/**
 * Puts our inks behind a bundled theme name. Pierre asks its custom themes first, on the main
 * thread, and sends the result to its workers, so this must run before a viewer or the pool
 * resolves a theme. The names below come only from here, so it always does.
 */
function registerCodeTheme(side: CodeBlockResolvedTheme): CompozyCodeThemeName {
  const name = COMPOZY_CODE_THEMES[side];
  registerCustomTheme(name, async () => (await import("../../lib/code-themes")).codeThemes[side]);
  return name;
}

/**
 * The Shiki pair every Pierre surface highlights with — the same pair
 * `CodeBlock` uses (`lib/code-themes.ts`). Each viewer picks a side through
 * `themeType`, resolved from the document theme.
 */
export const PIERRE_CODE_THEMES = {
  dark: registerCodeTheme("dark"),
  light: registerCodeTheme("light"),
} as const;
