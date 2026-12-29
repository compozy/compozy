/**
 * An always-on agent on the map: the head that a person chose, on the body that a person chose.
 * The feet stand at the same point as those of a provider character, so both use the same seats.
 */
import type { CSSProperties } from "react";

import { cn } from "@compozy/ui";

import crownUrl from "../../fleet-view-shared/characters/art/crown.webp";
import type { AgentLight } from "../../fleet-view-shared/characters/light";
import { FOOT } from "../../fleet-view-shared/characters/poses";
import { SleepMarks } from "../../fleet-view-shared/characters/sleep-marks";
import "../../fleet-view-shared/characters/characters.css";
import type { AgentLook, HeadMood } from "../contract";
import { AgentHead } from "../library/agent-head";
import { tonesOf } from "../library/tones";
import { BODY_BOX, HEAD_BOX, type BodyDefinition, type BodyId, type BodyPose } from "./contract";

const MOOD: Readonly<Record<BodyPose, HeadMood>> = {
  work: "working",
  ask: "asks",
  sleep: "asleep",
  done: "awake",
  failed: "problem",
  wait: "awake",
};

/** Far away the head grows from the chin. It uses its small drawing, and the stage scales it. */
const FAR_GROWTH = 1.24;
const FAR_DRAWN = 22;
/** A plate or a face from a name fills its box. A drawn head keeps air around it. */
const FIT: Readonly<Record<AgentLook["avatar"], number>> = {
  character: 1,
  generated: 0.92,
  emoji: 0.82,
  icon: 0.82,
};
/** A smaller look goes down by this share of its free space, so it sits on the collar. */
const DROP = 0.75;
const CROWN_WIDTH = 84;
/** The foot of the crown, in units below the top of the head box. A plate is lower than a head. */
const CROWN_FOOT = { head: 25, plate: 42 } as const;
/** A body with something over the head carries the crown on it. */
const CROWN_ON_BODY: Readonly<Partial<Record<BodyId, number>>> = { "outfits/astronaut": 4 };
/** The glass keeps its size, so the head in it keeps its size too. */
const FIXED_HEAD: ReadonlySet<BodyId> = new Set(["outfits/astronaut"]);

const VIEW_BOX = `0 0 ${BODY_BOX} ${BODY_BOX}`;
const share = (value: number) => `${(value / BODY_BOX) * 100}%`;

export interface BodyFigureProps {
  look: AgentLook;
  body: BodyDefinition;
  /** Without it, the body wears its own color. */
  color?: string;
  pose: BodyPose;
  /** Side of the square box in pixels. */
  size: number;
  /** `off`: the agent is paused or its computer does not answer. The whole figure is dim. */
  light?: AgentLight;
  /** The face. Without it, the pose and the light give one. */
  mood?: HeadMood;
  crown?: boolean;
  /** A larger head with its small drawing, for a map far away. */
  far?: boolean;
  /** Turns the quiet loops off, for crowded views and thumbnails. */
  still?: boolean;
  className?: string;
  style?: CSSProperties;
}

export function BodyFigure({
  look,
  body,
  color,
  pose,
  size,
  light = "on",
  mood: givenMood,
  crown = false,
  far = false,
  still = false,
  className,
  style,
}: BodyFigureProps) {
  const mood = givenMood ?? (light === "off" ? "asleep" : MOOD[pose]);
  const tones = tonesOf(color ?? body.color);
  const { chin, tilt, lamp } = body.rig(pose);
  const growth = far && !FIXED_HEAD.has(body.id) ? FAR_GROWTH : 1;
  const headSize = (HEAD_BOX / BODY_BOX) * size;
  const fit = FIT[look.avatar];
  const drop = headSize * (1 - fit) * DROP;
  const crownFoot =
    CROWN_ON_BODY[body.id] ?? (look.avatar === "character" ? CROWN_FOOT.head : CROWN_FOOT.plate);
  const drawn = far ? FAR_DRAWN : headSize;
  /** The box of the head. The head and the crown turn and grow together around the chin. */
  const box: CSSProperties = {
    left: share(chin.x - HEAD_BOX / 2),
    top: share(chin.y - HEAD_BOX),
    transform: `rotate(${tilt}deg) scale(${growth})`,
  };
  return (
    <span
      aria-hidden="true"
      className={cn("fv-character", className)}
      data-light={light}
      data-pose={pose}
      data-still={still || undefined}
      style={{ width: size, height: size, ...style }}
    >
      <span className="fv-shadow" />
      <span className="fv-body" style={{ transformOrigin: `${FOOT.x * 100}% ${FOOT.y * 100}%` }}>
        <svg className="fv-layer" viewBox={VIEW_BOX}>
          <body.Back pose={pose} tones={tones} />
        </svg>
        <span className="fv-head-box" style={box}>
          <span
            className="fv-head"
            style={{ transform: `translateY(${drop}px) scale(${(headSize / drawn) * fit})` }}
          >
            <AgentHead ground="map" look={look} mood={mood} size={drawn} />
          </span>
        </span>
        <svg className="fv-layer" viewBox={VIEW_BOX}>
          {body.Front ? <body.Front pose={pose} tones={tones} /> : null}
          <g className="fv-light" transform={`translate(${lamp.x} ${lamp.y})`}>
            <circle className="fv-light-glow" r={13} />
            <circle className="fv-light-bulb" r={far ? 8 : 6.5} />
            <circle className="fv-light-core" cx={-1.5} cy={-1.5} r={2.4} />
          </g>
        </svg>
        {crown ? (
          <span className="fv-head-box" style={box}>
            <img
              alt=""
              className="fv-crown-on-head"
              decoding="async"
              draggable={false}
              src={crownUrl}
              style={{
                bottom: `${(1 - crownFoot / HEAD_BOX) * 100}%`,
                width: `${(CROWN_WIDTH / HEAD_BOX) * 100}%`,
              }}
            />
          </span>
        ) : null}
      </span>
      {pose === "sleep" ? <SleepMarks /> : null}
    </span>
  );
}
