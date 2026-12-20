import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { Pill, type PillTone } from "@compozy/ui";

import type { SystemNotificationState } from "@/systems/os";

const SYSTEM_STATE = (
  locale: Locale
): Record<SystemNotificationState, { label: string; tone: PillTone }> => ({
  granted: {
    get label() {
      return m.settings_forms_allowed({}, { locale });
    },
    tone: "success",
  },
  denied: {
    get label() {
      return m.settings_forms_blocked({}, { locale });
    },
    tone: "warning",
  },
  unsupported: {
    get label() {
      return m.settings_forms_unavailable({}, { locale });
    },
    tone: "neutral",
  },
  default: {
    get label() {
      return m.settings_forms_not_allowed_yet({}, { locale });
    },
    tone: "neutral",
  },
});

export function AttentionSystemStateChip({ state }: { state: SystemNotificationState }) {
  const locale = useLocale();

  const chip = SYSTEM_STATE(locale)[state];
  return (
    <Pill data-testid={`settings-attention-system-${state}`} form="plain" tone={chip.tone}>
      <Pill.Dot />
      {chip.label}
    </Pill>
  );
}
