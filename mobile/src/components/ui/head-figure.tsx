import type { AgentAvatarState, IdentityTheme } from "@compozy/client-core/identity";
import { SvgAst } from "react-native-svg";

import { agentHead, type CharacterAppearance } from "./agent-head-art";

export interface HeadFigureProps {
  /** Without a color, the character wears its own. */
  look: CharacterAppearance;
  /** Width and height in points. */
  size: number;
  state: AgentAvatarState;
  theme: IdentityTheme;
}

/** Draws the head of one character. It has no name for screen readers: the caller owns it. */
export function HeadFigure({ look, size, state, theme }: HeadFigureProps) {
  return (
    <SvgAst ast={agentHead(look, state, size, theme)} override={{ width: size, height: size }} />
  );
}
