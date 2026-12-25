import type { ReactNode } from "react";
import { View } from "react-native";

import { Surface } from "./surface";
import { Text } from "./text";

export interface SectionProps {
  title: string;
  /** Short help under the group. */
  footer?: string;
  children: ReactNode;
}

/** A titled group of rows, as in a native grouped list. */
export function Section({ title, footer, children }: SectionProps) {
  return (
    <View className="gap-2">
      <Text
        variant="caption"
        tone="muted"
        weight="medium"
        className="px-1"
        accessibilityRole="header"
      >
        {title}
      </Text>
      <Surface padded={false}>{children}</Surface>
      {footer && (
        <Text variant="caption" tone="muted" className="px-1">
          {footer}
        </Text>
      )}
    </View>
  );
}
