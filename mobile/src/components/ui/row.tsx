import ChevronRight from "lucide-react-native/icons/chevron-right";
import type { ReactNode } from "react";
import { Pressable, View, type PressableProps } from "react-native";

import { cn } from "@/lib/cn";

import { Icon } from "./icon";
import { Text, type TextTone } from "./text";

export interface RowProps extends Omit<PressableProps, "children" | "style"> {
  title: string;
  /** Second line under the title. */
  subtitle?: string;
  subtitleTone?: TextTone;
  titleTone?: TextTone;
  /** Keeps the title on one line and cuts its middle. For emails and other long identifiers. */
  truncateTitle?: boolean;
  /** Icon or avatar before the text. */
  leading?: ReactNode;
  /** Badge, value, or switch after the text. */
  trailing?: ReactNode;
  /** Shows a disclosure chevron. Use it when the row opens another screen. */
  chevron?: boolean;
  /** Draws the hairline under the row. Turn it off on the last row of a group. */
  divider?: boolean;
  className?: string;
}

/**
 * A list row with leading and trailing slots. It renders as a button only when it
 * has `onPress`; otherwise it is plain content.
 */
export function Row({
  title,
  subtitle,
  subtitleTone = "muted",
  titleTone = "default",
  truncateTitle = false,
  leading,
  trailing,
  chevron = false,
  divider = true,
  className,
  onPress,
  accessibilityLabel,
  ...props
}: RowProps) {
  const content = (
    <>
      {leading && <View className="items-center justify-center">{leading}</View>}
      <View
        className={cn(
          "min-h-12 flex-1 flex-row items-center gap-3 py-2.5",
          divider && "border-b border-line-soft"
        )}
      >
        <View className="flex-1 gap-0.5">
          <Text
            variant="callout"
            tone={titleTone}
            numberOfLines={truncateTitle ? 1 : 2}
            ellipsizeMode={truncateTitle ? "middle" : "tail"}
          >
            {title}
          </Text>
          {subtitle && (
            <Text variant="meta" tone={subtitleTone}>
              {subtitle}
            </Text>
          )}
        </View>
        {trailing}
        {chevron && <Icon icon={ChevronRight} size={16} color="muted-foreground" />}
      </View>
    </>
  );

  if (!onPress) {
    return <View className={cn("flex-row items-center gap-3 px-4", className)}>{content}</View>;
  }
  return (
    <Pressable
      {...props}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? [title, subtitle].filter(Boolean).join(", ")}
      onPress={onPress}
      className={cn("flex-row items-center gap-3 px-4 active:bg-surface-2", className)}
    >
      {content}
    </Pressable>
  );
}
