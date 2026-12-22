import type { LucideIcon } from "lucide-react-native";

import { useThemeColor, type ThemeColorToken } from "@/theme/use-theme-color";

export type IconComponent = LucideIcon;

export interface IconProps {
  /** A Lucide icon. Import it from `lucide-react-native/icons/<name>` to keep the bundle small. */
  icon: IconComponent;
  size?: number;
  color?: ThemeColorToken;
}

/**
 * A decorative glyph in a theme color. Screen readers skip it: the control or the
 * text next to it carries the meaning.
 */
export function Icon({ icon: Glyph, size = 20, color = "foreground" }: IconProps) {
  const value = useThemeColor(color);
  return (
    <Glyph
      size={size}
      color={value}
      strokeWidth={1.75}
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
    />
  );
}
