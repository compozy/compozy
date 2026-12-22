import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { MenuView } from "@expo/ui/community/menu";
import Plus from "lucide-react-native/icons/plus";
import { ActivityIndicator, Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";
import { numberFormat } from "@/lib/number-format";
import { useThemeColor } from "@/theme/use-theme-color";

export type ImageSource = "camera" | "library";

export function AttachMenu({ onAttach }: { onAttach(source: ImageSource): void }) {
  const locale = useLocale();
  return (
    <MenuView
      actions={[
        {
          id: "library",
          title: m.mobile_composer_choose_photos({}, { locale }),
          image: "photo.on.rectangle",
        },
        { id: "camera", title: m.mobile_composer_take_photo({}, { locale }), image: "camera" },
      ]}
      onPressAction={({ nativeEvent }) =>
        onAttach(nativeEvent.event === "camera" ? "camera" : "library")
      }
    >
      <View
        className="size-11 items-center justify-center"
        accessible
        accessibilityRole="button"
        accessibilityLabel={m.mobile_composer_attach_image({}, { locale })}
      >
        <Icon icon={Plus} size={21} color="fg-2" />
      </View>
    </MenuView>
  );
}

export function ContextPercent({ percent }: { percent: number }) {
  const locale = useLocale();
  const text = numberFormat(locale, { style: "percent" }).format(percent / 100);
  return (
    <Text
      variant="caption"
      tone="muted"
      tabular
      numberOfLines={1}
      accessibilityLabel={m.mobile_composer_context_full({ percent: text }, { locale })}
    >
      {text}
    </Text>
  );
}

export function StopButton({ stopping, onStop }: { stopping: boolean; onStop(): void }) {
  const locale = useLocale();
  const spinner = useThemeColor("foreground");
  return (
    <Pressable
      className="size-11 items-center justify-center active:opacity-70"
      accessibilityRole="button"
      accessibilityLabel={m.mobile_composer_stop({}, { locale })}
      accessibilityState={{ busy: stopping, disabled: stopping }}
      disabled={stopping}
      onPress={onStop}
    >
      <View className="size-9 items-center justify-center rounded-pill bg-surface-2">
        {stopping ? (
          <ActivityIndicator size="small" color={spinner} />
        ) : (
          <View className="size-3 rounded-xxs bg-foreground" />
        )}
      </View>
    </Pressable>
  );
}
