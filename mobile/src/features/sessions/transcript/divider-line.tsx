import Activity from "lucide-react-native/icons/activity";
import Bot from "lucide-react-native/icons/bot";
import GitFork from "lucide-react-native/icons/git-fork";
import MoveRight from "lucide-react-native/icons/move-right";
import Shrink from "lucide-react-native/icons/shrink";
import { Pressable, View } from "react-native";
import Animated from "react-native-reanimated";

import { Icon, Markdown, Text, type IconComponent } from "@/components/ui";

import { Disclosure, Spinner } from "./activity-line";
import { DETAIL_ENTER } from "./tool-call-row";
import type { DividerRow } from "./transcript-rows";

const GLYPH: Record<DividerRow["icon"], IconComponent> = {
  move: MoveRight,
  compaction: Shrink,
  monitor: Activity,
  agent: Bot,
  origin: GitFork,
};

export interface DividerLineProps {
  row: Omit<DividerRow, "kind" | "key">;
  open?: boolean;
  /** Opens the detail, or the place that the line names. */
  onPress?(): void;
}

/** A line across the transcript: a move, a compaction, or the session that this one comes from. */
export function DividerLine({ row, open = false, onPress }: DividerLineProps) {
  const failed = row.tone === "error";
  const words = (
    <View className="shrink flex-row items-center gap-1.75">
      {row.busy ? (
        <Spinner size={13} />
      ) : (
        <Icon icon={GLYPH[row.icon]} size={13} color={failed ? "destructive" : "subtle"} />
      )}
      <Text variant="caption" tone={failed ? "destructive" : "muted"} className="shrink">
        {row.text}
      </Text>
      {onPress && <Disclosure open={open} />}
    </View>
  );
  const line = <View className="h-px min-w-7 flex-1 bg-line-soft" />;
  const layout = "min-h-11 flex-row items-center gap-3";
  return (
    <View>
      {onPress ? (
        <Pressable
          className={`${layout} active:opacity-60`}
          accessibilityRole="button"
          accessibilityLabel={row.text}
          accessibilityState={row.detail ? { expanded: open } : undefined}
          onPress={onPress}
        >
          {line}
          {words}
          {line}
        </Pressable>
      ) : (
        <View
          className={layout}
          accessible
          accessibilityLabel={row.text}
          accessibilityLiveRegion={row.busy ? "polite" : "none"}
        >
          {line}
          {words}
          {line}
        </View>
      )}
      {open && row.detail && (
        <Animated.View
          entering={DETAIL_ENTER}
          className="rounded-lg border border-line bg-card px-3.5 py-3"
        >
          <Markdown>{row.detail}</Markdown>
        </Animated.View>
      )}
    </View>
  );
}
