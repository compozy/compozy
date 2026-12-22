import {
  AGENT_AVATAR_EXPRESSION,
  agentAvatarHue,
  agentAvatarTones,
  formatHexColor,
  parseHexColor,
  type AgentAvatarAppearance,
  type AgentAvatarState,
  type IdentityTheme,
} from "@compozy/client-core/identity";
import { idle, sad, sleepy, surprised, thinking } from "blobatar/expression";
import { _marks as drawMarks } from "blobatar/internal";

const EXPRESSION = { idle, sad, sleepy, surprised, thinking };

export type FaceMarks = ReturnType<typeof drawMarks>;
export type GeneratedAppearance = Extract<AgentAvatarAppearance, { avatar: "generated" }>;

const CACHE_LIMIT = 512;
const cache = new Map<string, FaceMarks>();

/**
 * The shapes of one generated face. The same agent shows in many rows, so a face that was drawn
 * once comes from memory: no palette and no path is computed again while a list scrolls.
 */
export function faceMarks(
  appearance: GeneratedAppearance,
  state: AgentAvatarState,
  theme: IdentityTheme
): FaceMarks {
  const expression = AGENT_AVATAR_EXPRESSION[state];
  const saved = appearance.color ? parseHexColor(appearance.color) : null;
  const color = saved ? formatHexColor(saved) : undefined;
  const key = [appearance.seed, color, appearance.generation, theme, expression].join("\0");
  const known = cache.get(key);
  if (known) return known;
  const marks = drawMarks(appearance.seed, {
    expression: EXPRESSION[expression],
    hue: color ? agentAvatarHue(color) : undefined,
    traits: { tone: [...agentAvatarTones(appearance.generation, theme)] },
  });
  if (cache.size >= CACHE_LIMIT) {
    const oldest = cache.keys().next().value;
    if (oldest !== undefined) cache.delete(oldest);
  }
  cache.set(key, marks);
  return marks;
}
