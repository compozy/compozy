import Check from "lucide-react-native/icons/check";
import type { ReactNode } from "react";
import { Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";

export interface ChoiceRowProps {
  label: string;
  /** Quiet text at the end of the row. */
  detail?: string;
  /** A mark before the label, such as the color of a label. */
  leading?: ReactNode;
  selected: boolean;
  /** `one` picks a single row of the group. `many` turns each row on or off. */
  pick?: "one" | "many";
  disabled?: boolean;
  onPress(): void;
}

/** One option of a sheet. A check marks the options that are on. */
export function ChoiceRow({
  label,
  detail,
  leading,
  selected,
  pick = "one",
  disabled = false,
  onPress,
}: ChoiceRowProps) {
  return (
    <Pressable
      className="-mx-1.5 min-h-11 flex-row items-center gap-3 rounded-lg px-1.5 py-2 active:bg-surface-2"
      accessibilityRole={pick === "one" ? "radio" : "checkbox"}
      accessibilityLabel={[label, detail].filter(Boolean).join(", ")}
      accessibilityState={{ checked: selected, disabled }}
      disabled={disabled}
      onPress={onPress}
    >
      {leading}
      <Text variant="callout" className="min-w-0 shrink">
        {label}
      </Text>
      <View className="min-w-0 flex-1 flex-row items-center justify-end gap-3">
        {detail && (
          <Text variant="meta" tone="muted" tabular className="shrink text-right">
            {detail}
          </Text>
        )}
        <View className="size-5 items-center justify-center">
          {selected && <Icon icon={Check} size={18} />}
        </View>
      </View>
    </Pressable>
  );
}
