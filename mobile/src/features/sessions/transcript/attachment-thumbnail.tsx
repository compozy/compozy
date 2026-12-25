import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import ImageOff from "lucide-react-native/icons/image-off";
import { useState } from "react";
import { Pressable, View } from "react-native";

import { Icon, Text } from "@/components/ui";
import type { AttachmentImage } from "@/data/sessions";

import { SessionImage } from "../session-image";
import { ImageViewer } from "./image-viewer";
import type { TranscriptAttachment } from "./transcript-model";
import { useAttachmentImage } from "./use-attachment-image";

const HEIGHT = 160;
const DEFAULT_RATIO = 4 / 3;

export type LoadAttachment = (attachmentId: string) => Promise<AttachmentImage>;

export interface AttachmentThumbnailProps {
  attachment: TranscriptAttachment;
  load: LoadAttachment;
  onLongPress?(): void;
}

/**
 * An image that the user sent. The tile keeps the size of the image while its bytes load. A tap
 * opens it over the whole screen, or reads a failed one again.
 */
export function AttachmentThumbnail({ attachment, load, onLongPress }: AttachmentThumbnailProps) {
  const locale = useLocale();
  const { image, retry } = useAttachmentImage(attachment.id, load);
  const [viewing, setViewing] = useState(false);

  const { name, width, height } = attachment;
  const label = m.mobile_transcript_image_name({ name }, { locale });
  // Very wide and very tall images keep a tile that fits the message column.
  const ratio = Math.min(1.8, Math.max(0.6, width && height ? width / height : DEFAULT_RATIO));
  const tile =
    "items-center justify-center overflow-hidden rounded-lg border border-line-soft bg-surface-2";
  const size = { height: HEIGHT, aspectRatio: ratio };
  if (image === null) {
    return (
      <View
        className={tile}
        style={size}
        accessible
        accessibilityRole="image"
        accessibilityLabel={label}
      />
    );
  }
  if (image === "failed") {
    const again = m.mobile_transcript_retry({}, { locale });
    return (
      <Pressable
        className={`${tile} gap-2 active:opacity-85`}
        style={size}
        accessibilityRole="button"
        accessibilityLabel={`${m.mobile_transcript_image_missing({ name }, { locale })}. ${again}`}
        onPress={retry}
        onLongPress={onLongPress}
      >
        <Icon icon={ImageOff} size={24} color="subtle" />
        <Text variant="caption" weight="medium">
          {again}
        </Text>
      </Pressable>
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
        <SessionImage source={image} contentFit="cover" />
      </Pressable>
      {viewing && <ImageViewer image={image} name={name} onClose={() => setViewing(false)} />}
    </>
  );
}
