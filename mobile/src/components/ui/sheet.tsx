import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Keyboard,
  Platform,
  ScrollView,
  TextInput,
  useWindowDimensions,
  View,
  type LayoutChangeEvent,
  type ScrollViewInstance,
  type ViewInstance,
} from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Text } from "./text";

/** A sheet leaves the top of the screen under it in view. */
const MAX_SCREEN_SHARE = 0.86;

/** The least space between the content and the edge of the screen. */
const MIN_BOTTOM_SPACE = 16;

/** Space between the field that has the focus and the edge of the scroll area. */
const FIELD_SPACE = 12;

export interface SheetProps {
  title?: string;
  /** A control before the title, such as "Cancel". */
  leading?: ReactNode;
  /** A control after the title, such as "Start". */
  trailing?: ReactNode;
  children: ReactNode;
  /** Actions that stay in view while the content scrolls. */
  footer?: ReactNode;
  testID?: string;
}

/**
 * The height of the open keyboard on iOS. The system moves a sheet up for the keyboard only to the
 * top of the screen, so a tall sheet must also become shorter. Android moves and fits its own sheet.
 */
function useKeyboardHeight(): number {
  const [height, setHeight] = useState(0);
  useEffect(() => {
    if (Platform.OS !== "ios") return;
    const subscriptions = [
      Keyboard.addListener("keyboardWillShow", event => setHeight(event.endCoordinates.height)),
      Keyboard.addListener("keyboardWillHide", () => setHeight(0)),
    ];
    return () => subscriptions.forEach(subscription => subscription.remove());
  }, []);
  return height;
}

/**
 * The content of an app sheet. The route presents it as a `formSheet`, which draws the corners and
 * the grabber and fits the height to this content. Content that is taller than the screen scrolls.
 *
 * On iOS, react-native-screens looks for a scroll view in the sheet and gives it the frame of the
 * whole sheet, over the head and the footer. It looks at the children of the screen and at the first
 * child of each view. Fabric moves the children of a plain view up to the screen, so the root needs
 * `collapsable={false}`, and the top view must stay its first child, also without a head.
 */
export function Sheet({ title, leading, trailing, children, footer, testID }: SheetProps) {
  const insets = useSafeAreaInsets();
  const { height } = useWindowDimensions();
  const keyboard = useKeyboardHeight();
  const scroll = useRef<ScrollViewInstance>(null);
  const content = useRef<ViewInstance>(null);
  const space = Math.max(insets.bottom, MIN_BOTTOM_SPACE);
  // The iOS sheet adds the space of the home indicator below its content.
  const bottom = Platform.OS === "ios" ? space - insets.bottom : space;
  const maxHeight = Math.min(
    height * MAX_SCREEN_SHARE,
    keyboard > 0 ? height - insets.top - insets.bottom - keyboard : height
  );
  const hasHead = Boolean(title || leading || trailing);

  /** The keyboard made the scroll area shorter, so the field with the focus can be out of view. */
  const showFocusedField = ({ nativeEvent }: LayoutChangeEvent) => {
    const field = TextInput.State.currentlyFocusedInput();
    if (keyboard === 0 || !field || !content.current) return;
    field.measureLayout(content.current, (_x, y, _width, fieldHeight) => {
      const end = y + fieldHeight + FIELD_SPACE - nativeEvent.layout.height;
      scroll.current?.scrollTo({ y: Math.max(0, Math.min(end, y - FIELD_SPACE)) });
    });
  };
  return (
    <View testID={testID} collapsable={false} className="bg-background" style={{ maxHeight }}>
      <View collapsable={false} className="pt-6">
        {hasHead && (
          <View className="min-h-11 flex-row items-center gap-2 px-4 pb-2">
            <View className="flex-1 items-start">{leading}</View>
            {title && (
              <Text
                variant="item"
                weight="semibold"
                tone="strong"
                accessibilityRole="header"
                numberOfLines={1}
                className="shrink"
              >
                {title}
              </Text>
            )}
            <View className="flex-1 items-end">{trailing}</View>
          </View>
        )}
      </View>
      <ScrollView
        ref={scroll}
        onLayout={showFocusedField}
        className="shrink grow-0"
        keyboardShouldPersistTaps="handled"
        alwaysBounceVertical={false}
        // react-doctor-disable-next-line react-doctor/rn-scrollview-dynamic-padding -- The safe area and the footer set this padding. They change with rotation, not while the user scrolls.
        contentContainerStyle={{ paddingBottom: footer ? 12 : bottom }}
      >
        <View ref={content} collapsable={false}>
          {children}
        </View>
      </ScrollView>
      {footer && (
        <View
          className="gap-2 border-t border-line-soft px-4 pt-3"
          style={{ paddingBottom: bottom }}
        >
          {footer}
        </View>
      )}
    </View>
  );
}
