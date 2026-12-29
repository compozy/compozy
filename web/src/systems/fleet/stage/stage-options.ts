/**
 * What a style can tell the stage in addition to the contract. Every field is optional; the plain
 * numbers fit a character that stands on a flat floor.
 */
import type { PlacePlan, PlaceStyle } from "../contract";

export interface StageOptions {
  /** `over` draws the family lines above the seat art, for styles whose seats are tall. */
  familyLines?: "under" | "over";
  /**
   * World pixels from the ground point of a seat down to the top of its name. `home` is for the home
   * of an always-on agent, whose name can stand on a sign. Without it a home uses `leader`.
   */
  nameDrop?: { leader: number; child: number; home?: number };
  /** World pixels that lift the feet above the ground point, such as the seat of a chair. */
  lift?: { leader: number; child: number };
  /**
   * World pixels from the top corner of the floor up to the top of the art behind it, such as a
   * wall or a tree. The label of the place stands above it.
   */
  artRise?: number | ((plan: PlacePlan) => number);
}

export interface StagedPlaceStyle extends PlaceStyle {
  stage?: StageOptions;
}

export interface ResolvedStageOptions {
  familyLines: "under" | "over";
  nameDrop: { leader: number; child: number; home?: number };
  lift: { leader: number; child: number };
  artRise: number | ((plan: PlacePlan) => number);
}

const DEFAULTS: ResolvedStageOptions = {
  familyLines: "under",
  nameDrop: { leader: 12, child: 10 },
  lift: { leader: 0, child: 0 },
  artRise: 0,
};

export function stageOptions(style: StagedPlaceStyle): ResolvedStageOptions {
  return { ...DEFAULTS, ...style.stage };
}

/** World pixels from the top corner of the floor of `plan` up to its label. */
export function artRiseOf(style: StagedPlaceStyle, plan: PlacePlan): number {
  const { artRise } = stageOptions(style);
  return typeof artRise === "number" ? artRise : artRise(plan);
}
