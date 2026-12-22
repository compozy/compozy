import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { Image } from "expo-image";
import ImageOff from "lucide-react-native/icons/image-off";
import { useEffect, useState } from "react";
import { Pressable, View } from "react-native";

import { Icon } from "@/components/ui";
import type { AttachmentImage } from "@/data/sessions";

import { ImageViewer } from "./image-viewer";
import type { TranscriptAttachment } from "./transcript-model";

const HEIGHT = 160;
const DEFAULT_RATIO = 4 / 3;
const FILL = { width: "100%", height: "100%" } as const;

export type LoadAttachment = (attachmentId: string) => Promise<AttachmentImage>;

export interface AttachmentThumbnailProps {
  attachment: TranscriptAttachment;
  load: LoadAttachment;
  onLongPress?(): void;
}

/**
 * An image that the user sent. The tile keeps the size of the image while its bytes load. A tap
 * opens it over the whole screen.
 */
export function AttachmentThumbnail({ attachment, load, onLongPress }: AttachmentThumbnailProps) {
  const locale = useLocale();
  const [image, setImage] = useState<AttachmentImage | "failed" | null>(null);
  const [viewing, setViewing] = useState(false);
  useEffect(() => {
    let current = true;
    load(attachment.id).then(
      loaded => current && setImage(loaded),
      () => current && setImage("failed")
    );
    return () => {
      current = false;
    };
  }, [attachment.id, load]);

  const { name, width, height } = attachment;
  const label = m.mobile_transcript_image_name({ name }, { locale });
  // Very wide and very tall images keep a tile that fits the message column.
  const ratio = Math.min(1.8, Math.max(0.6, width && height ? width / height : DEFAULT_RATIO));
  const tile =
    "items-center justify-center overflow-hidden rounded-lg border border-line-soft bg-surface-2";
  const size = { height: HEIGHT, aspectRatio: ratio };
  if (image === null || image === "failed") {
    return (
      <View
        className={tile}
        style={size}
        accessible
        accessibilityRole="image"
        accessibilityLabel={
          image === "failed" ? m.mobile_transcript_image_missing({ name }, { locale }) : label
        }
      >
        {image === "failed" && <Icon icon={ImageOff} size={24} color="subtle" />}
      </View>
    );
  }
  return (
    <>
      <Pressable
        className={`${tile} active:opacity-85`}
        style={size}
        accessibilityRole="imagebutton"
        accessibilityLabel={label}
        accessibilityHint={m.mobile_transcript_image_open_hint({}, { locale })}
        onPress={() => setViewing(true)}
        onLongPress={onLongPress}
      >
        <Image source={image} style={FILL} contentFit="cover" />
      </Pressable>
      {viewing && <ImageViewer image={image} name={name} onClose={() => setViewing(false)} />}
    </>
  );
}
