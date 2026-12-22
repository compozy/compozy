import * as m from "@compozy/i18n/messages/mobile_shell";
import { useLocale } from "@compozy/i18n/react";
import { Stack } from "expo-router";

import { tabStackOptions } from "@/features/shell/stack-options";

export default function ComputersLayout() {
  const locale = useLocale();
  return (
    <Stack screenOptions={tabStackOptions}>
      <Stack.Screen name="index" options={{ title: m.mobile_shell_computers({}, { locale }) }} />
    </Stack>
  );
}
