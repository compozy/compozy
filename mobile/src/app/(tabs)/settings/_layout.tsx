import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { Stack } from "expo-router";

import { tabStackOptions } from "@/features/shell/stack-options";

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
    </Stack>
  );
}
