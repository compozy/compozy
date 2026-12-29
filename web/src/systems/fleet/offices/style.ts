/** Offices: every computer is a small open office. The leader has a desk on a raised platform. */
import type { StagedPlaceStyle } from "../stage/stage-options";
import { OfficesBackdrop } from "./backdrop";
import {
  HALF_HEIGHT,
  LEVEL,
  MARGIN,
  project,
  SEAT_PITCH,
  WALL_HEIGHT,
  WALL_THICKNESS,
} from "./iso";
import { Room } from "./room";
import { OfficeSeatBack, OfficeSeatFront } from "./seat-art";
import { OfficesThumbnail } from "./thumbnail";
import "./offices.css";
import "./scenery.css";

/** The outer corner of the two walls. */
const WALL_RISE = WALL_HEIGHT + WALL_THICKNESS * 2 * HALF_HEIGHT;
/** A home stands on a low base. A leader with a family stands much higher. */
const HOME_LEVEL = 0.25;
/**
 * World pixels between two offices. The question card of a session in the back row stands about
 * 60 pixels over the wall at 90 % zoom. A slanted edge gives 1.13 pixels of height for each pixel
 * of this gap, so the card does not reach the office behind. A card keeps its size on the screen,
 * so at a lower zoom the stage must choose another side for it.
 */
const PLACE_GAP = 60;
const MIN_SIDE = SEAT_PITCH * 2 + MARGIN * 2;

export const placeStyle: StagedPlaceStyle = {
  id: "offices",
  name: "Offices",
  description: "Rooms with desks",
  metrics: {
    seatPitch: { u: SEAT_PITCH, v: SEAT_PITCH },
    familyGap: 0.7,
    margin: MARGIN,
    minPlace: { width: MIN_SIDE, depth: MIN_SIDE },
    maxChildren: 12,
    homeLevel: HOME_LEVEL,
    placeGap: PLACE_GAP,
    project,
    // The layout already counts the height of a leader. The corner of the walls is higher.
    overflow: { top: Math.ceil(WALL_RISE - LEVEL), right: 12, bottom: 22, left: 12 },
  },
  stage: { nameDrop: { leader: 22, child: 13 }, artRise: WALL_RISE },
  Ground: Room,
  SeatBack: OfficeSeatBack,
  SeatFront: OfficeSeatFront,
  Backdrop: OfficesBackdrop,
  Thumbnail: OfficesThumbnail,
};

/** For a dynamic import, so the drawing and its styles are a chunk of their own. */
export default placeStyle;
