import * as m from "@compozy/i18n/messages/mobile_ui";
import { useLocale } from "@compozy/i18n/react";
import CircleX from "lucide-react-native/icons/circle-x";
import Search from "lucide-react-native/icons/search";
import { Pressable, TextInput, View } from "react-native";

import { useThemeColor } from "@/theme/use-theme-color";

import { Icon } from "./icon";

export interface SearchFieldProps {
  value: string;
  onChangeText: (value: string) => void;
  placeholder: string;
  /** Empties the field. The button shows while there is text. */
  onClear: () => void;
  testID?: string;
}

/** The search box above a list. */
export function SearchField({
  value,
  onChangeText,
  placeholder,
  onClear,
  testID,
}: SearchFieldProps) {
  const locale = useLocale();
  const quiet = useThemeColor("muted-foreground");
  const cursor = useThemeColor("brand");
  return (
    <View className="min-h-11 flex-row items-center gap-2 rounded-field bg-surface-2 pl-3">
      <Icon icon={Search} size={17} color="muted-foreground" />
      <TextInput
        testID={testID}
        value={value}
        onChangeText={onChangeText}
        placeholder={placeholder}
        placeholderTextColor={quiet}
        selectionColor={cursor}
        accessibilityLabel={placeholder}
        accessibilityRole="search"
        autoCapitalize="none"
        autoCorrect={false}
        returnKeyType="search"
        // No line height, for the reason in `TextField`.
        className="min-h-11 flex-1 py-0 font-sans text-(length:--text-small-body) text-foreground"
      />
      {value.length > 0 && (
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={m.mobile_ui_clear_search({}, { locale })}
          onPress={onClear}
          className="size-11 items-center justify-center active:opacity-60"
        >
          <Icon icon={CircleX} size={17} color="muted-foreground" />
        </Pressable>
      )}
    </View>
  );
}
