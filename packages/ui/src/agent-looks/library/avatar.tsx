/** The avatar of an agent, with the name `look` that the library uses for an appearance. */
import { AgentAvatar, type AgentAvatarProps } from "../../components/custom/agent-avatar";
import type { AgentLook } from "../contract";

export interface LookAvatarProps extends Omit<AgentAvatarProps, "appearance"> {
  look: AgentLook;
}

export function LookAvatar({ look, ...props }: LookAvatarProps) {
  return <AgentAvatar {...props} appearance={look} />;
}
