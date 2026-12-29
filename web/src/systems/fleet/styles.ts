/**
 * The three place styles. A lane exports `placeStyle` from `<lane>/style.ts` and it appears here
 * without a change to this file. A lane that is not ready uses the plain floor.
 */
import type { PlaceStyleId } from "./contract";
import { plainStyle } from "./stage/plain-style";
import type { StagedPlaceStyle } from "./stage/stage-options";

const LANES = import.meta.glob<StagedPlaceStyle>("./{offices,city,islands}/style.ts", {
  eager: true,
  import: "placeStyle",
});

const FALLBACK: Readonly<Record<PlaceStyleId, StagedPlaceStyle>> = {
  offices: { ...plainStyle, id: "offices", name: "Offices", description: "Rooms with desks" },
  city: { ...plainStyle, id: "city", name: "City", description: "Blocks with roofs" },
  islands: { ...plainStyle, id: "islands", name: "Islands", description: "Land in quiet water" },
};

export const PLACE_STYLE_IDS: readonly PlaceStyleId[] = ["offices", "city", "islands"];

export function placeStyle(id: PlaceStyleId): StagedPlaceStyle {
  return LANES[`./${id}/style.ts`] ?? FALLBACK[id];
}
