import { View } from "react-native";

import { cn } from "@/lib/cn";

import { Text, type TextTone } from "./text";

/**
 * Signal palette (`_uiux.md`): needs-you and blocked states use warning, working and
 * healthy states use success, failures use destructive, idle and offline use muted.
 */
export type BadgeTone = "success" | "attn" | "warning" | "accent" | "destructive" | "muted";

// Only states that ask for something color their text. Healthy and idle states stay
// quiet, so a list of computers does not compete with the one that needs you.
const TONES: Record<BadgeTone, { dot: string; text: TextTone }> = {
  success: { dot: "bg-success", text: "muted" },
  attn: { dot: "bg-attn", text: "attn" },
  warning: { dot: "bg-warning", text: "warning" },
  accent: { dot: "bg-brand", text: "brand" },
  destructive: { dot: "bg-destructive", text: "destructive" },
  muted: { dot: "bg-neutral", text: "muted" },
};

export interface BadgeProps {
  label: string;
  tone?: BadgeTone;
  /** Shows the status dot before the label. */
  dot?: boolean;
  className?: string;
}

/**
 * Status text with its signal color: a toned dot beside the text, with no plate
 * (DESIGN.md status rule). The text always carries the meaning, never the color alone.
 */
export function Badge({ label, tone = "muted", dot = true, className }: BadgeProps) {
  const style = TONES[tone];
  return (
    <View
      accessible
      accessibilityLabel={label}
      className={cn("flex-row items-start gap-1.5 self-start", className)}
    >
      {dot && (
        // The empty text has the height of one line at every Dynamic Type size, so the
        // dot stays on the first line when the label wraps.
        <View className="w-1.75 items-center justify-center">
          <Text variant="meta">{"\u200B"}</Text>
          <View className={cn("absolute size-1.75 rounded-pill", style.dot)} />
        </View>
      )}
      <Text variant="meta" weight="medium" tone={style.text} className="shrink">
        {label}
      </Text>
    </View>
  );
}
