import { useEffect, useState } from "react";

import type { PlaceStyleId } from "../contract";
import type { StagedPlaceStyle } from "../stage/stage-options";
import { loadedPlaceStyle, loadPlaceStyle } from "../styles";

export interface PlaceStyleLoad {
  /** The former style stays until the chunk of the next one arrives. Null: none is here yet. */
  style: StagedPlaceStyle | null;
  /** The chunk of the wanted style did not load. */
  failed: boolean;
  retry: () => void;
}

export function usePlaceStyle(id: PlaceStyleId): PlaceStyleLoad {
  const [style, setStyle] = useState(() => loadedPlaceStyle(id));
  const [failedId, setFailedId] = useState<PlaceStyleId | null>(null);
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    loadPlaceStyle(id).then(
      next => {
        if (active) setStyle(next);
      },
      () => {
        if (active) setFailedId(id);
      }
    );
    return () => {
      active = false;
    };
  }, [id, attempt]);
  return {
    style,
    failed: failedId === id && style?.id !== id,
    retry: () => {
      setFailedId(null);
      setAttempt(count => count + 1);
    },
  };
}
