import { AgentFace, type AgentFaceProps } from "@/components/ui";
import type { SessionRef } from "@/data/sessions";
import { SessionAgentFace } from "@/features/agents/session-agent-face";

export interface TranscriptFaceProps extends Pick<AgentFaceProps, "size" | "state"> {
  /** The session of the transcript. Its computer and project know the saved face of the agent. */
  session: SessionRef | null;
  agentName: string;
}

/** The face of an agent beside its name. Screen readers read the name only. */
export function TranscriptFace({ session, agentName, size, state }: TranscriptFaceProps) {
  if (!session)
    return <AgentFace agent={{ name: agentName }} size={size} state={state} decorative />;
  return (
    <SessionAgentFace
      computerId={session.computerId}
      workspaceId={session.workspaceId}
      agentName={agentName}
      size={size}
      state={state}
      decorative
    />
  );
}
