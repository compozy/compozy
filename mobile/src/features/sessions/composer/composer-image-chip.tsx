import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { Image } from "expo-image";
import RotateCw from "lucide-react-native/icons/rotate-cw";
import X from "lucide-react-native/icons/x";
import { ActivityIndicator, Pressable, View } from "react-native";

import { Icon } from "@/components/ui";
import { useThemeColor } from "@/theme/use-theme-color";

import type { ComposerImage } from "./composer-store";

/** An attached image before it is sent, with its upload state. */
export function ComposerImageChip({
  image,
  onRemove,
  onRetry,
}: {
  image: ComposerImage;
  onRemove(): void;
  onRetry(): void;
}) {
  const locale = useLocale();
  const spinner = useThemeColor("foreground");
  const uploading = image.status === "preparing" || image.status === "uploading";
  return (
    // The remove control sits on the corner, so the chip keeps space for it.
    <View className="pr-2 pt-2">
      <View className="size-18 overflow-hidden rounded-lg border border-line-soft bg-surface-2">
        <Image
          source={{ uri: image.uri }}
          style={{ width: "100%", height: "100%" }}
          contentFit="cover"
          accessibilityLabel={
            uploading
              ? m.mobile_composer_image_uploading({}, { locale })
              : m.mobile_composer_image_attached({}, { locale })
          }
        />
        {uploading && (
          <View className="absolute inset-0 items-center justify-center bg-overlay-scrim">
            <View className="size-9 items-center justify-center rounded-pill bg-elevated">
              <ActivityIndicator size="small" color={spinner} />
            </View>
          </View>
        )}
        {image.status === "failed" && (
          <Pressable
            className="absolute inset-0 items-center justify-center bg-overlay-scrim"
            accessibilityRole="button"
            accessibilityLabel={m.mobile_composer_image_upload_again({}, { locale })}
            onPress={onRetry}
          >
            <View className="size-9 items-center justify-center rounded-pill bg-elevated">
              <Icon icon={RotateCw} size={18} color="destructive" />
            </View>
          </Pressable>
        )}
      </View>
      <Pressable
        className="absolute right-0 top-0 size-6 items-center justify-center rounded-pill border border-line bg-elevated"
        hitSlop={10}
        accessibilityRole="button"
        accessibilityLabel={m.mobile_composer_image_remove({}, { locale })}
        onPress={onRemove}
      >
        <Icon icon={X} size={13} />
      </Pressable>
    </View>
  );
}
