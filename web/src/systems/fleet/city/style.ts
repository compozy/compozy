/** The City style: each computer is a block, and each session stands on a roof. */
import type { StagedPlaceStyle } from "../stage/stage-options";
import { CityBackdrop } from "./backdrop";
import { CityBlock } from "./block";
import { BuildingBack, BuildingFront } from "./building";
import "./city.css";
import { metrics, NAME_DROP } from "./geometry";
import { artRise } from "./rise";
import { CityThumbnail } from "./thumbnail";

export const placeStyle: StagedPlaceStyle = {
  id: "city",
  name: "City",
  description: "Blocks with roofs",
  metrics,
  stage: {
    familyLines: "over",
    nameDrop: NAME_DROP,
    artRise,
  },
  Ground: CityBlock,
  SeatBack: BuildingBack,
  SeatFront: BuildingFront,
  Backdrop: CityBackdrop,
  Thumbnail: CityThumbnail,
};
