import type { ReactNode } from "react";
import { View } from "react-native";

import { Text } from "./text";

export interface SectionHeaderProps {
  title: string;
  count?: number;
  /** A small control at the end, such as a collapse button. */
  action?: ReactNode;
}

/** The quiet line above a group of rows. */
export function SectionHeader({ title, count, action }: SectionHeaderProps) {
  return (
    <View className="flex-row items-center gap-1.75 px-4 pb-1.25 pt-4">
      <View
        accessible
        accessibilityRole="header"
        accessibilityLabel={count === undefined ? title : `${title}, ${count}`}
        className="shrink flex-row items-center gap-1.75"
      >
        <Text variant="caption" weight="medium" tone="muted" numberOfLines={1} className="shrink">
          {title}
        </Text>
        {count !== undefined && (
          <Text variant="caption" tone="muted" tabular className="opacity-85">
            {count}
          </Text>
        )}
      </View>
      {action && <View className="ml-auto">{action}</View>}
    </View>
  );
}
