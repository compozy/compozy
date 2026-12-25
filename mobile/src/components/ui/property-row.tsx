import ChevronRight from "lucide-react-native/icons/chevron-right";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Icon, type IconComponent } from "./icon";
import { Text } from "./text";

export interface PropertyRowProps {
  icon: IconComponent;
  label: string;
  value?: string;
  /** Marks, chips, or a glyph beside the value. */
  children?: ReactNode;
  /** Opens the editor of the property. The row then shows a chevron. */
  onPress?: () => void;
  testID?: string;
}

/** One fact about a session: its name at the start, its value at the end. */
export function PropertyRow({ icon, label, value, children, onPress, testID }: PropertyRowProps) {
  const content = (
    <>
      <Icon icon={icon} size={17} color="muted-foreground" />
      <Text variant="meta" tone="muted">
        {label}
      </Text>
      <View className="ml-auto min-w-0 shrink flex-row items-center justify-end gap-1.5">
        {children}
        {value !== undefined && (
          <Text variant="meta" tabular numberOfLines={1} className="shrink text-right">
            {value}
          </Text>
        )}
      </View>
      {onPress && <Icon icon={ChevronRight} size={16} color="muted-foreground" />}
    </>
  );
  if (!onPress) {
    return (
      <View testID={testID} className="min-h-10 flex-row items-center gap-2.75 py-1">
        {content}
      </View>
    );
  }
  return (
    <Pressable
      testID={testID}
      accessibilityRole="button"
      accessibilityLabel={value === undefined ? label : `${label}, ${value}`}
      onPress={onPress}
      className="min-h-11 flex-row items-center gap-2.75 py-1 active:opacity-60"
    >
      {content}
    </Pressable>
  );
}
