/**
 * The three place styles. Each one is a chunk of its own with its drawings and its CSS, so the map
 * loads only the style that it shows.
 */
import type { PlaceStyleId } from "./contract";
import type { StagedPlaceStyle } from "./stage/stage-options";

export const PLACE_STYLE_IDS: readonly PlaceStyleId[] = ["offices", "city", "islands"];

const IMPORTS: Readonly<Record<PlaceStyleId, () => Promise<{ default: StagedPlaceStyle }>>> = {
  offices: () => import("./offices/style"),
  city: () => import("./city/style"),
  islands: () => import("./islands/style"),
};

const pending = new Map<PlaceStyleId, Promise<StagedPlaceStyle>>();
const loaded = new Map<PlaceStyleId, StagedPlaceStyle>();

/** The style when its chunk is already here, so a map that opens again draws at once. */
export function loadedPlaceStyle(id: PlaceStyleId): StagedPlaceStyle | null {
  return loaded.get(id) ?? null;
}

/** A chunk that failed is not kept, so the next call asks for it again. */
export function loadPlaceStyle(id: PlaceStyleId): Promise<StagedPlaceStyle> {
  const known = pending.get(id);
  if (known) return known;
  const request = IMPORTS[id]().then(
    ({ default: style }) => {
      loaded.set(id, style);
      return style;
    },
    (error: unknown) => {
      pending.delete(id);
      throw error;
    }
  );
  pending.set(id, request);
  return request;
}
