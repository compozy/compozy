import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import Quote from "lucide-react-native/icons/quote";
import X from "lucide-react-native/icons/x";
import { Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";

/** The field holds a queued message, and not the next one. */
export function ComposerEditing({ onCancel }: { onCancel(): void }) {
  const locale = useLocale();
  return (
    <View className="flex-row items-center border-b border-line-soft pl-3.5">
      <Text variant="meta" tone="muted" weight="medium" numberOfLines={1} className="flex-1">
        {m.mobile_composer_editing_queued({}, { locale })}
      </Text>
      <Pressable
        className="size-11 items-center justify-center active:opacity-60"
        accessibilityRole="button"
        accessibilityLabel={m.mobile_composer_cancel_edit({}, { locale })}
        onPress={onCancel}
      >
        <Icon icon={X} size={15} color="muted-foreground" />
      </Pressable>
    </View>
  );
}

/** The part of the transcript that goes with the message. */
export function ComposerQuote({ text, onRemove }: { text: string; onRemove(): void }) {
  const locale = useLocale();
  return (
    <View className="mx-2 mt-2 flex-row items-center rounded-lg bg-surface-2 pl-3">
      <View
        className="flex-1 flex-row items-center gap-2.5 py-2"
        accessible
        accessibilityLabel={m.mobile_composer_quote({ text }, { locale })}
      >
        <Icon icon={Quote} size={15} color="muted-foreground" />
        <Text variant="meta" tone="muted" numberOfLines={2} className="flex-1">
          {text}
        </Text>
      </View>
      <Pressable
        className="size-11 items-center justify-center active:opacity-60"
        accessibilityRole="button"
        accessibilityLabel={m.mobile_composer_quote_remove({}, { locale })}
        onPress={onRemove}
      >
        <Icon icon={X} size={15} color="muted-foreground" />
      </Pressable>
    </View>
  );
}
