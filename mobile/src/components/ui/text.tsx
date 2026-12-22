import { Text as NativeText, type TextProps as NativeTextProps } from "react-native";

import { cn } from "@/lib/cn";

/** Type scale. Each variant maps to one `--text-*` token of `src/theme/phone.css`. */
export type TextVariant =
  /** The headline of the welcome screen. */
  | "hero"
  | "display"
  | "title"
  | "heading"
  /** The title of a list row. */
  | "item"
  | "body"
  | "callout"
  | "meta"
  | "caption"
  | "badge"
  | "count"
  | "eyebrow"
  /** Code blocks. */
  | "code"
  /** Short monospace values: counts of lines, paths, keys. */
  | "mono";

export type TextTone =
  | "default"
  /** Titles and other text that leads. */
  | "strong"
  /** One step under the default: a model name, a branch. */
  | "secondary"
  | "muted"
  | "subtle"
  | "brand"
  /** Needs you. */
  | "attn"
  | "success"
  | "warning"
  | "destructive"
  /** A merged pull request. */
  | "merged"
  /** Text on a solid signal fill, such as a count badge. */
  | "inverse"
  | "on-primary"
  | "on-destructive";

export type TextWeight = "normal" | "medium" | "semibold" | "bold";

const VARIANT_CLASS: Record<TextVariant, string> = {
  hero: "text-hero",
  display: "text-display-2xl",
  title: "text-detail-h1",
  heading: "text-heading",
  item: "text-item-title",
  body: "text-body",
  callout: "text-small-body",
  meta: "text-meta",
  caption: "text-xs",
  badge: "text-badge",
  count: "text-count",
  eyebrow: "text-eyebrow uppercase tracking-wide",
  code: "text-code-block font-mono",
  mono: "text-mono-id font-mono",
};

const DEFAULT_WEIGHT: Record<TextVariant, TextWeight> = {
  hero: "semibold",
  display: "semibold",
  title: "semibold",
  heading: "semibold",
  item: "medium",
  body: "normal",
  callout: "normal",
  meta: "normal",
  caption: "normal",
  badge: "medium",
  count: "medium",
  eyebrow: "medium",
  code: "normal",
  mono: "normal",
};

const TONE_CLASS: Record<TextTone, string> = {
  default: "text-foreground",
  strong: "text-fg-strong",
  secondary: "text-fg-2",
  muted: "text-muted-foreground",
  subtle: "text-subtle",
  brand: "text-brand-strong",
  attn: "text-attn",
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
  merged: "text-spectrum-violet",
  inverse: "text-background",
  "on-primary": "text-primary-foreground",
  "on-destructive": "text-destructive-ink",
};

const WEIGHT_CLASS: Record<TextWeight, string> = {
  normal: "font-normal",
  medium: "font-medium",
  semibold: "font-semibold",
  bold: "font-bold",
};

export interface TextProps extends NativeTextProps {
  variant?: TextVariant;
  tone?: TextTone;
  weight?: TextWeight;
  /** Digits of one width, for a time or a count that changes in place. */
  tabular?: boolean;
  className?: string;
}

const TABULAR = { fontVariant: ["tabular-nums" as const] };

/** App text: Figtree on the phone type scale. It follows Dynamic Type up to the largest size. */
export function Text({
  variant = "body",
  tone = "default",
  weight,
  tabular = false,
  className,
  style,
  ...props
}: TextProps) {
  return (
    <NativeText
      className={cn(
        variant !== "code" && variant !== "mono" && "font-sans",
        VARIANT_CLASS[variant],
        WEIGHT_CLASS[weight ?? DEFAULT_WEIGHT[variant]],
        TONE_CLASS[tone],
        className
      )}
      style={tabular ? [TABULAR, style] : style}
      {...props}
    />
  );
}
