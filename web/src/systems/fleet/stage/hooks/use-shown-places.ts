/**
 * The places and characters in the drawn window. A move of the window that shows the same
 * characters gives the same objects back, so a drag renders only what appears or goes.
 */
import { useState } from "react";

import type { Rect } from "../camera";
import { shownPlaces, type ShownPlace } from "../cull";
import type { Scene } from "../scene";

const sameItems = <Item>(a: readonly Item[], b: readonly Item[]) =>
  a.length === b.length && a.every((item, index) => item === b[index]);

function reused(before: readonly ShownPlace[], next: readonly ShownPlace[]) {
  const items = next.map(item => {
    const old = before.find(({ place }) => place === item.place);
    return old && sameItems(old.seats, item.seats) ? old : item;
  });
  return sameItems(before, items) ? before : items;
}

function createShownStore() {
  let current: readonly ShownPlace[] = [];
  return {
    read: (scene: Scene, window: Rect, kept: ReadonlySet<string>) =>
      (current = reused(current, shownPlaces(scene, window, kept))),
  };
}

export function useShownPlaces(
  scene: Scene,
  window: Rect,
  kept: ReadonlySet<string>
): readonly ShownPlace[] {
  const [store] = useState(createShownStore);
  return store.read(scene, window, kept);
}
