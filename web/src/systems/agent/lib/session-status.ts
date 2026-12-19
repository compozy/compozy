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
  | "unhealthy";

export interface AgentSessionStatus {
  kind: AgentSessionStatusKind;
  label: string;
  glyph: StateGlyphState;
}

const ACTIVE_STATUS: AgentSessionStatus = {
  kind: "active",
  get label() {
    return m.agent_active();
  },
  glyph: "idle",
};
const RUNNING_STATUS: AgentSessionStatus = {
  kind: "running",
  get label() {
    return m.agent_running();
  },
  glyph: "running",
};
const STARTING_STATUS: AgentSessionStatus = {
  kind: "starting",
  get label() {
    return m.agent_starting_9();
  },
  glyph: "queued",
};
const STOPPING_STATUS: AgentSessionStatus = {
  kind: "stopping",
  get label() {
    return m.agent_stopping();
  },
  glyph: "stopped",
};
const FAILED_STATUS: AgentSessionStatus = {
  kind: "failed",
  get label() {
    return m.agent_failed();
  },
  glyph: "failed",
};
const DONE_STATUS: AgentSessionStatus = {
  kind: "done",
  get label() {
    return m.agent_done();
  },
  glyph: "done",
};
const HUNG_STATUS: AgentSessionStatus = {
  kind: "hung",
  get label() {
    return m.agent_hung();
  },
  glyph: "failed",
};
const UNHEALTHY_STATUS: AgentSessionStatus = {
  kind: "unhealthy",
  get label() {
    return m.agent_unhealthy();
  },
  glyph: "failed",
};

export function isAgentSessionFailure(session: SessionPayload): boolean {
  return (
    session.state === "stopped" &&
    (Boolean(session.failure) ||
      session.stop_reason === "agent_crashed" ||
      session.stop_reason === "error")
  );
}

export function getAgentSessionStatus(session: SessionPayload): AgentSessionStatus {
  if (isSessionRunning(session)) {
    return RUNNING_STATUS;
  }
  if (session.badge === "hung") {
    return HUNG_STATUS;
  }
  if (session.badge === "unhealthy") {
    return UNHEALTHY_STATUS;
  }

  switch (session.state) {
    case "active":
      return ACTIVE_STATUS;
    case "starting":
      return STARTING_STATUS;
    case "stopping":
      return STOPPING_STATUS;
    case "stopped":
      if (isAgentSessionFailure(session)) {
        return FAILED_STATUS;
      }
      return DONE_STATUS;
  }
}
