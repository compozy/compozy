import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import { Pressable, useWindowDimensions, View } from "react-native";

import { Text } from "@/components/ui";
import { cn } from "@/lib/cn";

/** About seven lines at the normal text size. A longer message starts cut. */
const CLAMP_HEIGHT = 182;

export interface ClampedProps {
  children: ReactNode;
  /** The space around the message. */
  className?: string;
  toggleClassName?: string;
}

/** The content of a message. A long one starts cut and opens with "Show more". */
export function Clamped({ children, className, toggleClassName }: ClampedProps) {
  const locale = useLocale();
  const { fontScale } = useWindowDimensions();
  const [height, setHeight] = useState(0);
  const [open, setOpen] = useState(false);
  const limit = CLAMP_HEIGHT * fontScale;
  const long = height > limit;
  return (
    <>
      <View className={className}>
        {/* With "hidden", the layout gives the limit to the text, and the text then reports the
            limit as its height. "scroll" measures the full text. A plain view does not scroll. */}
        <View style={open ? undefined : { maxHeight: limit, overflow: "scroll" }}>
          <View className="shrink-0" onLayout={event => setHeight(event.nativeEvent.layout.height)}>
            {children}
          </View>
        </View>
      </View>
      {long && (
        <Pressable
          className={cn("min-h-11 justify-center active:opacity-60", toggleClassName)}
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
