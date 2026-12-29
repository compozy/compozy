/** The avatar of an agent on its tab and in its window head, as the production tab draws it. */
import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

import { LookAvatar } from "../../agent-avatars-shared/library/avatar";
import { lookOf } from "../data/looks";

const TILE_AGENT_MARK_SIZE = 16;

export function AgentTileMark({ name }: { name: string }) {
  return (
    <LookAvatar
      aria-hidden="true"
      label={name}
      look={lookOf(name)}
      quietIdle
      spriteUrl={profileSpriteUrl}
      size={TILE_AGENT_MARK_SIZE}
      state="unknown"
    />
  );
}
