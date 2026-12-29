import type { FleetSession, FleetSessionState, Species } from "../contract";

export type CharacterPose = "work" | "ask" | "sleep" | "done" | "failed" | "wait";

const POSE_OF_STATE: Readonly<Record<FleetSessionState, CharacterPose>> = {
  working: "work",
  needs_you: "ask",
  waiting: "wait",
  done: "done",
  failed: "failed",
  idle: "wait",
  asleep: "sleep",
};

/** An always-on agent rests awake. It sleeps when it is paused or its computer does not answer. */
export function poseOf(
  session: Pick<FleetSession, "state" | "alwaysOn">,
  online = true
): CharacterPose {
  if (session.alwaysOn?.pausedReason) return "sleep";
  if (session.alwaysOn && session.state === "asleep" && online) return "wait";
  return POSE_OF_STATE[session.state];
}

/** What each species stands for, in words. */
export const SPECIES_NAME: Readonly<Record<Species, string>> = {
  robot: "Claude",
  monster: "Codex",
  worker: "Gemini",
  visitor: "Other agent",
};

/** Pixels of one sprite file. Every sprite is a square of this side. */
export const SPRITE = 320;

/** The feet, as a share of the box. The ground point of a seat is here. */
export const FOOT = { x: 0.5, y: 0.9375 } as const;

/** Side of the box at zoom 1. The body itself is about 78% of it. */
export const CHILD_SIZE = 96;
export const LEADER_SIZE = 120;
/** An always-on agent. The body is larger, so its head is as large as the head beside it. */
export const AGENT_SIZE = 110;
export const AGENT_LEADER_SIZE = 126;
export const GROUP_SIZE = 72;

/** Top of the head in sprite pixels, and the tilt of the head in degrees. The crown sits here. */
export interface HeadPoint {
  x: number;
  y: number;
  tilt: number;
}

const head = (x: number, y: number, tilt = 0): HeadPoint => ({ x, y, tilt });

export const HEAD: Readonly<Record<Species, Readonly<Record<CharacterPose, HeadPoint>>>> = {
  robot: {
    work: head(158, 92),
    ask: head(168, 91, -3),
    sleep: head(163, 100, 5),
    done: head(161, 91),
    failed: head(166, 98),
    wait: head(156, 91),
  },
  monster: {
    work: head(160, 69),
    ask: head(158, 69),
    sleep: head(166, 82, 5),
    done: head(157, 68),
    failed: head(164, 76),
    wait: head(160, 68),
  },
  worker: {
    work: head(165, 59, 4),
    ask: head(164, 56, 4),
    sleep: head(161, 71, 3),
    done: head(166, 56, 4),
    failed: head(168, 64, 4),
    wait: head(163, 56, 4),
  },
  visitor: {
    work: head(156, 59),
    ask: head(148, 57, -4),
    sleep: head(166, 79, 6),
    done: head(163, 55),
    failed: head(166, 71),
    wait: head(162, 56),
  },
};
