import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import {
  agentInstanceOptions,
  ensureAgentInstanceMain,
  invalidateAgentInstances,
  resumeAgentInstance,
} from "@/systems/agent";

import { agentThereErrorText, startedMainSession } from "../lib/agent-move-there";
import type { SessionPayload } from "../types";
import type { AgentPausedThere } from "./use-agent-move-open-there";
import { useSessionMoveComputers } from "./use-session-move-computers";
import { useSessionMoveRetarget } from "./use-session-move-retarget";

/**
 * **Resume and open** for an agent that is paused on another computer. Each try reads the agent
 * again, so an answer that was lost after the resume never resumes it a second time.
 */
export function useAgentMoveResumeThere({
  there,
  openInThisWindow,
  onOpened,
}: {
  there: AgentPausedThere;
  openInThisWindow?: (session: SessionPayload) => void;
  onOpened: () => void;
}) {
  const { instance, computerId, owner } = there;
  const locale = useLocale();
  const queryClient = useQueryClient();
  const computers = useSessionMoveComputers();
  const retarget = useSessionMoveRetarget(openInThisWindow);
  const resume = useMutation({
    mutationFn: async () => {
      const read = () =>
        queryClient.fetchQuery({ ...agentInstanceOptions(instance.id, computerId), staleTime: 0 });
      const current = await read();
      // A main session opens as it is, and the agent stays paused.
      if (!current.main_session_id && current.state === "paused") {
        await resumeAgentInstance(current, computerId);
      }
      const sessionId =
        current.main_session_id ||
        (await startedMainSession({
          read,
          ensureMain: next => ensureAgentInstanceMain(next, computerId),
        }));
      await retarget({ computerId, sessionId });
    },
    onSuccess: onOpened,
    onSettled: () => invalidateAgentInstances(queryClient, computerId),
  });
  const computer = computers.linked.find(({ id }) => id === owner.id);
  return {
    /** A computer that does not answer can still permit it, so only a known refusal counts. */
    permitted: computer?.status !== "connected" || computer.scopes.includes("settings:write"),
    error: agentThereErrorText(resume.error, owner.name, locale),
    pending: resume.isPending,
    onResume: () => resume.mutate(),
  };
}
