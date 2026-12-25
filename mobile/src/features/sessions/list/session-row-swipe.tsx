import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";
import ReanimatedSwipeable, {
  type SwipeableMethods,
} from "react-native-gesture-handler/ReanimatedSwipeable";

import { Icon, Text } from "@/components/ui";
import { cn } from "@/lib/cn";

import { SESSION_ACTION_ICON } from "./session-action-icons";
import type { SessionAction, SessionMenuItem, SessionSwipes } from "./session-menu";

/** The swipe shows one word. The menu has the full label. */
function swipeLabel({ action, label }: SessionMenuItem, locale: Locale): string {
  switch (action) {
    case "mark-seen":
      return m.mobile_list_swipe_seen({}, { locale });
    case "pin":
      return m.mobile_list_swipe_pin({}, { locale });
    case "stop":
      return m.mobile_list_swipe_stop({}, { locale });
    case "archive":
      return m.mobile_list_swipe_archive({}, { locale });
    default:
      return label;
  }
}

export interface SessionRowSwipeProps {
  swipes: SessionSwipes;
  onAction(action: SessionAction): void;
  children: ReactNode;
}

/**
 * Swipe actions of a row. The swipe only shows the buttons, and the tap acts, so a swipe by mistake
 * never stops a session. Screen readers get the same verbs from the row.
 */
export function SessionRowSwipe({ swipes, onAction, children }: SessionRowSwipeProps) {
  const { leading, trailing } = swipes;
  const buttons = (items: readonly SessionMenuItem[], methods: SwipeableMethods) => (
    <View className="flex-row">
      {items.map(item => (
        <SwipeButton
          key={item.action}
          item={item}
          onPress={() => {
            methods.close();
            onAction(item.action);
          }}
        />
      ))}
    </View>
  );
  return (
    <ReanimatedSwipeable
      enabled={leading.length > 0 || trailing.length > 0}
      friction={1.5}
      overshootLeft={false}
      overshootRight={false}
      renderLeftActions={
        leading.length > 0
          ? (_progress, _translation, methods) => buttons(leading, methods)
          : undefined
      }
      renderRightActions={
        trailing.length > 0
          ? (_progress, _translation, methods) => buttons(trailing, methods)
          : undefined
      }
    >
      {children}
    </ReanimatedSwipeable>
  );
}

function SwipeButton({ item, onPress }: { item: SessionMenuItem; onPress(): void }) {
  const locale = useLocale();
  const destructive = item.destructive === true;
  return (
    <Pressable
      className={cn(
        "w-20 items-center justify-center gap-1 active:opacity-70",
        destructive ? "bg-destructive-tint" : "bg-surface-2"
      )}
      accessibilityElementsHidden
      importantForAccessibility="no-hide-descendants"
      onPress={onPress}
    >
      <Icon
        icon={SESSION_ACTION_ICON[item.action]}
        size={18}
        color={destructive ? "destructive" : "foreground"}
      />
      <Text
        variant="badge"
        tone={destructive ? "destructive" : "default"}
        numberOfLines={1}
        maxFontSizeMultiplier={1.4}
      >
        {swipeLabel(item, locale)}
      </Text>
    </Pressable>
  );
}
