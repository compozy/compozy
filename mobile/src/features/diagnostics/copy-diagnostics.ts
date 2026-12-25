import { getLocale } from "@compozy/i18n";
import * as errors from "@compozy/i18n/messages/mobile_errors";
import * as m from "@compozy/i18n/messages/mobile_settings";
import * as Clipboard from "expo-clipboard";
import { Alert } from "react-native";

import type { KeyValueStore } from "@/data/key-value-store";
import { SUPPORT_EMAIL } from "@/lib/links";

import { diagnosticsText } from "./last-error";

/** Copies the diagnostics for support. They leave the phone only when the user sends them. */
export async function copyDiagnostics(store: Pick<KeyValueStore, "getString">): Promise<void> {
  const locale = getLocale();
  // The clipboard answers false when the system refused the text.
  const copied = await Clipboard.setStringAsync(diagnosticsText(store)).catch(() => false);
  if (copied) {
    Alert.alert(
      m.mobile_settings_diagnostics_copied({}, { locale }),
      m.mobile_settings_diagnostics_copied_text({ email: SUPPORT_EMAIL }, { locale })
    );
    return;
  }
  Alert.alert(
    m.mobile_settings_diagnostics_copy_failed({}, { locale }),
    errors.mobile_errors_try_again({}, { locale })
  );
}
