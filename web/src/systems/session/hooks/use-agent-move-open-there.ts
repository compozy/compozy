import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";

import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  agentInstanceBinding,
  agentInstanceOptions,
  ensureAgentInstanceMain,
  type AgentInstancePayload,
} from "@/systems/agent";

import { agentThereErrorText, startedMainSession } from "../lib/agent-move-there";
import type { SessionPayload } from "../types";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

/** The computer that has the agent, by its account ID. */
export interface AgentMoveOwner {
  id: string;
  name: string;
}

/** A paused agent on another computer, which has no conversation there yet. */
export interface AgentPausedThere {
  instance: AgentInstancePayload;
  computerId: ComputerId;
  owner: AgentMoveOwner;
}

export interface AgentMoveOpenThereInput {
  instanceId: string;
  agent: string;
  openInThisWindow?: (session: SessionPayload) => void;
  /** Nothing can open there without a resume, and only the person can ask for it. */
  onPaused: (there: AgentPausedThere) => void;
  onOpened?: () => void;
}

/**
 * **Open there**: reads the agent on the computer that has it now and shows its main session in
 * this window. The ID of the agent is the same on both computers. It never resumes the agent: one
 * that is paused without a main session shows its page on this computer, or the reason.
 */
export function useAgentMoveOpenThere(input: AgentMoveOpenThereInput) {
  const { instanceId, agent, openInThisWindow, onPaused, onOpened } = input;
  const locale = useLocale();
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const computers = useSessionMoveComputers();
  const retarget = useSessionMoveRetarget(openInThisWindow);
  // react-doctor-disable-next-line react-doctor/query-mutation-missing-invalidation -- This reads the agent of another computer through the query cache. A new main session arrives with the events of that computer.
  const open = useMutation({
    mutationFn: async (owner: AgentMoveOwner): Promise<AgentPausedThere | null> => {
      const computerId = computers.scope(owner.id);
      const read = () =>
        queryClient.fetchQuery({ ...agentInstanceOptions(instanceId, computerId), staleTime: 0 });
      const instance = await read();
      if (!instance.main_session_id && instance.state === "paused") {
        return { instance, computerId, owner };
      }
      const sessionId =
        instance.main_session_id ||
        (await startedMainSession({
          read,
          ensureMain: current => ensureAgentInstanceMain(current, computerId),
        }));
      await retarget({ computerId, sessionId });
      return null;
    },
    onSuccess: there => {
      if (there && isRemoteComputerId(there.computerId)) {
        onPaused(there);
        return;
      }
      onOpened?.();
      if (!there) return;
      void navigate({
        to: "/agents/$name",
        params: { name: there.instance.agent_name },
        search: agentInstanceBinding(there.instance),
      });
    },
    onError: (error, owner) => {
      toast.error(m.agent_moves_open_failed({ agent, target: owner.name }, { locale }), {
        description: agentThereErrorText(error, owner.name, locale),
      });
    },
  });
  return { open: open.mutate, pending: open.isPending };
}
