import * as m from "@compozy/i18n/messages/settings_forms";
import { Pill, type PillTone } from "@compozy/ui";

import type { SystemNotificationState } from "@/systems/os";

const SYSTEM_STATE: Record<SystemNotificationState, { label: string; tone: PillTone }> = {
  granted: {
    get label() {
      return m.settings_forms_allowed();
    },
    tone: "success",
  },
  denied: {
    get label() {
      return m.settings_forms_blocked();
    },
    tone: "warning",
  },
  unsupported: {
    get label() {
      return m.settings_forms_unavailable();
    },
    tone: "neutral",
  },
  default: {
    get label() {
      return m.settings_forms_not_allowed_yet();
    },
    tone: "neutral",
  },
};

export function AttentionSystemStateChip({ state }: { state: SystemNotificationState }) {
  const chip = SYSTEM_STATE[state];
  return (
    <Pill data-testid={`settings-attention-system-${state}`} form="plain" tone={chip.tone}>
      <Pill.Dot />
      {chip.label}
    </Pill>
  );
}
