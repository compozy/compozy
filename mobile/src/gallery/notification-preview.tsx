import { Image } from "expo-image";
import { Platform, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Surface, Text } from "@/components/ui";

import appIcon from "../../assets/icon.png";

export interface PreviewNotification {
  title: string;
  /** Absent on the generic text, which has only a title. */
  body?: string;
  time: string;
  /** Android shows the channel name. iOS has no channels. */
  channel: "Needs you" | "Finished" | "Agent notices";
}

/**
 * Stands in for the lock screen of the phone, newest notification first. The system draws the real
 * one from the text that the native code sets.
 */
export function LockScreenPreview({ notifications }: { notifications: PreviewNotification[] }) {
  const insets = useSafeAreaInsets();
  return (
    <View className="flex-1 gap-8 bg-surface-2 px-3" style={{ paddingTop: insets.top }}>
      <View className="items-center pt-16">
        <Text variant="callout" tone="muted" weight="medium">
          Monday, December 21
        </Text>
        <Text variant="display" weight="bold">
          9:41
        </Text>
      </View>
      <View className="gap-2">
        {notifications.map(notification => (
          <NotificationBanner key={notification.title} {...notification} />
        ))}
      </View>
    </View>
  );
}

function NotificationBanner({ title, body, time, channel }: PreviewNotification) {
  return (
    <Surface
      variant="elevated"
      accessible
      accessibilityLabel={[title, body, time].filter(Boolean).join(", ")}
      className="flex-row items-center gap-3"
    >
      <Image source={appIcon} style={{ width: 38, height: 38, borderRadius: 9 }} />
      <View className="flex-1 gap-0.5">
        {Platform.OS === "android" && (
          <Text variant="caption" tone="muted">
            {`CompozyOS · ${channel}`}
          </Text>
        )}
        <View className="flex-row items-start gap-2">
          <Text variant="callout" weight="semibold" className="flex-1" numberOfLines={2}>
            {title}
          </Text>
          <Text variant="caption" tone="muted">
            {time}
          </Text>
        </View>
        {body && (
          <Text variant="callout" numberOfLines={4}>
            {body}
          </Text>
        )}
      </View>
    </Surface>
  );
}
