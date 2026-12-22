import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import CornerDownRight from "lucide-react-native/icons/corner-down-right";
import FileText from "lucide-react-native/icons/file-text";
import { useState, type ReactNode } from "react";
import { Pressable, useWindowDimensions, View, type AccessibilityActionEvent } from "react-native";
import Animated from "react-native-reanimated";

import { Icon, Text } from "@/components/ui";
import { cn } from "@/lib/cn";
import { haptic } from "@/lib/haptics";

import { AttachmentThumbnail, type LoadAttachment } from "./attachment-thumbnail";
import { steerText } from "./event-model";
import { MessageActions } from "./message-actions";
import { DETAIL_ENTER } from "./tool-call-row";
import type { UserRow } from "./transcript-rows";

/** About seven lines at the normal text size. A longer message starts cut. */
const CLAMP_HEIGHT = 182;

/** The user's side of the transcript: images above the text, and a status below it. */
export function MessageBlock({
  children,
  media,
  footer,
}: {
  children?: ReactNode;
  media?: ReactNode;
  footer?: ReactNode;
}) {
  return (
    <View className="items-end gap-1.5">
      {/* An inset, not a percentage. A share of the width ends between two pixels, so the text
          wraps at one width and draws at the next pixel, with an empty line below it. */}
      <View className="items-end gap-1.5 self-stretch pl-15">
        {media ? <View className="flex-row flex-wrap justify-end gap-2">{media}</View> : null}
        {children ? (
          <View className="overflow-hidden rounded-xl bg-chat-fill-user">{children}</View>
        ) : null}
      </View>
      {footer}
    </View>
  );
}

/** The text of a bubble. A long one starts cut and opens with "Show more". */
export function MessageText({ text }: { text: string }) {
  const locale = useLocale();
  const { fontScale } = useWindowDimensions();
  const [height, setHeight] = useState(0);
  const [open, setOpen] = useState(false);
  const limit = CLAMP_HEIGHT * fontScale;
  const long = height > limit;
  return (
    <>
      <View className="px-3.75 py-2">
        {/* With "hidden", the layout gives the limit to the text, and the text then reports the
            limit as its height. "scroll" measures the full text. A plain view does not scroll. */}
        <View style={open ? undefined : { maxHeight: limit, overflow: "scroll" }}>
          <View className="shrink-0" onLayout={event => setHeight(event.nativeEvent.layout.height)}>
            <Text variant="body">{text}</Text>
          </View>
        </View>
      </View>
      {long && (
        <Pressable
          className="min-h-11 justify-center border-t border-line-soft px-3.75 active:opacity-60"
          accessibilityRole="button"
          onPress={() => setOpen(current => !current)}
        >
          <Text variant="meta" tone="muted" weight="medium">
            {open
              ? m.mobile_transcript_show_less({}, { locale })
              : m.mobile_transcript_show_more({}, { locale })}
          </Text>
        </Pressable>
      )}
    </>
  );
}

function FileTile({ name }: { name: string }) {
  return (
    <View className="flex-row items-center gap-2 rounded-lg border border-line-soft px-3 py-2">
      <Icon icon={FileText} size={16} color="muted-foreground" />
      <Text variant="meta" tone="muted" numberOfLines={1} className="shrink">
        {name}
      </Text>
    </View>
  );
}

/** How the message reached a turn in progress, or the card that sent it for the user. */
function DeliveryNote({ row }: { row: UserRow }) {
  const locale = useLocale();
  const steer = row.steer && steerText(row.steer, locale);
  const via = row.via && m.mobile_transcript_via({ name: row.via }, { locale });
  const text = [steer, via].filter(Boolean).join(" · ");
  if (!text) return null;
  return (
    <View className={cn("flex-row items-center gap-1.5", row.steer?.superseded && "opacity-75")}>
      <Icon icon={CornerDownRight} size={13} color="subtle" />
      <Text variant="caption" tone="muted" className="shrink">
        {text}
      </Text>
    </View>
  );
}

const SHOW_ACTIONS = "show-actions";

export interface UserMessageProps {
  row: UserRow;
  loadAttachment: LoadAttachment;
  /** The actions of the message are in view. */
  open: boolean;
  onToggle(): void;
  onQuote?(text: string): void;
  onFork?(messageId: string): void;
  forkDisabled?: boolean;
}

/** A message of the user. A long press shows what the user can do with it. */
export function UserMessage({
  row,
  loadAttachment,
  open,
  onToggle,
  onQuote,
  onFork,
  forkDisabled,
}: UserMessageProps) {
  const locale = useLocale();
  const reveal = () => {
    haptic("selection");
    onToggle();
  };
  const onAccessibilityAction = ({ nativeEvent }: AccessibilityActionEvent) => {
    if (nativeEvent.actionName === SHOW_ACTIONS) onToggle();
  };
  return (
    <MessageBlock
      media={
        row.attachments.length > 0 &&
        row.attachments.map(attachment =>
          attachment.isImage ? (
            <AttachmentThumbnail
              key={attachment.id}
              attachment={attachment}
              load={loadAttachment}
              onLongPress={reveal}
            />
          ) : (
            <FileTile key={attachment.id} name={attachment.name} />
          )
        )
      }
      footer={
        <>
          <DeliveryNote row={row} />
          {open && (
            <Animated.View entering={DETAIL_ENTER}>
              <MessageActions
                text={row.text}
                sentAt={row.sentAt}
                align="end"
                onQuote={onQuote}
                onFork={onFork && (() => onFork(row.messageId))}
                forkDisabled={forkDisabled}
              />
            </Animated.View>
          )}
        </>
      }
    >
      {row.text !== "" && (
        <Pressable
          className="active:opacity-85"
          delayLongPress={350}
          onLongPress={reveal}
          accessibilityLabel={m.mobile_transcript_you_said({ text: row.text }, { locale })}
          accessibilityHint={m.mobile_transcript_long_press_hint({}, { locale })}
          accessibilityActions={[
            {
              name: SHOW_ACTIONS,
              label: open
                ? m.mobile_transcript_hide_actions({}, { locale })
                : m.mobile_transcript_show_actions({}, { locale }),
            },
          ]}
          onAccessibilityAction={onAccessibilityAction}
        >
          <MessageText text={row.text} />
        </Pressable>
      )}
    </MessageBlock>
  );
}
