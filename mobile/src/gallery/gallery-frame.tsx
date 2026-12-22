import { StatusBar } from "expo-status-bar";
import type { ReactNode } from "react";
import { ScrollView, View } from "react-native";
import { GestureHandlerRootView } from "react-native-gesture-handler";
import { KeyboardProvider } from "react-native-keyboard-controller";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { useAppFonts } from "@/theme/fonts";

import { LanguageSwitch } from "./language-switch";
import { ThemeSwitch } from "./theme-switch";

export interface GalleryFrameProps {
  /** A screen fills the phone. A primitive gets padding and scrolls. */
  screen?: boolean;
  children: ReactNode;
}

/** The app background, gestures, and the theme and language switches around every story. */
export function GalleryFrame({ screen = false, children }: GalleryFrameProps) {
  const insets = useSafeAreaInsets();
  // The gallery runs in Expo Go, which has no embedded fonts.
  const fontsReady = useAppFonts();
  if (!fontsReady) return null;
  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <KeyboardProvider>
        <StatusBar style="auto" />
        <View className="flex-1 bg-background">
          {screen ? (
            children
          ) : (
            <ScrollView
              className="flex-1"
              contentContainerClassName="gap-6 px-4 pb-10"
              // react-doctor-disable-next-line react-doctor/rn-scrollview-dynamic-padding -- The safe area sets this padding. It changes with rotation, not while the user scrolls.
              contentContainerStyle={{ paddingTop: insets.top + 16 }}
            >
              {children}
            </ScrollView>
          )}
          <ThemeSwitch />
          <LanguageSwitch />
        </View>
      </KeyboardProvider>
    </GestureHandlerRootView>
  );
}
