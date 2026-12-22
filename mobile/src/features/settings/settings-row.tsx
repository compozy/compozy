import ChevronRight from "lucide-react-native/icons/chevron-right";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Icon, Skeleton, Text, type IconComponent } from "@/components/ui";
import { cn } from "@/lib/cn";

export interface SettingsRowProps {
  icon?: IconComponent;
  label: string;
  /** What the control does or why it is off. Only when the label cannot say it. */
  detail?: string;
  /** The current choice. It moves under the label when both do not fit on one line. */
  value?: string;
  /** A small mark before the value, such as a flag. */
  valueMark?: ReactNode;
  /** A switch or a spinner in place of the chevron. */
  trailing?: ReactNode;
  /** A row without a target is plain content. */
  onPress?(): void;
  /** The action runs, so a second press does nothing. */
  busy?: boolean;
  /** The last row of a group has no hairline. */
  last?: boolean;
}

/** One line of a settings group: glyph, name, current value, and where it leads. */
export function SettingsRow({
  icon,
  label,
  detail,
  value,
  valueMark,
  trailing,
  onPress,
  busy = false,
  last = false,
}: SettingsRowProps) {
  const content = (
    <View
      className={cn(
        "min-h-12 flex-row items-center gap-3 py-2.5",
        !last && "border-b border-line-soft"
      )}
    >
      {icon && <Icon icon={icon} size={19} color="fg-2" />}
      <View className="flex-1 flex-row flex-wrap items-center justify-between gap-x-3 gap-y-0.5">
        <View className="shrink gap-0.5">
          <Text variant="callout">{label}</Text>
          {detail && (
            <Text variant="caption" tone="muted">
              {detail}
            </Text>
          )}
        </View>
        {value && (
          <View className="shrink flex-row items-center gap-2">
            {valueMark}
            <Text variant="meta" tone="muted" className="shrink">
              {value}
            </Text>
          </View>
        )}
      </View>
      {trailing ?? (onPress && <Icon icon={ChevronRight} size={16} color="muted-foreground" />)}
    </View>
  );
  if (!onPress) return <View className="px-4">{content}</View>;
  return (
    <Pressable
      className="px-4 active:bg-surface-2"
      accessibilityRole="button"
      accessibilityLabel={[label, detail].filter(Boolean).join(", ")}
      accessibilityValue={value ? { text: value } : undefined}
      accessibilityState={{ busy, disabled: busy }}
      disabled={busy}
      onPress={onPress}
    >
      {content}
    </Pressable>
  );
}

/** Holds the place of one row while its group loads. */
export function SettingsRowSkeleton({ last = false }: { last?: boolean }) {
  return (
    <View className="px-4">
      <View
        className={cn("min-h-12 flex-row items-center gap-3", !last && "border-b border-line-soft")}
      >
        <Skeleton className="size-5" />
        <Skeleton className="h-4 w-40" />
      </View>
    </View>
  );
}
