import { AgentAvatar, type AgentAvatarProps } from "@compozy/ui";

import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

/** `AgentAvatar` bound to the app's Lucide sprite: every agent mark in `web/` goes through it. */
export function AgentMark(props: Omit<AgentAvatarProps, "spriteUrl">) {
  return <AgentAvatar spriteUrl={profileSpriteUrl} {...props} />;
}
