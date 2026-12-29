/**
 * One character of the fleet. The feet stand at `FOOT` of the square box, for every species and
 * pose, so a place only needs the ground point of a seat.
 */
import type { CSSProperties } from "react";

import { cn } from "@compozy/ui";

import type { Species } from "../contract";
import crownUrl from "./art/crown.webp";
import { CROWN_SEAT, CROWN_WIDTH } from "./crown";
import { SleepMarks } from "./sleep-marks";
import { spriteUrl } from "./sprites";
import { CHILD_SIZE, FOOT, HEAD, SPRITE, type CharacterPose } from "./poses";
import "./characters.css";

export interface CharacterProps {
  species: Species;
  pose: CharacterPose;
  /** Only leaders wear the crown. */
  crown?: boolean;
  /** Side of the square box in pixels. */
  size?: number;
  /** Turns the quiet loops off, for crowded views and thumbnails. */
  still?: boolean;
  className?: string;
  style?: CSSProperties;
}

export function Character({
  species,
  pose,
  crown = false,
  size = CHILD_SIZE,
  still = false,
  className,
  style,
}: CharacterProps) {
  const top = HEAD[species][pose];
  return (
    <span
      aria-hidden="true"
      className={cn("fv-character", className)}
      data-pose={pose}
      data-still={still || undefined}
      style={{ width: size, height: size, ...style }}
    >
      <span className="fv-shadow" />
      <span className="fv-body" style={{ transformOrigin: `${FOOT.x * 100}% ${FOOT.y * 100}%` }}>
        <img
          alt=""
          className="fv-sprite"
          decoding="async"
          draggable={false}
          height={SPRITE}
          src={spriteUrl(species, pose)}
          width={SPRITE}
        />
        {crown ? (
          <img
            alt=""
            className="fv-sprite fv-crown"
            decoding="async"
            draggable={false}
            src={crownUrl}
            style={{
              left: `${(top.x / SPRITE) * 100}%`,
              top: `${(top.y / SPRITE) * 100}%`,
              width: `${CROWN_WIDTH * 100}%`,
              transform: `translate(-50%, -${CROWN_SEAT * 100}%) rotate(${top.tilt}deg)`,
            }}
          />
        ) : null}
      </span>
      {pose === "sleep" ? <SleepMarks /> : null}
    </span>
  );
}
