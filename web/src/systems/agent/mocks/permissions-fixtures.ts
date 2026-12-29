import type { AgentPermissionsViewProps } from "../components/agent-editors/permissions-view";
import type { AgentPayload } from "../types";
import { primaryAgentFixture } from "./fixtures";

export const alwaysOnAgent: AgentPayload = {
  ...primaryAgentFixture,
  label: "Triage Lead",
  kind: "always_on",
  provider: "claude",
};

export function permissionsProps(
  overrides: Partial<AgentPermissionsViewProps> = {}
): AgentPermissionsViewProps {
  return {
    agent: alwaysOnAgent,
    providerName: "Claude Code",
    level: "",
    sessionApproval: "",
    rules: [],
    invalidRule: null,
    reviewer: "available",
    degraded: false,
    readOnly: false,
    changes: 0,
    saving: false,
    onLevelChange: () => {},
    onSessionApprovalChange: () => {},
    onRulesChange: () => {},
    onSave: () => {},
    onDiscard: () => {},
    ...overrides,
  };
}
