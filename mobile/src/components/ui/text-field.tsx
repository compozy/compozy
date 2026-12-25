import { TextInput, View, type TextInputProps } from "react-native";

import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

import { Text } from "./text";
import { useAnnouncement } from "./use-announcement";

export interface TextFieldProps extends Omit<TextInputProps, "style" | "editable"> {
  label: string;
  /** Replaces the hint and turns the border red. Screen readers announce it. */
  error?: string | null;
  hint?: string;
  disabled?: boolean;
  /** Extra classes for the input, for example wide digits in a code field. */
  inputClassName?: string;
}

/**
 * A one-line text input with its label, hint, and error. The size has no line height: iOS puts the
 * extra space above the text of a one-line input and cuts the letters that go below the line.
 */
export function TextField({
  label,
  error,
  hint,
  disabled = false,
  inputClassName,
  ...props
}: TextFieldProps) {
  const placeholder = useThemeColor("subtle");
  const cursor = useThemeColor("brand");
  const help = error ?? hint;
  useAnnouncement(error);
  return (
    <View className="gap-2">
      <Text variant="meta" tone="muted" weight="medium" className="px-1">
        {label}
      </Text>
      <TextInput
        placeholderTextColor={placeholder}
        selectionColor={cursor}
        {...props}
        editable={!disabled}
        accessibilityLabel={label}
        accessibilityHint={hint}
        accessibilityState={{ disabled }}
        className={cn(
          "min-h-13 rounded-xl border bg-card px-4 py-3 font-sans text-(length:--text-body) text-foreground",
          error ? "border-destructive" : "border-line-strong",
          disabled && "opacity-60",
          inputClassName
        )}
      />
      {help && (
        <Text
          variant="meta"
          tone={error ? "destructive" : "muted"}
          accessibilityRole={error ? "alert" : undefined}
          accessibilityLiveRegion={error ? "polite" : "none"}
          className="px-1"
        >
          {help}
        </Text>
      )}
    </View>
  );
}
