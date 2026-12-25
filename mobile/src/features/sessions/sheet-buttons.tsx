import * as m from "@compozy/i18n/messages/mobile_session";
import { useLocale } from "@compozy/i18n/react";
import { ActivityIndicator, Pressable, View } from "react-native";

import { Text } from "@/components/ui";
import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

/** Closes a sheet without a change. It goes before the title. */
export function SheetCancel({ onPress }: { onPress(): void }) {
  const locale = useLocale();
  return (
    <Pressable
      className="min-h-11 justify-center active:opacity-60"
      accessibilityRole="button"
      onPress={onPress}
    >
      <Text variant="body" tone="muted">
        {m.mobile_session_cancel({}, { locale })}
      </Text>
    </Pressable>
  );
}

export interface SheetConfirmProps {
  label: string;
  /** Says more than the label, for example what starts. */
  accessibilityLabel?: string;
  enabled: boolean;
  busy: boolean;
  onPress(): void;
}

/** The action of a sheet. It goes after the title. */
export function SheetConfirm({
  label,
  accessibilityLabel = label,
  enabled,
  busy,
  onPress,
}: SheetConfirmProps) {
  const spinner = useThemeColor("primary-foreground");
  const on = enabled || busy;
  const blocked = !enabled || busy;
  return (
    <Pressable
      className="min-h-11 justify-center active:opacity-85"
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel}
      accessibilityState={{ disabled: blocked, busy }}
      disabled={blocked}
      onPress={onPress}
    >
      <View
        className={cn(
          "min-h-8 min-w-16 items-center justify-center rounded-pill px-3.5 py-1",
          on ? "bg-primary" : "bg-surface-2"
        )}
      >
        {busy ? (
          <ActivityIndicator size="small" color={spinner} />
        ) : (
          <Text variant="meta" weight="medium" tone={on ? "on-primary" : "subtle"}>
            {label}
          </Text>
        )}
      </View>
    </Pressable>
  );
}
