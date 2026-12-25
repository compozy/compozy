import type { AgentAvatarAppearance } from "@compozy/ui";
import { Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";

import { SESSION_ROW_MARK_TOOLTIP_DELAY } from "./session-list-row-frame";

export interface SessionListAgentMarkProps {
  sessionId: string;
  label: string;
  appearance: AgentAvatarAppearance;
  /** The mark sits above the row's stretched target; a click activates the row as the target would. */
  onClick?: (event: React.MouseEvent<HTMLElement>) => void;
}

/** The tooltip keeps the full name available when the row has room only for the face. */
export function SessionListAgentMark({
  sessionId,
  label,
  appearance,
  onClick,
}: SessionListAgentMarkProps) {
  return (
    <Tooltip>
      <TooltipTrigger
        delay={SESSION_ROW_MARK_TOOLTIP_DELAY}
        render={
          <AgentMark
            aria-hidden="true"
            appearance={appearance}
            className="relative z-10 [&_[data-background=none]_[data-slot=sprite-icon]]:scale-125"
            data-testid={`session-agent-mark-${sessionId}`}
            label={label}
            onClick={onClick}
            quietIdle
            size={16}
            state="unknown"
          />
        }
      />
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}
