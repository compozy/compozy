import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import Check from "lucide-react-native/icons/check";
import Copy from "lucide-react-native/icons/copy";
import GitFork from "lucide-react-native/icons/git-fork";
import Quote from "lucide-react-native/icons/quote";
import ShareGlyph from "lucide-react-native/icons/share";
import { Share, View } from "react-native";

import { IconButton, Text } from "@/components/ui";
import { cn } from "@/lib/cn";

import { formatClock } from "./clock";
import { useCopy } from "./copy-text";

const GLYPH = { iconSize: 17, color: "muted-foreground" } as const;

export interface MessageActionsProps {
  text: string;
  sentAt: number | null;
  /** The row sits under an answer (`start`) or under the user's own message (`end`). */
  align?: "start" | "end";
  /** Puts the text into the composer as a quote. */
  onQuote?(text: string): void;
  /** Starts a second session with the conversation up to this message. */
  onFork?(): void;
  /** A turn runs, so the conversation still changes. */
  forkDisabled?: boolean;
}

/** What the user can do with one message, and when it arrived. */
export function MessageActions({
  text,
  sentAt,
  align = "start",
  onQuote,
  onFork,
  forkDisabled,
}: MessageActionsProps) {
  const locale = useLocale();
  const { copied, label, copy } = useCopy(text, "message");
  // The user can close the share sheet, and that is not a failure.
  const share = () => void Share.share({ message: text }).catch(() => undefined);
  const time = sentAt !== null && (
    <Text variant="mono" tone="muted" className={cn(align === "start" && "ml-auto")}>
      {formatClock(sentAt)}
    </Text>
  );
  return (
    <View
      className={cn("flex-row items-center", align === "start" ? "-ml-3.5" : "-mr-3.5 justify-end")}
    >
      {align === "end" && time}
      {text !== "" && (
        <>
          <IconButton
            {...GLYPH}
            icon={copied ? Check : Copy}
            color={copied ? "success" : GLYPH.color}
            label={label}
            onPress={copy}
          />
          <IconButton
            {...GLYPH}
            icon={ShareGlyph}
            label={m.mobile_transcript_share_message({}, { locale })}
            onPress={share}
          />
          {onQuote && (
            <IconButton
              {...GLYPH}
              icon={Quote}
              label={m.mobile_transcript_quote_message({}, { locale })}
              onPress={() => onQuote(text)}
            />
          )}
        </>
      )}
      {onFork && (
        <IconButton
          {...GLYPH}
          icon={GitFork}
          label={m.mobile_transcript_fork_from_here({}, { locale })}
          disabled={forkDisabled}
          onPress={onFork}
        />
      )}
      {align === "start" && time}
    </View>
  );
}
