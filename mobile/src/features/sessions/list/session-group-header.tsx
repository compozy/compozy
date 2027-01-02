import type { Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import Bot from "lucide-react-native/icons/bot";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import Monitor from "lucide-react-native/icons/monitor";
import { useEffect } from "react";
import { Pressable, View } from "react-native";
import Animated, {
  Easing,
  useAnimatedStyle,
  useSharedValue,
  withTiming,
} from "react-native-reanimated";

import { Icon, StateGlyph, Text } from "@/components/ui";
import { cn } from "@/lib/cn";

import type { SectionHeaderItem } from "./session-list-items";
import { belowLabel } from "./session-row-model";

const FOLD = { duration: 180, easing: Easing.bezier(0.4, 0, 0.2, 1) } as const;

/** "Working, 3", with the state that a folded group hides. */
function headerLabel({ section, open }: SectionHeaderItem, locale: Locale): string {
  const { title, count, signal } = section;
  return [title, count > 0 ? count : null, open === false && signal && belowLabel(signal, locale)]
    .filter(part => part !== null && part !== false)
    .join(", ");
}

function Chevron({ open }: { open: boolean }) {
  const turn = useSharedValue(open ? 0 : -90);
  useEffect(() => {
    turn.value = withTiming(open ? 0 : -90, FOLD);
  }, [open, turn]);
  const style = useAnimatedStyle(() => ({ transform: [{ rotate: `${turn.value}deg` }] }));
  return (
    <Animated.View style={style} className="ml-auto">
      <Icon icon={ChevronDown} size={15} color="muted-foreground" />
    </Animated.View>
  );
}

export interface SessionGroupHeaderProps {
  item: SectionHeaderItem;
  onToggle?(): void;
}

/** The line above a group of threads. A press folds the group, and the line then keeps its state. */
export function SessionGroupHeader({ item, onToggle }: SessionGroupHeaderProps) {
  const locale = useLocale();
  const { section, open } = item;
  const { kind, title, color, count, signal } = section;
  const computer = kind === "computer";
  const content = (
    <>
      {computer && <Icon icon={Monitor} size={15} color="fg-2" />}
      {kind === "agents" && <Icon icon={Bot} size={15} color="muted-foreground" />}
      {color && <View className="size-2 rounded-pill" style={{ backgroundColor: color }} />}
      <Text
        variant={computer ? "meta" : "caption"}
        weight="medium"
        tone={computer ? "default" : "muted"}
        numberOfLines={1}
        className="shrink"
      >
        {title}
      </Text>
      {/* A group with only always-on agents has no row to count. */}
      {count > 0 && (
        <Text variant="caption" tone="muted" tabular className="opacity-85">
          {count}
        </Text>
      )}
      {open === false && signal && <StateGlyph state={signal} size={12} />}
    </>
  );
  const shape = cn("min-h-11 flex-row items-center gap-1.75 px-4", computer && "mt-1.5");
  if (open === null) {
    return (
      <View
        className={shape}
        accessible
        accessibilityRole="header"
        accessibilityLabel={headerLabel(item, locale)}
      >
        {content}
      </View>
    );
  }
  return (
    <Pressable
      className={cn(shape, "active:bg-surface-2")}
      accessibilityRole="button"
      accessibilityLabel={headerLabel(item, locale)}
      accessibilityState={{ expanded: open }}
      onPress={onToggle}
    >
      {content}
      <Chevron open={open} />
    </Pressable>
  );
}
