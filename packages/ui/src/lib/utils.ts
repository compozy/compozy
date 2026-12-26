import { clsx, type ClassValue } from "clsx";
import { extendTailwindMerge } from "tailwind-merge";
import {
  containerScale,
  fontSizeClasses,
  radiusScale,
  sizingScale,
} from "./font-size-classes.generated";

// The class list is generated from the `--text-*` theme tokens in
// packages/ui/src/tokens.css and packages/site/app/global.css, because
// tailwind-merge otherwise reads those utilities as text colors and drops them
// when a color utility sits in the same cn() call. Keep it generated: a
// hand-maintained list silently rots the moment a token is added.
const customTwMerge = extendTailwindMerge({
  extend: {
    // Project radius tokens (`rounded-pill`, `rounded-icon-well`, …) conflict with
    // each other and with Tailwind's own radius names, like the defaults do.
    // Named sizing and container tokens (`h-button-default`, `min-w-search-input`)
    // likewise, so a caller's `min-w-0` or `w-full` replaces the primitive's.
    theme: {
      radius: [...radiusScale],
      spacing: [...sizingScale],
      container: [...containerScale],
    },
    classGroups: {
      // A nested sheet replaces the dialog's z-50 regardless of CSS emission order.
      z: [{ z: ["sheet"] }],
      // The named motion tiers (`duration-fast`, …), so a caller's duration
      // replaces the primitive's. utils.test.ts holds the list to the tokens.
      duration: [{ duration: ["fast", "base", "slow", "shell-fast", "shell-base", "shell-slow"] }],
      "font-size": [...fontSizeClasses],
    },
  },
});

export function cn(...inputs: ClassValue[]) {
  return customTwMerge(clsx(inputs));
}
