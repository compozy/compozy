// @compozy/client-core/identity: the pure half of an agent's face, shared by `AgentAvatar` in
// packages/ui and `AgentFace` in mobile. It draws nothing.

export {
  AGENT_AVATAR_EXPRESSION,
  BARE_SYMBOL_GROWTH,
  BODY_FILL,
  EMOJI_SCALE,
  FALLBACK_SYMBOL_COLOR,
  ICON_SCALE,
  agentAvatarAppearance,
  defaultedAgentAppearance,
  humanizeAgentSlug,
  parseAgentAppearance,
  type AgentAppearance,
  type AgentAvatarAppearance,
  type AgentAvatarBackground,
  type AgentAvatarState,
  type AgentBodyAppearance,
} from "./agent-appearance";
export {
  AGENT_AVATAR_TONES,
  agentAvatarHue,
  agentAvatarTones,
  type AgentAvatarGeneration,
} from "./agent-avatar-tones";
export {
  AGENT_BODY_IDS,
  AGENT_CHARACTER_IDS,
  isAgentBodyId,
  isAgentCharacterId,
  type AgentBodyGroup,
  type AgentBodyId,
  type AgentCharacterFamily,
  type AgentCharacterId,
} from "./agent-look-ids";
export {
  AA_NON_TEXT_CONTRAST,
  AA_TEXT_CONTRAST,
  compositeOver,
  contrastRatio,
  formatHexColor,
  mixColors,
  parseHexColor,
  parseRgbaColor,
  relativeLuminance,
  type Rgb,
} from "./contrast";
export {
  IDENTITY_FALLBACK_COLOR,
  IDENTITY_SURFACE_TOKEN,
  IDENTITY_SURFACE_VALUE,
  IDENTITY_SURFACE_VALUES,
  identityColorsFor,
  identityInkOn,
  identityPlateFor,
  identitySurfaceFor,
  identitySurfaceRgb,
  type IdentityColors,
  type IdentityInk,
  type IdentityTheme,
} from "./identity-palette";
export { writerInk, writerInkShare } from "./writer-ink";
