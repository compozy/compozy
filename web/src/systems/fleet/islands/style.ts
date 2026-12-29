/** The Islands style: each computer is an island in quiet water. */
import type { StagedPlaceStyle } from "../stage/stage-options";
import { metrics } from "./geometry";
import { IslandGround, Sea } from "./ground";
import { HomeArt } from "./home";
import { artRise } from "./island";
import { IslandThumbnail } from "./thumbnail";

const Nothing = () => null;

export const placeStyle: StagedPlaceStyle = {
  id: "islands",
  name: "Islands",
  description: "Land in quiet water",
  metrics,
  Ground: IslandGround,
  SeatBack: HomeArt,
  SeatFront: Nothing,
  Backdrop: Sea,
  Thumbnail: IslandThumbnail,
  stage: { artRise },
};
