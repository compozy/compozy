import * as m from "@compozy/i18n/messages/ui";
import { getLocale } from "@compozy/i18n";
export type AgentAvatarState =
  | "working"
  | "needs-you"
  | "failed"
  | "paused"
  | "idle"
  | "starting"
  | "unknown";

/**
 * Whether a symbol sits on its tinted plate (`plate`, the default when absent) or stands alone
 * with the color as its ink (`none`).
 */
export type AgentAvatarBackground = "plate" | "none";

export type AgentAvatarAppearance =
  | { avatar: "generated"; seed: string; generation?: number; color?: string }
  | { avatar: "icon"; icon: string; color?: string; background?: AgentAvatarBackground }
  | { avatar: "emoji"; emoji: string; color?: string; background?: AgentAvatarBackground };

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
