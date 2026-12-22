import * as m from "@compozy/i18n/messages/mobile_new_session";
import { useLocale } from "@compozy/i18n/react";
import { MenuView } from "@expo/ui/community/menu";
import ChevronsUpDown from "lucide-react-native/icons/chevrons-up-down";
import type { ReactNode } from "react";
import { View } from "react-native";

import { Chip, Icon, Skeleton, type IconComponent } from "@/components/ui";

export interface ChoiceChipProps {
  label: string;
  icon?: IconComponent;
  /** A mark before the text. It takes the place of `icon`. */
  leading?: ReactNode;
  value: string | null;
  choices: readonly { id: string; title: string }[];
  /** The text when there is nothing to choose. */
  emptyText?: string;
  disabled?: boolean;
  onSelect(id: string): void;
}

/** The current choice as a chip. A tap opens the native menu with every choice. */
export function ChoiceChip({
  label,
  icon,
  leading,
  value,
  choices,
  emptyText,
  disabled = false,
  onSelect,
}: ChoiceChipProps) {
  const locale = useLocale();
  const text =
    choices.find(choice => choice.id === value)?.title ??
    (choices.length === 0
      ? (emptyText ?? m.mobile_new_session_choice_none({}, { locale }))
      : m.mobile_new_session_choice_choose({}, { locale }));
  const fixed = disabled || choices.length === 0;
  const chip = (
    <View
      className="min-h-11 max-w-full justify-center"
      accessible
      accessibilityRole={fixed ? undefined : "button"}
      accessibilityLabel={label}
      accessibilityValue={{ text }}
      accessibilityState={{ disabled: fixed }}
    >
      <Chip
        label={text}
        icon={icon}
        leading={leading}
        trailing={
          fixed ? undefined : <Icon icon={ChevronsUpDown} size={13} color="muted-foreground" />
        }
      />
    </View>
  );
  if (fixed) return chip;
  return (
    <MenuView
      title={label}
      actions={choices.map(choice => ({
        id: choice.id,
        title: choice.title,
        state: choice.id === value ? ("on" as const) : ("off" as const),
      }))}
      onPressAction={({ nativeEvent }) => onSelect(nativeEvent.event)}
    >
      {chip}
    </MenuView>
  );
}

export function ChoiceChipSkeleton({ label }: { label: string }) {
  const locale = useLocale();
  return (
    <View
      className="min-h-11 justify-center"
      accessible
      accessibilityLabel={m.mobile_new_session_choice_loading({ label }, { locale })}
      accessibilityState={{ busy: true }}
    >
      <Skeleton className="h-9 w-36 rounded-pill" />
    </View>
  );
}
