import { useEffect, useRef } from "react";
import { AccessibilityInfo, Platform } from "react-native";

export interface AnnouncementOptions {
  /** False when the text can be on the screen from the start, for example in a row of a list. */
  atMount?: boolean;
  interrupt?: boolean;
}

/**
 * Says a text to VoiceOver when it appears and when it changes. `accessibilityLiveRegion` does this
 * on Android only, so a view with that property needs this hook too. Null says nothing.
 */
export function useAnnouncement(
  text: string | null | undefined,
  { atMount = true, interrupt = false }: AnnouncementOptions = {}
): void {
  const said = useRef(atMount ? null : text);
  useEffect(() => {
    const before = said.current;
    said.current = text;
    if (Platform.OS !== "ios" || !text || text === before) return;
    // The queue lets VoiceOver end what it says, such as the name of the button that the user pressed.
    AccessibilityInfo.announceForAccessibilityWithOptions(text, { queue: !interrupt });
  }, [text, interrupt]);
}
