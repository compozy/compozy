/** The figure of one session: the head and the body of its agent, or the character of its provider. */
import type { CSSProperties } from "react";

import { BodyFigure, bodyOf } from "@compozy/ui/agent-bodies";

import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

import type { FleetSession } from "../contract";
import { Character } from "./character";
import { lightOf } from "./light";
import { CHILD_SIZE, poseOf } from "./poses";

export interface SessionFigureProps {
  session: FleetSession;
  /** Its computer answers. */
  online?: boolean;
  crown?: boolean;
  size?: number;
  far?: boolean;
  still?: boolean;
  className?: string;
  style?: CSSProperties;
}

export function SessionFigure({
  session,
  online = true,
  far,
  size = CHILD_SIZE,
  ...rest
}: SessionFigureProps) {
  const pose = poseOf(session, online);
  const light = lightOf(session, online);
  const { look, body } = session;
  if (!light || !look || !body) {
    return <Character {...rest} pose={pose} size={size} species={session.species} />;
  }
  return (
    <BodyFigure
      {...rest}
      body={bodyOf(body.body)}
      color={body.color}
      far={far}
      light={light}
      look={look}
      pose={pose}
      size={size}
      spriteUrl={profileSpriteUrl}
    />
  );
}
