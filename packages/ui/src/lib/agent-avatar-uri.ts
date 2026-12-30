import {
  AGENT_AVATAR_EXPRESSION,
  FALLBACK_SYMBOL_COLOR,
  agentAvatarHue,
  agentAvatarTones,
  type AgentAvatarAppearance,
  type AgentAvatarState,
} from "@compozy/client-core/identity";
import { palette, traits } from "blobatar";
import { idle, sad, sleepy, surprised, thinking } from "blobatar/expression";
import { blobatarUri } from "blobatar/uri";

import { characterEntryOf } from "../agent-looks/entries";

/** Mid-deep Blobatar tone (OKLCh L=0.62, C=0.165) used to derive a saturated swatch for a seed's hue. */
const GENERATED_FACE_COLOR_TONE = 0.7;

/**
 * The representative `#rrggbb` color of an agent's face across all appearance kinds:
 * explicit color, character catalog color, symbol fallback, or the Blobatar seed's hue swatch.
 */
export function agentAvatarColor(appearance: AgentAvatarAppearance): string | undefined {
  switch (appearance.avatar) {
    case "character":
      return appearance.color ?? characterEntryOf(appearance.character)?.color;
    case "icon":
    case "emoji":
      return appearance.color ?? FALLBACK_SYMBOL_COLOR;
    case "generated": {
      if (appearance.color) return appearance.color;
      const hue = traits(appearance.seed, true).num("hue", 0, 360);
      return palette(hue, false, GENERATED_FACE_COLOR_TONE).head;
    }
  }
}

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
