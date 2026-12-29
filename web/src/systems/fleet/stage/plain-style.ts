/** A bare floor that proves the stage without a drawn place. It is not one of the three styles. */
import { PlainBackdrop, PlainGround, PlainThumbnail } from "./plain-floor";
import { project } from "./plain-grid";
import type { StagedPlaceStyle } from "./stage-options";

const Nothing = () => null;

export const plainStyle: StagedPlaceStyle = {
  id: "offices",
  name: "Plain",
  description: "A bare floor",
  metrics: {
    seatPitch: { u: 2.4, v: 2.4 },
    familyGap: 0.6,
    margin: 0.5,
    minPlace: { width: 5.4, depth: 5.4 },
    maxChildren: 12,
    placeGap: 36,
    project,
    overflow: { top: 56, right: 8, bottom: 22, left: 8 },
  },
  Ground: PlainGround,
  SeatBack: Nothing,
  SeatFront: Nothing,
  Backdrop: PlainBackdrop,
  Thumbnail: PlainThumbnail,
};
