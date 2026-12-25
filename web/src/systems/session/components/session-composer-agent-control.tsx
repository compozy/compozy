import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Button, Spinner } from "@compozy/ui";
import { useId } from "react";

import { AgentCommandSelect } from "@/systems/agent";

import type { SessionComposerAgentSwitch } from "../hooks/use-session-composer-agent-switch";
import { getSessionComposerSwitchHeld } from "../lib/session-composer-agent-switch";
import { SessionPromptRuntimeSelector } from "./session-prompt-runtime-selector";

export interface SessionComposerAgentControlProps {
  agentSwitch: SessionComposerAgentSwitch;
  canPrompt: boolean;
}

/** What the next send does once another agent is chosen; the model picker belongs to this session. */
function SwitchNote({ switching, held = false }: { switching: boolean; held?: boolean }) {
  const locale = useLocale();

  let note = m.composer_send_to_switch_agents({}, { locale });
  if (switching) note = m.composer_switching_agents({}, { locale });
  else if (held) note = getSessionComposerSwitchHeld({}, { locale });
  return (
    <p
      role="status"
      aria-live="polite"
      data-testid="session-composer-agent-switch-note"
      className="flex min-w-0 items-center gap-1.5 ps-1.5 text-form-hint leading-snug wrap-anywhere text-fg-2"
    >
      {switching ? <Spinner aria-hidden="true" className="size-3 shrink-0" /> : null}
      {note}
    </p>
  );
}

/** Sends go to this session again; it needs no catalog, so it works when the picker can't. */
function CancelSwitch({ onCancel }: { onCancel: () => void }) {
  const locale = useLocale();

  return (
    <Button
      data-testid="session-composer-agent-switch-cancel"
      onClick={onCancel}
      size="xs"
      type="button"
      variant="ghost"
    >
      {m.composer_cancel({}, { locale })}
    </Button>
  );
}

/**
 * The composer's agent and model controls. The agent picker lists on-demand agents; choosing
 * another one makes the next send continue this conversation with that agent in a new session,
 * so the model picker gives way to a note and a Cancel control until the switch lands or is undone.
 * Cancel works even when the catalog no longer lists this session's agent. A chosen switch that
 * can't start right now keeps its note and Cancel, so no send quietly reaches this session's agent.
 */
export function SessionComposerAgentControl({
  agentSwitch,
  canPrompt,
}: SessionComposerAgentControlProps) {
  const triggerId = useId();
  const remoteError = agentSwitch.remoteError ? (
    <p
      className="min-w-0 basis-full text-form-hint leading-snug wrap-anywhere text-destructive"
      role="status"
    >
      {agentSwitch.remoteError}
    </p>
  ) : null;
  if (agentSwitch.held) {
    // A request already in flight can't be called back, so Cancel waits for it, as below.
    return (
      <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1">
        <SwitchNote switching={agentSwitch.isSwitching} held />
        {agentSwitch.isSwitching ? null : <CancelSwitch onCancel={agentSwitch.cancelSwitch} />}
        {remoteError}
      </div>
    );
  }
  if (!agentSwitch.offered && !remoteError)
    return <SessionPromptRuntimeSelector canPrompt={canPrompt} />;
  return (
    <div className="flex min-w-0 max-w-full flex-wrap items-center gap-1">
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
      {remoteError}
      {agentSwitch.target ? (
        <div className="flex min-w-0 items-center gap-1">
          <SwitchNote switching={agentSwitch.isSwitching} />
          {agentSwitch.isSwitching ? null : <CancelSwitch onCancel={agentSwitch.cancelSwitch} />}
        </div>
      ) : (
        <SessionPromptRuntimeSelector canPrompt={canPrompt} />
      )}
    </div>
  );
}
