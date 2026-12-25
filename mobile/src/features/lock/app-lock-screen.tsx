import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_lock";
import { useLocale } from "@compozy/i18n/react";
import { Platform, ScrollView, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import { Button, Text, useAnnouncement } from "@/components/ui";
import { BrandMark } from "@/features/auth/brand";

import type { LockScreenState } from "./app-lock";

type Message = (inputs: Record<string, never>, options: { locale: Locale }) => string;

interface PlatformWords {
  prompt: Message;
  notEnrolled: Message;
  tooManyAttempts: Message;
  usePasscode: Message;
}

const ANDROID: PlatformWords = {
  prompt: m.mobile_lock_prompt_android,
  notEnrolled: m.mobile_lock_not_enrolled_android,
  tooManyAttempts: m.mobile_lock_too_many_android,
  usePasscode: m.mobile_lock_use_screen_lock,
};
const IOS: PlatformWords = {
  prompt: m.mobile_lock_prompt_ios,
  notEnrolled: m.mobile_lock_not_enrolled_ios,
  tooManyAttempts: m.mobile_lock_too_many_ios,
  usePasscode: m.mobile_lock_use_passcode,
};
// One text covers every phone of a platform: the app cannot name the sensor before it asks.
const WORDS = Platform.select({ ios: IOS, default: ANDROID });

function copyFor(state: LockScreenState): { body: Message; action: Message } {
  switch (state.kind) {
    case "prompt":
      return state.failures === 0
        ? { body: WORDS.prompt, action: m.mobile_lock_unlock }
        : { body: m.mobile_lock_not_recognized, action: m.mobile_lock_try_again };
    case "passcode_fallback":
      return { body: WORDS.tooManyAttempts, action: WORDS.usePasscode };
    case "no_biometrics":
      return { body: WORDS.notEnrolled, action: WORDS.usePasscode };
  }
}

export interface AppLockScreenProps {
  state: LockScreenState;
  /** True while the system check shows. */
  checking?: boolean;
  onUnlock(): void;
}

/** M13 app lock screen. It covers every screen until a biometric or passcode check passes. */
export function AppLockScreen({ state, checking = false, onUnlock }: AppLockScreenProps) {
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const failed = state.kind === "prompt" && state.failures > 0;
  const copy = copyFor(state);
  const body = copy.body({}, { locale });
  // VoiceOver reads the screen when it opens, so only a change is news.
  useAnnouncement(body, { atMount: false });

  return (
    <ScrollView
      testID="app-lock-screen"
      className="flex-1 bg-background"
      alwaysBounceVertical={false}
      contentContainerClassName="grow"
      // react-doctor-disable-next-line react-doctor/rn-scrollview-dynamic-padding -- The safe area sets this padding. It changes with rotation, not while the user scrolls.
      contentContainerStyle={{ paddingTop: insets.top, paddingBottom: insets.bottom }}
      accessibilityViewIsModal
    >
      <View className="w-full max-w-lg flex-1 justify-between gap-12 self-center px-6 pb-4">
        <View className="flex-1 items-center justify-center gap-6 pt-12">
          {/* The mark of the privacy cover, so the cover turns into this screen. */}
          <BrandMark size={72} />
          <View className="max-w-80 items-center gap-2">
            <Text variant="title" accessibilityRole="header" className="text-center">
              {m.mobile_lock_title({}, { locale })}
            </Text>
            <Text
              variant="body"
              tone={failed ? "destructive" : "muted"}
              className="text-center"
              accessibilityLiveRegion="polite"
            >
              {body}
            </Text>
          </View>
        </View>
        <Button
          label={copy.action({}, { locale })}
          size="lg"
          loading={checking}
          onPress={onUnlock}
        />
      </View>
    </ScrollView>
  );
}
