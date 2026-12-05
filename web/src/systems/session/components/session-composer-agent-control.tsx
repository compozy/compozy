import { Button, Spinner } from "@compozy/ui";
import { useId } from "react";

import { AgentCommandSelect } from "@/systems/agent";

import type { SessionComposerAgentSwitch } from "../hooks/use-session-composer-agent-switch";
import { SessionPromptRuntimeSelector } from "./session-prompt-runtime-selector";

export interface SessionComposerAgentControlProps {
  agentSwitch: SessionComposerAgentSwitch;
  canPrompt: boolean;
}

/** What the next send does once another agent is chosen; the model picker belongs to this session. */
function SwitchNote({ switching }: { switching: boolean }) {
  return (
    <p
      role="status"
      aria-live="polite"
      data-testid="session-composer-agent-switch-note"
      className="flex min-w-0 items-center gap-1.5 truncate text-form-hint text-subtle"
    >
      {switching ? <Spinner aria-hidden="true" className="size-3" /> : null}
      {switching ? "Starting the new session…" : "Send continues in a new session"}
    </p>
  );
}

/**
 * The composer's agent and model controls. The agent picker lists on-demand agents; choosing
 * another one makes the next send continue this conversation with that agent in a new session,
 * so the model picker gives way to a note and a Cancel control until the switch lands or is undone.
 * Cancel works even when the catalog no longer lists this session's agent.
 */
export function SessionComposerAgentControl({
  agentSwitch,
  canPrompt,
}: SessionComposerAgentControlProps) {
  const triggerId = useId();
  if (!agentSwitch.offered) return <SessionPromptRuntimeSelector canPrompt={canPrompt} />;
  return (
    <div className="flex min-w-0 items-center gap-1">
      <AgentCommandSelect
        agents={agentSwitch.agents}
        disabled={!canPrompt || agentSwitch.isSwitching}
        error={agentSwitch.agentsError}
        loading={agentSwitch.agentsLoading}
        onChange={agentSwitch.selectAgent}
        triggerId={triggerId}
        triggerTestId="session-composer-agent-select"
        value={agentSwitch.agentName}
        variant="composer"
      />
      {agentSwitch.target ? (
        <>
          <SwitchNote switching={agentSwitch.isSwitching} />
          {agentSwitch.isSwitching ? null : (
            <Button
              data-testid="session-composer-agent-switch-cancel"
              onClick={agentSwitch.cancelSwitch}
              size="xs"
              type="button"
              variant="ghost"
            >
              Cancel
            </Button>
          )}
        </>
      ) : (
        <SessionPromptRuntimeSelector canPrompt={canPrompt} />
      )}
    </div>
  );
}
