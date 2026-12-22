import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import type { StateGlyphState } from "@compozy/ui";

import type { SessionPayload } from "@/systems/session";

import type { OsWindow } from "./os-types";

export interface TabSignal {
  state: StateGlyphState;
  /** Accessible name: the glyph stands alone, without a visible label. */
  label: string;
}

/** Session badge → the tab's signal; accent marks attention only. */
function sessionSignal(
  session: SessionPayload | undefined,
  locale: Locale = getLocale()
): TabSignal | null {
  switch (session?.badge) {
    case "running":
      return { state: "running", label: m.shell_commands_session_running({}, { locale }) };
    case "failed":
      return { state: "failed", label: m.shell_commands_session_failed({}, { locale }) };
    case "waiting-for-input":
    case "waiting-for-auth":
      return { state: "attention", label: m.shell_commands_session_needs_input({}, { locale }) };
    case "hung":
    case "needs-attention":
    case "unhealthy":
      return {
        state: "attention",
        label: m.shell_commands_session_needs_attention({}, { locale }),
      };
    default:
      return null;
  }
}

/** The signal of a window's session. A Browser takes only the name of its session. */
export function windowSessionSignal(
  win: OsWindow,
  session: SessionPayload | undefined,
  locale?: Locale
): TabSignal | null {
  return win.app === "session" ? sessionSignal(session, locale) : null;
}

const SIGNAL_RANK: Record<string, number> = { attention: 0, failed: 1, running: 2 };

/** The loudest signal among a tab's members: needs you, then failed, then working. */
export function tabSignal(signals: readonly (TabSignal | null)[]): TabSignal | null {
  let loudest: TabSignal | null = null;
  for (const signal of signals) {
    if (signal === null) continue;
    if (loudest === null || (SIGNAL_RANK[signal.state] ?? 9) < (SIGNAL_RANK[loudest.state] ?? 9)) {
      loudest = signal;
    }
  }
  return loudest;
}
