import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import type { StateGlyphState } from "@compozy/ui";

import { isSessionRunning, type SessionPayload } from "@/systems/session";

export type AgentSessionStatusKind =
  | "running"
  | "active"
  | "starting"
  | "stopping"
  | "failed"
  | "done"
  | "hung"
  | "unhealthy"
  | "orphaned";

export interface AgentSessionStatus {
  kind: AgentSessionStatusKind;
  label: string;
  glyph: StateGlyphState;
}

const ACTIVE_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "active",
  get label() {
    return m.agent_active({}, { locale });
  },
  glyph: "idle",
});
const RUNNING_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "running",
  get label() {
    return m.agent_running({}, { locale });
  },
  glyph: "running",
});
const STARTING_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "starting",
  get label() {
    return m.agent_starting_9({}, { locale });
  },
  glyph: "queued",
});
const STOPPING_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "stopping",
  get label() {
    return m.agent_stopping({}, { locale });
  },
  glyph: "stopped",
});
const FAILED_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "failed",
  get label() {
    return m.agent_failed({}, { locale });
  },
  glyph: "failed",
});
const DONE_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "done",
  get label() {
    return m.agent_done({}, { locale });
  },
  glyph: "done",
});
const HUNG_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "hung",
  get label() {
    return m.agent_hung({}, { locale });
  },
  glyph: "failed",
});
const ORPHANED_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "orphaned",
  get label() {
    return m.agent_orphaned({}, { locale });
  },
  glyph: "failed",
});
const UNHEALTHY_STATUS = (locale: Locale): AgentSessionStatus => ({
  kind: "unhealthy",
  get label() {
    return m.agent_unhealthy({}, { locale });
  },
  glyph: "failed",
});

export function isAgentSessionFailure(session: SessionPayload): boolean {
  return (
    session.state === "stopped" &&
    (Boolean(session.failure) ||
      session.stop_reason === "agent_crashed" ||
      session.stop_reason === "error")
  );
}

export function getAgentSessionStatus(
  session: SessionPayload,
  locale: Locale = getLocale()
): AgentSessionStatus {
  if (isSessionRunning(session)) {
    return RUNNING_STATUS(locale);
  }
  if (session.badge === "hung") {
    return HUNG_STATUS(locale);
  }
  if (session.badge === "unhealthy") {
    return UNHEALTHY_STATUS(locale);
  }

  switch (session.state) {
    case "active":
      return ACTIVE_STATUS(locale);
    case "starting":
      return STARTING_STATUS(locale);
    case "stopping":
      return STOPPING_STATUS(locale);
    case "orphaned":
      return ORPHANED_STATUS(locale);
    case "stopped":
      if (isAgentSessionFailure(session)) {
        return FAILED_STATUS(locale);
      }
      return DONE_STATUS(locale);
  }
}
