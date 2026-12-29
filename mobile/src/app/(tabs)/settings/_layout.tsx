import * as credentials from "@compozy/i18n/messages/mobile_credentials";
import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { Stack } from "expo-router";

import { tabStackOptions } from "@/features/shell/stack-options";

// "Set up" opens the password approvals from another tab. The settings are then the screen behind.
export const unstable_settings = { anchor: "index" };

export default function SettingsLayout() {
  const locale = useLocale();
  return (
    <Stack screenOptions={tabStackOptions}>
      <Stack.Screen name="index" options={{ title: m.mobile_shell_settings({}, { locale }) }} />
      <Stack.Screen
        name="devices"
        options={{ title: m.mobile_shell_devices({}, { locale }), headerLargeTitleEnabled: false }}
      />
      <Stack.Screen
        name="notifications"
        options={{
          title: m.mobile_shell_notifications({}, { locale }),
          headerLargeTitleEnabled: false,
        }}
      />
      <Stack.Screen
        name="password-approvals"
        options={{
          title: credentials.mobile_credentials_title({}, { locale }),
          headerLargeTitleEnabled: false,
        }}
      />
    </Stack>
  );
}
