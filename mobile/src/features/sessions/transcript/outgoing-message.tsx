import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import { Button, Text, useAnnouncement } from "@/components/ui";

import { SessionImage } from "../session-image";
import { MessageBlock, MessageText } from "./user-message";

/** A prompt that is not in the transcript yet. A prompt that waits shows above the composer. */
export interface OutgoingPrompt {
  id: string;
  text: string;
  /** Local URIs of the attached images. */
  images: readonly string[];
  status: "sending" | "failed";
  missingWorktreeId?: string | null;
  awaitingRepair?: boolean;
}

/** The user's prompt between the tap on send and its place in the transcript (US-014). */
export function OutgoingMessage({
  prompt,
  onRetry,
}: {
  prompt: OutgoingPrompt;
  onRetry(id: string): void;
}) {
  const locale = useLocale();
  // A message from an earlier start of the app is not news.
  useAnnouncement(
    prompt.status === "failed" ? m.mobile_transcript_not_sent({}, { locale }) : null,
    { atMount: false }
  );
  return (
    <MessageBlock
      media={
        prompt.images.length > 0 &&
        prompt.images.map(uri => (
          <View key={uri} className="size-24 overflow-hidden rounded-lg">
            <SessionImage
              source={{ uri }}
              contentFit="cover"
              accessibilityLabel={m.mobile_transcript_image_attached({}, { locale })}
            />
          </View>
        ))
      }
      footer={
        <View className="flex-row items-center gap-2" accessibilityLiveRegion="polite">
          {prompt.status === "sending" ? (
            <Text variant="caption" tone="muted">
              {m.mobile_transcript_sending({}, { locale })}
            </Text>
          ) : (
            <>
              <Text variant="caption" tone="destructive" weight="medium">
                {m.mobile_transcript_not_sent({}, { locale })}
              </Text>
              {!prompt.awaitingRepair && (
                <Button
                  label={m.mobile_transcript_retry({}, { locale })}
                  variant="secondary"
                  size="sm"
                  onPress={() => onRetry(prompt.id)}
                />
              )}
            </>
          )}
        </View>
      }
    >
      {prompt.text !== "" && <MessageText text={prompt.text} />}
    </MessageBlock>
  );
}
