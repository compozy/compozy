import { View } from "react-native";

import { Icon, Text, type IconComponent } from "@/components/ui";
import type { ThemeColorToken } from "@/theme/use-theme-color";

export interface SessionMenuTriggerProps {
  icon: IconComponent;
  /** Name of the control with its state, for screen readers. */
  label: string;
  color?: ThemeColorToken;
  /** Choices in use. 0 shows no badge. */
  count?: number;
}

/** The round header button that opens a native menu. The menu takes the press. */
export function SessionMenuTrigger({ icon, label, color, count = 0 }: SessionMenuTriggerProps) {
  return (
    <View
      className="size-11 items-center justify-center"
      accessible
      accessibilityRole="button"
      accessibilityLabel={label}
    >
      <View className="size-[38px] items-center justify-center rounded-pill bg-surface-2">
        <Icon icon={icon} size={19} color={color} />
      </View>
      {count > 0 && (
        <View className="absolute right-0 top-0 h-[17px] min-w-[17px] items-center justify-center rounded-pill bg-primary px-1">
          <Text variant="count" tone="on-primary" tabular maxFontSizeMultiplier={1}>
            {count}
          </Text>
        </View>
      )}
    </View>
  );
}
