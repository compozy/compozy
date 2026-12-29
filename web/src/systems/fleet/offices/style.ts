/** Offices: every computer is a small open office. The leader has a desk on a raised platform. */
import type { StagedPlaceStyle } from "../stage/stage-options";
import { OfficesBackdrop } from "./backdrop";
import { HALF_HEIGHT, MARGIN, project, SEAT_PITCH, WALL_HEIGHT, WALL_THICKNESS } from "./iso";
import { Room } from "./room";
import { OfficeSeatBack, OfficeSeatFront } from "./seat-art";
import { OfficesThumbnail } from "./thumbnail";
import "./offices.css";
import "./scenery.css";

/** The outer corner of the two walls. */
const WALL_RISE = WALL_HEIGHT + WALL_THICKNESS * 2 * HALF_HEIGHT;
/** A home stands on a low base. A leader with a family stands much higher. */
const HOME_LEVEL = 0.25;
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
    placeGap: 30,
    project,
    overflow: { top: 40, right: 12, bottom: 22, left: 12 },
  },
  stage: { nameDrop: { leader: 22, child: 13 }, artRise: WALL_RISE },
  Ground: Room,
  SeatBack: OfficeSeatBack,
  SeatFront: OfficeSeatFront,
  Backdrop: OfficesBackdrop,
  Thumbnail: OfficesThumbnail,
};
