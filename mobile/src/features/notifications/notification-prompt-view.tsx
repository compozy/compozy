import * as m from "@compozy/i18n/messages/mobile_notifications";
import { useLocale } from "@compozy/i18n/react";
import BellRing from "lucide-react-native/icons/bell-ring";
import { View } from "react-native";

import { Button, IconWell, Sheet, Text } from "@/components/ui";

export interface NotificationPromptViewProps {
  /** The system prompt is open. */
  requesting?: boolean;
  onAllow(): void;
  onSkip(): void;
}

/**
 * Explains notifications before the system prompt, which each phone shows only once. "Not now"
 * keeps that one prompt for later: Settings → Notifications offers it again.
 */
export function NotificationPromptView({
  requesting = false,
  onAllow,
  onSkip,
}: NotificationPromptViewProps) {
  const locale = useLocale();
  return (
    <Sheet
      footer={
        <View className="gap-3">
          <Button
            label={m.mobile_notifications_turn_on({}, { locale })}
            size="lg"
            loading={requesting}
            onPress={onAllow}
          />
          <Button
            label={m.mobile_notifications_not_now({}, { locale })}
            size="lg"
            variant="ghost"
            disabled={requesting}
            onPress={onSkip}
          />
        </View>
      }
    >
      <View className="items-center gap-5 px-6 pb-2 pt-4">
        <IconWell icon={BellRing} size={64} />
        <View className="gap-2">
          <Text variant="title" accessibilityRole="header" className="text-center">
            {m.mobile_notifications_prompt_title({}, { locale })}
          </Text>
          <Text variant="callout" tone="muted" className="text-center">
            {m.mobile_notifications_prompt_text({}, { locale })}
          </Text>
        </View>
      </View>
    </Sheet>
  );
}
