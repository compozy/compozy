"use client";

import { useEffect, useState } from "react";

import {
  loadReleaseSearchTexts,
  type ReleaseSearchTexts,
} from "@/components/changelog/release-search-api";

/** One request per page load. A failed request is forgotten, so the next list that mounts asks again. */
let pending: Promise<ReleaseSearchTexts | null> | null = null;

async function requestSearchTexts(): Promise<ReleaseSearchTexts | null> {
  try {
    return await loadReleaseSearchTexts();
  } catch (error) {
    console.warn("Release search text unavailable", error);
    pending = null;
    return null;
  }
}

function searchTexts(): Promise<ReleaseSearchTexts | null> {
  pending ??= requestSearchTexts();
  return pending;
}

/**
 * The text of every release, loaded the first time a reader searches, because it is larger
 * than the page. `undefined` until it arrives, `null` when the request failed.
 */
export function useReleaseSearchTexts(searching: boolean): ReleaseSearchTexts | null | undefined {
  const [texts, setTexts] = useState<ReleaseSearchTexts | null>();
  useEffect(() => {
    if (!searching) return;
    let active = true;
    void searchTexts().then(loaded => {
      if (active) setTexts(loaded);
    });
    return () => {
      active = false;
    };
  }, [searching]);
  return texts;
}

/** Test seam: forget the shared request. */
export function resetReleaseSearchTexts() {
  pending = null;
}
