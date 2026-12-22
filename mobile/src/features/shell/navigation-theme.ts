import { DarkTheme, DefaultTheme, type Theme } from "expo-router";
import { useMemo } from "react";
import { useUniwind } from "uniwind";

import { SANS_FONT } from "@/theme/fonts";
import { useThemeColor } from "@/theme/use-theme-color";

const FONTS: Theme["fonts"] = {
  regular: { fontFamily: SANS_FONT, fontWeight: "400" },
  medium: { fontFamily: SANS_FONT, fontWeight: "500" },
  bold: { fontFamily: SANS_FONT, fontWeight: "600" },
  heavy: { fontFamily: SANS_FONT, fontWeight: "600" },
};

/** Native headers, tab bar, and screen backgrounds in the token colors of the active theme. */
export function useNavigationTheme(): Theme {
  const { theme } = useUniwind();
  const background = useThemeColor("background");
  const card = useThemeColor("card");
  const text = useThemeColor("foreground");
  const border = useThemeColor("line");
  const notification = useThemeColor("attn");
  return useMemo(() => {
    const base = theme === "dark" ? DarkTheme : DefaultTheme;
    return {
      ...base,
      fonts: FONTS,
      colors: { primary: text, background, card, text, border, notification },
    };
  }, [theme, background, card, text, border, notification]);
}
