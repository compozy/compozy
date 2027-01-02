import * as moves from "@compozy/i18n/messages/agent_moves";
import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { useNavigate } from "@tanstack/react-router";
import { Archive, Bot, HeartPulse, MonitorUp, Pause, Play } from "@compozy/ui/icons";

import {
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
} from "@compozy/ui";

import {
  agentInstanceBinding,
  agentInstanceDefinitionGone,
  agentInstanceMoving,
  agentInstanceResumeBlocked,
  useAgentInstanceActions,
  type AgentInstancePayload,
} from "@/systems/agent";

import { requestAgentMoveDialog } from "../../hooks/use-agent-move-dialog-store";

/** An older computer has no move, and a browser on a hosted route never starts one. */
function canMoveAgent(instance: AgentInstancePayload): boolean {
  return instance.owner_generation !== undefined && !isHostedBrowserMode();
}

function MoveAgentItem({
  instance,
  computerId,
}: {
  instance: AgentInstancePayload;
  computerId?: ComputerId;
}) {
  const locale = useLocale();
  if (!canMoveAgent(instance)) return null;
  return (
    <DropdownMenuItem onClick={() => requestAgentMoveDialog("move", instance.id, computerId)}>
      <MonitorUp aria-hidden="true" />
      {moves.agent_moves_entry({}, { locale })}
    </DropdownMenuItem>
  );
}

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
  // The row above the composer owns a move that runs, with its steps and its actions.
  const moving = agentInstanceMoving(instance);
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
        {moving ? null : <MoveAgentItem computerId={computerId} instance={instance} />}
        <DropdownMenuSeparator />
        <DropdownMenuItem disabled={moving} onClick={() => archive(instance)}>
          <Archive aria-hidden="true" />
          {m.session_background_archive({}, { locale })}
        </DropdownMenuItem>
      </DropdownMenuGroup>
    </>
  );
}
