/** The types of the bodies that carry the head of an agent on the map. */
import type { ReactNode } from "react";

import type { BodyEntry, CatalogBodyId } from "../catalog";
import type { CharacterTones } from "../contract";

export type BodyGroup = "outfits" | "rides" | "odd";
export type BodyId = `${BodyGroup}/${string}`;
export type BodyPose = "work" | "ask" | "sleep" | "done" | "failed" | "wait";

/** The body that a person chooses. Without a color, it wears its own. */
export interface BodyLook {
  body: BodyId;
  /** `#rrggbb` */
  color?: string;
}

/** All points are in the body box: 240 x 240. The feet stand at (120, 225). */
export const BODY_BOX = 240;
/** The head is drawn 1:1, in its own box of 120 x 120. */
export const HEAD_BOX = 120;

export interface BodyRig {
  /** The bottom middle of the head box. The head turns around this point. */
  chin: { x: number; y: number };
  /** Degrees. */
  tilt: number;
  /** Middle of the cyan light of an always-on agent. */
  lamp: { x: number; y: number };
}

export interface BodyDrawingProps {
  tones: CharacterTones;
  pose: BodyPose;
}

/** What the folders of the bodies draw. */
export interface BodyArt {
  rig: (pose: BodyPose) => BodyRig;
  /** Behind the head. */
  Back: (props: BodyDrawingProps) => ReactNode;
  /** In front of the head: a collar, a rim, hands or glass. */
  Front?: (props: BodyDrawingProps) => ReactNode;
}

/** One drawing for each body of a group in the catalog. */
export type BodyArtOf<Group extends BodyGroup> = Readonly<
  Record<Extract<CatalogBodyId, `${Group}/${string}`>, BodyArt>
>;

/** An entry of the catalog with its drawing. `bodyName` gives its name on the screen. */
export interface BodyDefinition extends BodyEntry, BodyArt {}
