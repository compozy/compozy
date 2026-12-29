import { createStoreLogic } from "@xstate/store";
import { persist, rehydrateStore } from "@xstate/store/persist";
import { useSelector } from "@xstate/store-react";

// Only the type: the map loads later, and the head of a window does not wait for it.
import type { PlaceStyleId } from "@/systems/fleet";

export const MAP_STYLE_STORAGE_KEY = "compozy:sessions:map-style:v1";

const STYLES: Readonly<Record<PlaceStyleId, true>> = { offices: true, city: true, islands: true };

interface MapStyleContext {
  styleId: PlaceStyleId;
}

function isPlaceStyle(value: unknown): value is PlaceStyleId {
  return typeof value === "string" && Object.hasOwn(STYLES, value);
}

const mapStyleLogic = createStoreLogic({
  context: (): MapStyleContext => ({ styleId: "offices" }),
  on: {
    styleChosen: (_context, event: { styleId: PlaceStyleId }) => ({ styleId: event.styleId }),
  },
});

export const mapStyleStore = mapStyleLogic.createStore().with(
  persist({
    name: MAP_STYLE_STORAGE_KEY,
    merge: (persisted: Partial<MapStyleContext>, current: MapStyleContext) =>
      isPlaceStyle(persisted.styleId) ? { styleId: persisted.styleId } : current,
  })
);

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === MAP_STYLE_STORAGE_KEY) void rehydrateStore(mapStyleStore);
  });
}

/** The place style of the map, and its setter. It is one preference for all windows (ADR-005). */
export function useMapStyle(): [PlaceStyleId, (id: PlaceStyleId) => void] {
  const styleId = useSelector(mapStyleStore, snapshot => snapshot.context.styleId);
  return [styleId, id => mapStyleStore.trigger.styleChosen({ styleId: id })];
}
