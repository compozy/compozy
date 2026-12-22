import * as m from "@compozy/i18n/messages/mobile_settings";
import { useLocale } from "@compozy/i18n/react";
import SunMoon from "lucide-react-native/icons/sun-moon";
import { Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";
import { cn } from "@/lib/cn";
import { haptic } from "@/lib/haptics";

import { APPEARANCES, type AppearanceMode } from "./appearance";

const LABEL = {
  system: m.mobile_settings_appearance_system,
  light: m.mobile_settings_appearance_light,
  dark: m.mobile_settings_appearance_dark,
} satisfies Record<AppearanceMode, unknown>;

// A segment draws at 36 pt. The slop keeps its touch target at 44 pt.
const SEGMENT_HIT_SLOP = { top: 4, bottom: 4 };

/** Settings → Appearance. The three choices stay on the screen, so one touch changes the theme. */
export function AppearanceRow({
  mode,
  onChange,
}: {
  mode: AppearanceMode;
  onChange(next: AppearanceMode): void;
}) {
  const locale = useLocale();
  return (
    <View className="px-4">
      <View className="gap-2 border-b border-line-soft pb-3.5 pt-3">
        <View className="flex-row items-center gap-3">
          <Icon icon={SunMoon} size={19} color="fg-2" />
          <Text variant="callout" className="flex-1">
            {m.mobile_settings_appearance({}, { locale })}
          </Text>
        </View>
        <View
          className="flex-row rounded-lg bg-surface-2 p-1"
          accessibilityRole="radiogroup"
          accessibilityLabel={m.mobile_settings_appearance({}, { locale })}
        >
          {APPEARANCES.map(option => {
            const selected = option === mode;
            const label = LABEL[option]({}, { locale });
            return (
              <Pressable
                key={option}
                accessibilityRole="radio"
                accessibilityLabel={label}
                accessibilityState={{ checked: selected }}
                hitSlop={SEGMENT_HIT_SLOP}
                onPress={() => {
                  if (selected) return;
                  haptic("selection");
                  onChange(option);
                }}
                className={cn(
                  "min-h-9 flex-1 items-center justify-center rounded-md px-2",
                  selected && "bg-elevated shadow-card dark:bg-selected"
                )}
              >
                <Text
                  variant="meta"
                  weight={selected ? "medium" : "normal"}
                  tone={selected ? "default" : "muted"}
                  numberOfLines={1}
                  maxFontSizeMultiplier={1.6}
                >
                  {label}
                </Text>
              </Pressable>
            );
          })}
        </View>
      </View>
    </View>
  );
}
