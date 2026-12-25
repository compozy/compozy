import type { AgentAvatarState } from "@compozy/client-core/identity";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui";

export function agentAvatarStateLabels(locale = getLocale()): Record<AgentAvatarState, string> {
  return {
    working: m.ui_working({}, { locale }),
    "needs-you": m.ui_needs_you({}, { locale }),
    failed: m.ui_failed({}, { locale }),
    paused: m.ui_paused({}, { locale }),
    idle: m.ui_idle({}, { locale }),
    starting: m.ui_starting({}, { locale }),
    unknown: m.ui_state_unknown({}, { locale }),
  };
}

export const AGENT_AVATAR_STATE_LABEL = agentAvatarStateLabels("en");
