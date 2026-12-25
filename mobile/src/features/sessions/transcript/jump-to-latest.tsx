import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import ArrowDown from "lucide-react-native/icons/arrow-down";
import { Pressable, View } from "react-native";
import Animated, { FadeInDown, FadeOutDown } from "react-native-reanimated";

import { Icon, Text } from "@/components/ui";

import { countText, type CountMessages } from "./messages";

const MOST = 99;

const NEW_MESSAGES: CountMessages = {
  one: m.mobile_transcript_jump_to_latest_new_one,
  other: m.mobile_transcript_jump_to_latest_new_other,
};

/** Brings a reader who scrolled up back to the newest row. It counts the messages below. */
export function JumpToLatest({ unread, onPress }: { unread: number; onPress(): void }) {
  const locale = useLocale();
  const label = m.mobile_transcript_jump_to_latest({}, { locale });
  return (
    <Animated.View
      // `--duration-base` and `--duration-fast`. Reanimated drops both under Reduce Motion.
      entering={FadeInDown.duration(180)}
      exiting={FadeOutDown.duration(120)}
      style={{ position: "absolute", left: 0, right: 0, bottom: 12, alignItems: "center" }}
      pointerEvents="box-none"
    >
      <Pressable
        className="min-h-11 flex-row items-center gap-1.75 rounded-pill border border-line bg-elevated px-4 shadow-card active:bg-surface-2"
        accessibilityRole="button"
        accessibilityLabel={unread > 0 ? countText(NEW_MESSAGES, unread, locale) : label}
        onPress={onPress}
      >
        <Icon icon={ArrowDown} size={16} />
        <Text variant="meta" weight="medium">
          {label}
        </Text>
        {unread > 0 && (
          <View className="min-w-5.5 items-center rounded-pill bg-fg-strong px-1.75 py-0.5">
            <Text variant="count" tone="inverse" tabular>
              {unread > MOST ? `${MOST}+` : unread}
            </Text>
          </View>
        )}
      </Pressable>
    </Animated.View>
  );
}
