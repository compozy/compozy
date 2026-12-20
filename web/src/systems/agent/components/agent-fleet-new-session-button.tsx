import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { MessageSquare } from "@compozy/ui/icons";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

export interface AgentFleetNewSessionButtonProps {
  agentName: string;
  disabled?: boolean;
  inCard?: boolean;
  onNewSession: (agentName: string) => void;
}

function AgentFleetNewSessionButton({
  agentName,
  disabled = false,
  inCard = false,
  onNewSession,
}: AgentFleetNewSessionButtonProps) {
  const locale = useLocale();

  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={m.agent_new_session_with_agent_name({ agent_name: agentName }, { locale })}
            className={inCard ? "relative z-1" : undefined}
            data-testid={`agent-fleet-new-session-${agentName}`}
            disabled={disabled}
            onClick={event => {
              event.preventDefault();
              event.stopPropagation();
              onNewSession(agentName);
            }}
            size="icon-sm"
            type="button"
            variant={inCard ? "secondary" : "quiet"}
          >
            <MessageSquare aria-hidden="true" />
          </Button>
        }
      />
      <TooltipContent>{m.agent_start_a_session({}, { locale })}</TooltipContent>
    </Tooltip>
  );
}

export { AgentFleetNewSessionButton };
