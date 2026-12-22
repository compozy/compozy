import { useCSSVariable } from "uniwind";

/**
 * Color tokens that native props need as values (icon tint, spinner, switch track).
 * Class names cover every other use.
 */
export type ThemeColorToken =
  | "foreground"
  | "fg-strong"
  | "fg-2"
  | "muted-foreground"
  | "subtle"
  | "indicator"
  | "background"
  | "card"
  | "line"
  | "line-soft"
  | "line-strong"
  | "surface-2"
  | "brand"
  | "brand-strong"
  | "attn"
  | "attn-tint"
  | "well-ink"
  | "knob"
  | "brand-ink"
  | "primary"
  | "primary-foreground"
  | "success"
  | "info"
  | "spectrum-violet"
  | "warning"
  | "destructive"
  | "destructive-ink";

/** Reads a generated color token for the active light or dark theme. */
export function useThemeColor(token: ThemeColorToken): string {
  const value = useCSSVariable(`--color-${token}`);
  return typeof value === "string" ? value : "";
}
