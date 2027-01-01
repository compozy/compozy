import {
  agentAvatarAppearance,
  defaultedAgentAppearance,
  FALLBACK_SYMBOL_COLOR,
  type AgentAppearance,
} from "@compozy/client-core/identity";
import { palette, traits } from "blobatar";

import { characterColor } from "./agent-head-art";

/** The tone of `agentAvatarColor` in packages/ui: saturated enough to name a hue. */
const GENERATED_FACE_COLOR_TONE = 0.7;

/** The one color that stands for the face of an agent, as in the web app. */
export function agentColor(agentName: string, saved: AgentAppearance | null): string {
  const look = agentAvatarAppearance(defaultedAgentAppearance(saved, agentName), agentName);
  if (look.color) return look.color;
  if (look.avatar === "character") return characterColor(look.character);
  if (look.avatar !== "generated") return FALLBACK_SYMBOL_COLOR;
  const hue = traits(look.seed, true).num("hue", 0, 360);
  return palette(hue, false, GENERATED_FACE_COLOR_TONE).head ?? FALLBACK_SYMBOL_COLOR;
}
