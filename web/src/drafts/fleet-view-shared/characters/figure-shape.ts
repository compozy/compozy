/**
 * The space that a figure takes, for the names, the cards and the lines around it. All numbers are
 * shares of the figure's size, from its feet: `x` goes right, and `top` goes up.
 */
import { BODY_BOX, HEAD_BOX } from "../../agent-avatars-shared/bodies/contract";
import { bodyOf } from "../../agent-avatars-shared/bodies/library";
import type { FleetSession } from "../contract";
import { lightOf } from "./light";
import { FOOT, poseOf } from "./poses";

export interface FigureShape {
  /** The face. No name covers it. */
  face: { x: number; width: number; top: number; height: number };
  /** Half of the width of the whole figure. */
  reach: number;
  /** Top of the head without a crown. */
  top: number;
}

const CHARACTER: FigureShape = {
  face: { x: 0, width: 0.4, top: 0.8, height: 0.44 },
  reach: 0.33,
  top: 0.86,
};

/** Capes, wings, rims and raised hands of the bodies end here. */
const AGENT_REACH = 0.42;
/** The drawn head inside its box. The chin can touch a name. */
const HEAD = { width: 0.8, rise: 0.96, height: 0.86 } as const;

/** `online`: its computer answers. */
export function shapeOf(session: FleetSession, online: boolean): FigureShape {
  if (!session.body || !lightOf(session, online)) return CHARACTER;
  const { chin } = bodyOf(session.body.body).rig(poseOf(session, online));
  const top = FOOT.y - (chin.y - HEAD_BOX * HEAD.rise) / BODY_BOX;
  const unit = HEAD_BOX / BODY_BOX;
  return {
    face: {
      x: chin.x / BODY_BOX - FOOT.x,
      width: HEAD.width * unit,
      top,
      height: HEAD.height * unit,
    },
    reach: AGENT_REACH,
    top,
  };
}
