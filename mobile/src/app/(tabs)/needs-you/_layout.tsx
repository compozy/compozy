import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { Stack } from "expo-router";

import { needsYouLabel } from "@/features/sessions/session-status";
import { tabStackOptions } from "@/features/shell/stack-options";

// A notification can open a request directly. The queue is then the screen behind it.
export const unstable_settings = { anchor: "index" };

export default function NeedsYouLayout() {
  const locale = useLocale();
  return (
    <Stack screenOptions={tabStackOptions}>
      <Stack.Screen name="index" options={{ title: needsYouLabel(locale) }} />
      <Stack.Screen
        name="request"
        options={{ title: m.mobile_shell_request({}, { locale }), headerLargeTitleEnabled: false }}
      />
    </Stack>
  );
}
