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
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={`New session with ${agentName}`}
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
      <TooltipContent>Start a session</TooltipContent>
    </Tooltip>
  );
}

export { AgentFleetNewSessionButton };
