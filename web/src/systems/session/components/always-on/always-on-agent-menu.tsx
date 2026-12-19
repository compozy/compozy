import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useNavigate } from "@tanstack/react-router";
import { Archive, Bot, HeartPulse, Pause, Play } from "@compozy/ui/icons";

import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
} from "@compozy/ui";

import {
  agentInstanceBinding,
  agentInstanceDefinitionGone,
  agentInstanceResumeBlocked,
  useAgentInstanceActions,
  type AgentInstancePayload,
} from "@/systems/agent";

/** What you can do to the agent itself, from its session. */
export function AlwaysOnAgentMenu({
  instance,
  computerId,
}: {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
}) {
  const locale = useLocale();

  const navigate = useNavigate();
  const { archive, pause, resume } = useAgentInstanceActions(computerId);
  const paused = instance.state === "paused";
  const search = agentInstanceBinding(instance);
  const name = instance.agent_name;
  const openAgent = () => void navigate({ to: "/agents/$name", params: { name }, search });
  const openCheckIns = () =>
    void navigate({ to: "/agents/$name/$page", params: { name, page: "check-ins" }, search });
  return (
    <>
      <DropdownMenuSeparator />
      <DropdownMenuGroup>
        <DropdownMenuLabel>
          {m.session_background_always_on_agent({}, { locale })}
        </DropdownMenuLabel>
        {paused ? (
          <DropdownMenuItem
            disabled={agentInstanceResumeBlocked(instance)}
            onClick={() => resume(instance)}
          >
            <Play aria-hidden="true" />
            {m.session_background_resume({}, { locale })}
          </DropdownMenuItem>
        ) : (
          <DropdownMenuItem onClick={() => pause(instance)}>
            <Pause aria-hidden="true" />
            {m.session_background_pause({}, { locale })}
          </DropdownMenuItem>
        )}
        {isRemoteComputerId(computerId) || agentInstanceDefinitionGone(instance) ? null : (
          <>
            <DropdownMenuItem onClick={openAgent}>
              <Bot aria-hidden="true" />
              {m.session_background_open_agent({}, { locale })}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={openCheckIns}>
              <HeartPulse aria-hidden="true" />
              {m.session_background_heartbeat({}, { locale })}
            </DropdownMenuItem>
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => archive(instance)}>
          <Archive aria-hidden="true" />
          {m.session_background_archive({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuGroup>
    </>
  );
}
