/**
 * The scene of the map: the layout of the world and its seats. It is made again only when the
 * data, the style, the language, the shape of the view or the open groups change.
 */
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import type { FleetSnapshot, WorldPlan } from "../contract";
import { planWorld } from "../layout/world";
import { buildScene } from "../stage/build-scene";
import type { Scene } from "../stage/scene";
import { artRiseOf, type StagedPlaceStyle } from "../stage/stage-options";
import type { Size } from "./use-size";

/** The world keeps its shape while the view stays inside one of these aspect steps. */
const ASPECT_STEP = 0.25;
/** The labels need other ground when the height of the view leaves one of these steps. */
const HEIGHT_STEP = 120;
const NO_GROUPS: ReadonlySet<string> = new Set();

const heightStep = (height: number) =>
  Math.min(1080, Math.max(480, Math.round(height / HEIGHT_STEP) * HEIGHT_STEP));

const bucket = (aspect: number) =>
  Math.min(3, Math.max(0.5, Math.round(aspect / ASPECT_STEP) * ASPECT_STEP));

interface PlanMemory {
  key: string;
  /** The last plan with no open group. The world returns to it. */
  calm: WorldPlan | null;
}

export interface FleetScene {
  scene: Scene;
  /** Names the style and the shape of the world. Another key is another world. */
  worldKey: string;
  hasOpenGroups: boolean;
  openGroup: (groupId: string) => void;
  closeGroups: () => void;
}

export function useFleetScene(
  snapshot: FleetSnapshot,
  style: StagedPlaceStyle,
  size: Size
): FleetScene {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(NO_GROUPS);
  const aspect = bucket(size.whole / size.height);
  const viewHeight = heightStep(size.height);
  const worldKey = `${style.id}:${aspect}:${viewHeight}`;
  const [memory, setMemory] = useState<PlanMemory>({ key: worldKey, calm: null });
  const [planned, setPlanned] = useState<{ inputs: readonly unknown[]; scene: Scene } | null>(null);
  const inputs = [snapshot, style, worldKey, expanded, locale] as const;
  let scene = planned?.scene;
  if (!planned || !scene || inputs.some((input, index) => input !== planned.inputs[index])) {
    const previous = memory.key === worldKey ? memory.calm : null;
    const world = planWorld(snapshot, style.metrics, aspect, expanded, previous, {
      viewHeight,
      artRise: plan => artRiseOf(style, plan),
    });
    scene = buildScene(world, snapshot, style, locale);
    setPlanned({ inputs, scene });
    if (expanded.size === 0) setMemory({ key: worldKey, calm: world });
  }
  return {
    scene,
    worldKey,
    hasOpenGroups: expanded.size > 0,
    openGroup: groupId => setExpanded(now => new Set(now).add(groupId)),
    closeGroups: () => setExpanded(NO_GROUPS),
  };
}
