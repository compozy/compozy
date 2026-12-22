import type { ComponentProps } from "react";
import { Platform } from "react-native";

import type { Stack } from "expo-router";

import { SANS_FONT } from "@/theme/fonts";

type ScreenOptions = Exclude<
  ComponentProps<typeof Stack>["screenOptions"],
  ((...args: never[]) => unknown) | undefined
>;

const IOS_26 = Platform.OS === "ios" && Number.parseInt(String(Platform.Version), 10) >= 26;

/**
 * The face of the native titles. With the glass header of iOS 26, Expo Router uses the system font
 * and ignores the fonts of the theme, so the options must name the face.
 */
export const headerFontOptions: ScreenOptions = Platform.select<ScreenOptions>({
  ios: {
    headerTitleStyle: { fontFamily: SANS_FONT, fontWeight: "600" },
    headerLargeTitleStyle: { fontFamily: SANS_FONT, fontWeight: "600" },
  },
  default: {},
});

/**
 * Native header of a tab's first screen. On iOS it is a large title over the content;
 * iOS 26 draws its own scroll edge effect, older versions use the system chrome blur.
 */
export const tabStackOptions: ScreenOptions = Platform.select<ScreenOptions>({
  ios: {
    ...headerFontOptions,
    headerLargeTitleEnabled: true,
    headerTransparent: true,
    headerShadowVisible: false,
    headerLargeTitleShadowVisible: false,
    headerBlurEffect: IOS_26 ? undefined : "systemChromeMaterial",
  },
  default: { headerShadowVisible: false },
});
