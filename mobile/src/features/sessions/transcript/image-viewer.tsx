import * as m from "@compozy/i18n/messages/mobile_transcript";
import { useLocale } from "@compozy/i18n/react";
import { Image } from "expo-image";
import X from "lucide-react-native/icons/x";
import { Modal, StyleSheet, useWindowDimensions, View } from "react-native";
import {
  GestureDetector,
  GestureHandlerRootView,
  usePanGesture,
  usePinchGesture,
  useSimultaneousGestures,
  useTapGesture,
} from "react-native-gesture-handler";
import Animated, {
  Easing,
  useAnimatedStyle,
  useReducedMotion,
  useSharedValue,
  withTiming,
} from "react-native-reanimated";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { scheduleOnRN } from "react-native-worklets";

import { IconButton } from "@/components/ui";
import type { AttachmentImage } from "@/data/sessions";

const MAX_SCALE = 5;
const TAP_SCALE = 2.5;
/** A drag this far, or this fast, puts the image away. */
const CLOSE_DISTANCE = 120;
const CLOSE_VELOCITY = 900;

const FILL = { width: "100%", height: "100%" } as const;

export interface ImageViewerProps {
  image: AttachmentImage;
  name: string;
  onClose(): void;
}

/**
 * An image over the whole screen. Two fingers or a double tap zoom, one finger moves a zoomed
 * image, and a drag down puts the image away.
 */
export function ImageViewer({ image, name, onClose }: ImageViewerProps) {
  const reduceMotion = useReducedMotion();
  return (
    <Modal
      visible
      transparent
      statusBarTranslucent
      navigationBarTranslucent
      animationType={reduceMotion ? "none" : "fade"}
      onRequestClose={onClose}
    >
      {/* A modal has its own native root, so the gestures need their own too. */}
      <GestureHandlerRootView style={{ flex: 1 }}>
        <ZoomableImage image={image} name={name} reduceMotion={reduceMotion} onClose={onClose} />
      </GestureHandlerRootView>
    </Modal>
  );
}

function ZoomableImage({
  image,
  name,
  reduceMotion,
  onClose,
}: ImageViewerProps & { reduceMotion: boolean }) {
  const locale = useLocale();
  const { width, height } = useWindowDimensions();
  const insets = useSafeAreaInsets();
  const scale = useSharedValue(1);
  const startScale = useSharedValue(1);
  const x = useSharedValue(0);
  const y = useSharedValue(0);
  const startX = useSharedValue(0);
  const startY = useSharedValue(0);

  // `--duration-base` and `--ease-out` of the shared tokens.
  const motion = { duration: reduceMotion ? 0 : 180, easing: Easing.bezier(0.22, 1, 0.36, 1) };

  /** Brings the image back inside the screen, at a scale that it can keep. */
  const settle = (target: number) => {
    "worklet";
    const next = Math.min(MAX_SCALE, Math.max(1, target));
    const boundX = ((next - 1) * width) / 2;
    const boundY = ((next - 1) * height) / 2;
    scale.value = withTiming(next, motion);
    x.value = withTiming(Math.min(boundX, Math.max(-boundX, x.value)), motion);
    y.value = withTiming(Math.min(boundY, Math.max(-boundY, y.value)), motion);
  };

  const pinch = usePinchGesture({
    onActivate: () => {
      "worklet";
      startScale.value = scale.value;
    },
    onUpdate: event => {
      "worklet";
      scale.value = Math.min(MAX_SCALE * 1.2, Math.max(0.7, startScale.value * event.scale));
    },
    onDeactivate: () => {
      "worklet";
      settle(scale.value);
    },
  });

  const pan = usePanGesture({
    onActivate: () => {
      "worklet";
      startX.value = x.value;
      startY.value = y.value;
    },
    onUpdate: event => {
      "worklet";
      // An image at its own size moves up and down only, to put it away.
      if (scale.value > 1) x.value = startX.value + event.translationX;
      y.value = startY.value + event.translationY;
    },
    onDeactivate: event => {
      "worklet";
      const away =
        scale.value <= 1 &&
        (event.translationY > CLOSE_DISTANCE || event.velocityY > CLOSE_VELOCITY);
      if (away) scheduleOnRN(onClose);
      else settle(scale.value);
    },
  });

  const doubleTap = useTapGesture({
    numberOfTaps: 2,
    onActivate: () => {
      "worklet";
      settle(scale.value > 1 ? 1 : TAP_SCALE);
    },
  });

  const gesture = useSimultaneousGestures(pinch, pan, doubleTap);

  const placed = useAnimatedStyle(() => ({
    transform: [{ translateX: x.value }, { translateY: y.value }, { scale: scale.value }],
  }));
  const backdrop = useAnimatedStyle(() => ({
    opacity: scale.value > 1 ? 1 : 1 - Math.min(0.6, Math.abs(y.value) / 500),
  }));

  return (
    <View className="flex-1">
      <Animated.View style={[StyleSheet.absoluteFill, backdrop]}>
        <View className="flex-1 bg-background" />
      </Animated.View>
      <GestureDetector gesture={gesture}>
        <Animated.View style={[{ flex: 1 }, placed]}>
          <Image
            source={image}
            style={FILL}
            contentFit="contain"
            accessible
            accessibilityRole="image"
            accessibilityLabel={m.mobile_transcript_image_name({ name }, { locale })}
          />
        </Animated.View>
      </GestureDetector>
      <View className="absolute right-3" style={{ top: insets.top + 4 }}>
        <IconButton
          icon={X}
          label={m.mobile_transcript_image_close({}, { locale })}
          variant="filled"
          onPress={onClose}
        />
      </View>
    </View>
  );
}
