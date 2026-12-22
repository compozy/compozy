import ChevronRight from "lucide-react-native/icons/chevron-right";
import LoaderCircle from "lucide-react-native/icons/loader-circle";
import { useEffect, type ReactNode } from "react";
import { Pressable, View } from "react-native";
import Animated, {
  cancelAnimation,
  Easing,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withRepeat,
  withTiming,
} from "react-native-reanimated";

import { Icon, Text, type IconComponent, type TextTone } from "@/components/ui";
import type { ThemeColorToken } from "@/theme/use-theme-color";

// `--duration-base` and `--ease-out` of the shared tokens.
const TURN = { duration: 180, easing: Easing.bezier(0.22, 1, 0.36, 1) };
const SPIN = { duration: 1_000, easing: Easing.linear };

/** The line draws at 32 pt, so lines in a row stay close. The slop completes the touch target. */
const HIT_SLOP = { top: 6, bottom: 6 };

/** The mark of work in progress. It stands still under Reduce Motion. */
export function Spinner({ size = 15 }: { size?: number }) {
  const reduceMotion = useReducedMotion();
  const turn = useSharedValue(0);

  useEffect(() => {
    if (reduceMotion) return;
    turn.value = 0;
    turn.value = withRepeat(withTiming(360, SPIN), -1);
    return () => cancelAnimation(turn);
  }, [reduceMotion, turn]);

  const spin = useAnimatedStyle(() => ({ transform: [{ rotate: `${turn.value}deg` }] }));
  return (
    <Animated.View style={[{ width: size, height: size }, spin]}>
      <Icon icon={LoaderCircle} size={size} color="fg-2" />
    </Animated.View>
  );
}

/** Points right on a closed line, and down on an open one. */
export function Disclosure({ open }: { open: boolean }) {
  const reduceMotion = useReducedMotion();
  const angle = useSharedValue(open ? 90 : 0);

  useEffect(() => {
    const target = open ? 90 : 0;
    angle.value = reduceMotion ? target : withTiming(target, TURN);
  }, [angle, open, reduceMotion]);

  const turned = useAnimatedStyle(() => ({ transform: [{ rotate: `${angle.value}deg` }] }));
  return (
    <Animated.View style={turned}>
      <Icon icon={ChevronRight} size={14} color="subtle" />
    </Animated.View>
  );
}

export interface ActivityLineProps {
  icon: IconComponent;
  iconColor?: ThemeColorToken;
  /** The work runs now: a spinner takes the place of the icon. */
  live?: boolean;
  label: string;
  tone?: TextTone;
  /** A command or a file after the label, as inline code. */
  code?: string | null;
  /** Plain words after the label. */
  detail?: string | null;
  /** Counts, faces, or an outcome at the right edge. */
  trailing?: ReactNode;
  /** Omit both for a line that has nothing behind it. */
  open?: boolean;
  onToggle?(): void;
  accessibilityLabel?: string;
}

/** One quiet line for something that the agent did. A tap opens what is behind it. */
export function ActivityLine({
  icon,
  iconColor = "muted-foreground",
  live = false,
  label,
  tone = "muted",
  code,
  detail,
  trailing,
  open,
  onToggle,
  accessibilityLabel,
}: ActivityLineProps) {
  const spoken = accessibilityLabel ?? [label, code, detail].filter(Boolean).join(" ");
  const content = (
    <>
      {live ? <Spinner /> : <Icon icon={icon} size={15} color={iconColor} />}
      <View className="shrink flex-row items-center gap-1.5">
        <Text
          variant="meta"
          tone={live ? "secondary" : tone}
          numberOfLines={1}
          // A long command gives up its end before the verb does.
          className={code ? "shrink-0" : "shrink"}
        >
          {label}
          {detail ? ` ${detail}` : null}
        </Text>
        {code ? (
          <View className="shrink rounded-xs bg-code-bg px-1.25">
            <Text variant="mono" tone="secondary" numberOfLines={1}>
              {code}
            </Text>
          </View>
        ) : null}
      </View>
      {onToggle && <Disclosure open={open ?? false} />}
      {trailing ? <View className="ml-auto shrink-0 pl-1.5">{trailing}</View> : null}
    </>
  );
  if (!onToggle) {
    return (
      <View
        className="min-h-8 flex-row items-center gap-2.25"
        accessible
        accessibilityLabel={spoken}
      >
        {content}
      </View>
    );
  }
  return (
    <Pressable
      className="min-h-8 flex-row items-center gap-2.25 active:opacity-60"
      hitSlop={HIT_SLOP}
      accessibilityRole="button"
      accessibilityLabel={spoken}
      accessibilityState={{ expanded: open ?? false, busy: live }}
      onPress={onToggle}
    >
      {content}
    </Pressable>
  );
}
