import { use, type ReactNode } from "react";
import {
  ActivityIndicator,
  Pressable,
  View,
  type ActivityIndicatorProps,
  type PressableProps,
} from "react-native";

import { cn } from "@/lib/cn";
import { useThemeColor, type ThemeColorToken } from "@/theme/use-theme-color";

import { NoticeContext } from "./notice-context";
import { Text, type TextTone, type TextVariant } from "./text";

export type ButtonVariant = "primary" | "secondary" | "destructive" | "ghost";
/** `row` has a full target and little padding, for equal buttons side by side. */
export type ButtonSize = "sm" | "row" | "md" | "lg" | "xl";

interface VariantStyle {
  container: string;
  tone: TextTone;
  /** Color of the spinner and the icon. It matches the label tone. */
  ink: ThemeColorToken;
}

// `active:` is the Uniwind pressed state of Pressable.
const VARIANTS: Record<ButtonVariant, VariantStyle> = {
  primary: {
    container: "bg-primary active:opacity-85",
    tone: "on-primary",
    ink: "primary-foreground",
  },
  secondary: {
    container: "bg-surface-2 active:bg-selected",
    tone: "default",
    ink: "foreground",
  },
  destructive: {
    container: "bg-destructive-tint active:opacity-80",
    tone: "destructive",
    ink: "destructive",
  },
  ghost: {
    container: "bg-transparent active:bg-surface-2",
    tone: "default",
    ink: "foreground",
  },
};

/** A secondary button on the fill of a notice: its own plate and an edge, in both themes. */
const SECONDARY_IN_NOTICE =
  "border border-line-strong bg-background active:opacity-70 dark:bg-line-strong";

const DISABLED_CONTAINER: Record<ButtonVariant, string> = {
  primary: "bg-surface-2",
  secondary: "bg-surface-2",
  destructive: "bg-surface-2",
  ghost: "bg-transparent",
};

const SIZES: Record<ButtonSize, string> = {
  sm: "min-h-9 px-3.5 py-1.5",
  row: "min-h-11 px-1 py-2.5",
  md: "min-h-11 px-4 py-2.5",
  lg: "min-h-13 px-6 py-3",
  xl: "min-h-14 px-4 py-3",
};

const LABEL: Record<ButtonSize, TextVariant> = {
  sm: "caption",
  row: "meta",
  md: "meta",
  lg: "callout",
  xl: "item",
};

// The small button draws at 36 pt. The slop keeps its touch target above 44 pt.
const SMALL_HIT_SLOP = { top: 6, bottom: 6, left: 4, right: 4 };

export interface ButtonInk {
  color: ThemeColorToken;
  disabled: boolean;
}

export interface ButtonProps extends Omit<PressableProps, "children" | "style"> {
  label: string;
  variant?: ButtonVariant;
  size?: ButtonSize;
  /**
   * Shows a spinner and ignores presses until it ends. In the small and row buttons the
   * spinner takes the place of the label, so the button keeps its size inside a row.
   */
  loading?: boolean;
  /** Icon before the label. The button gives it the label color of its current state. */
  leading?: (ink: ButtonInk) => ReactNode;
  className?: string;
}

/** The icon before the label, or the spinner in its place. `inPlace` puts it over the label. */
function Leading({
  icon,
  loading,
  inPlace,
  color,
}: {
  icon: ReactNode;
  loading: boolean;
  inPlace: boolean;
  color: ActivityIndicatorProps["color"];
}) {
  if (!loading) return icon;
  const spinner = <ActivityIndicator testID="button-spinner" size="small" color={color} />;
  if (!inPlace) return spinner;
  return (
    <>
      <View className="absolute inset-0 items-center justify-center">{spinner}</View>
      {icon ? <View className="opacity-0">{icon}</View> : null}
    </>
  );
}

/**
 * App button. The touch target is at least 44 pt. Loading and disabled block presses.
 * Long labels wrap, so large Dynamic Type sizes never cut the action text.
 */
export function Button({
  label,
  variant = "primary",
  size = "md",
  loading = false,
  disabled = false,
  leading,
  className,
  onPress,
  accessibilityLabel,
  ...props
}: ButtonProps) {
  const style = VARIANTS[variant];
  const inNotice = use(NoticeContext);
  const container = inNotice && variant === "secondary" ? SECONDARY_IN_NOTICE : style.container;
  const spinnerColor = useThemeColor(style.ink);
  const blocked = Boolean(disabled) && !loading;
  const inactive = blocked || loading;
  const spinnerInPlace = loading && (size === "sm" || size === "row");
  const icon = leading?.({ color: blocked ? "subtle" : style.ink, disabled: blocked });

  return (
    <Pressable
      hitSlop={size === "sm" ? SMALL_HIT_SLOP : undefined}
      {...props}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel ?? label}
      accessibilityState={{ disabled: inactive, busy: loading }}
      disabled={inactive}
      onPress={inactive ? undefined : onPress}
      className={cn(
        "flex-row items-center justify-center gap-2 rounded-pill",
        SIZES[size],
        blocked ? DISABLED_CONTAINER[variant] : container,
        className
      )}
    >
      <Leading icon={icon} loading={loading} inPlace={spinnerInPlace} color={spinnerColor} />
      <Text
        variant={LABEL[size]}
        weight="medium"
        tone={blocked ? "subtle" : style.tone}
        className={cn("shrink text-center", spinnerInPlace && "opacity-0")}
      >
        {label}
      </Text>
    </Pressable>
  );
}
