import { useState } from "react";

import type { TeamImage } from "../lib/team-run/types";
import { usePanelBlockHost } from "./use-panel-block-host";

/** An image with the URLs that the browser can load. `null` is a reference that the host refused. */
export interface TeamImageView extends TeamImage {
  src: string | null;
  originalSrc: string | null;
  beforeSrc: string | null;
}

export interface UseTeamImagesResult {
  images: readonly TeamImageView[];
  /** Loads a failed image again. */
  retry: (id: string) => void;
}

/** Resolves the references of the extension to URLs of this origin. */
export function useTeamImages(images: readonly TeamImage[]): UseTeamImagesResult {
  const { assetUrl } = usePanelBlockHost();
  const [attempts, setAttempts] = useState<Readonly<Record<string, number>>>({});
  const resolve = (asset: string | undefined, id: string) =>
    asset === undefined ? null : (assetUrl?.(asset, attempts[id] ?? 0) ?? null);
  return {
    images: images.map(image => ({
      ...image,
      src: resolve(image.asset, image.id),
      originalSrc: resolve(image.original ?? image.asset, image.id),
      beforeSrc: resolve(image.before, image.id),
    })),
    retry: id => setAttempts(previous => ({ ...previous, [id]: (previous[id] ?? 0) + 1 })),
  };
}
