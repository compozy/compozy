import { Pressable, View } from "react-native";

import { cn } from "@/lib/cn";
import type { ThemeColorToken } from "@/theme/use-theme-color";

import { Icon, type IconComponent } from "./icon";

export interface IconButtonProps {
  icon: IconComponent;
  /** What the button does. The glyph has no text, so screen readers need it. */
  label: string;
  onPress: () => void;
  /** `filled` sits on a round plate, as in a screen header. */
  variant?: "plain" | "filled";
  color?: ThemeColorToken;
  /** Size of the glyph. The default fits a screen header; a row of quiet actions uses less. */
  iconSize?: number;
  disabled?: boolean;
  testID?: string;
}

/** A button with only a glyph. It draws at 38 pt inside a 44 pt target. */
export function IconButton({
  icon,
  label,
  onPress,
  variant = "plain",
  color = "foreground",
  iconSize = variant === "filled" ? 19 : 21,
  disabled = false,
  testID,
}: IconButtonProps) {
  return (
    <Pressable
      testID={testID}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityState={{ disabled }}
      disabled={disabled}
      onPress={onPress}
      className="size-11 items-center justify-center active:opacity-60"
    >
      <View
        className={cn(
          "size-9.5 items-center justify-center rounded-pill",
          variant === "filled" && "bg-surface-2"
        )}
      >
        <Icon icon={icon} size={iconSize} color={disabled ? "subtle" : color} />
      </View>
    </Pressable>
  );
}
