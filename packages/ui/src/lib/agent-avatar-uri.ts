import {
  AGENT_AVATAR_EXPRESSION,
  agentAvatarHue,
  agentAvatarTones,
  type AgentAvatarAppearance,
  type AgentAvatarState,
} from "@compozy/client-core/identity";
import { idle, sad, sleepy, surprised, thinking } from "blobatar/expression";
import { blobatarUri } from "blobatar/uri";

const EXPRESSION = { idle, sad, sleepy, surprised, thinking };

export const AGENT_AVATAR_POSE: Record<AgentAvatarState, typeof idle> = {
  working: EXPRESSION[AGENT_AVATAR_EXPRESSION.working],
  "needs-you": EXPRESSION[AGENT_AVATAR_EXPRESSION["needs-you"]],
  failed: EXPRESSION[AGENT_AVATAR_EXPRESSION.failed],
  paused: EXPRESSION[AGENT_AVATAR_EXPRESSION.paused],
  idle: EXPRESSION[AGENT_AVATAR_EXPRESSION.idle],
  starting: EXPRESSION[AGENT_AVATAR_EXPRESSION.starting],
  unknown: EXPRESSION[AGENT_AVATAR_EXPRESSION.unknown],
};

const STATIC_BLOBATAR_CACHE_LIMIT = 512;
const staticBlobatarCache = new Map<string, string>();

/**
 * Pure cache of percent-encoded SVG data URIs for static generated avatars.
 * Shared across all mounted avatars so repeated faces do not recompute OKLCH palettes and SVG paths.
 */
export function staticAgentAvatarUri(
  appearance: Extract<AgentAvatarAppearance, { avatar: "generated" }>,
  state: AgentAvatarState,
  theme: "dark" | "light",
  drawn: number
): string {
  const poseKey = state === "unknown" || state === "starting" ? "idle" : state;
  const cacheKey = `${appearance.seed}\0${appearance.color ?? ""}\0${appearance.generation}\0${theme}\0${poseKey}\0${drawn}`;
  const cached = staticBlobatarCache.get(cacheKey);
  if (cached !== undefined) return cached;
  const uri = blobatarUri(appearance.seed, {
    expression: AGENT_AVATAR_POSE[state],
    hue: appearance.color ? agentAvatarHue(appearance.color) : undefined,
    size: drawn,
    traits: { tone: [...agentAvatarTones(appearance.generation, theme)] },
  });
  if (staticBlobatarCache.size >= STATIC_BLOBATAR_CACHE_LIMIT) {
    const oldest = staticBlobatarCache.keys().next().value;
    if (oldest !== undefined) staticBlobatarCache.delete(oldest);
  }
  staticBlobatarCache.set(cacheKey, uri);
  return uri;
}
