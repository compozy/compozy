/**
 * The words of the map. The plan has its own hook, so it runs only when one of these inputs
 * changes. A drag changes none of them.
 */
import { useLocale } from "@compozy/i18n/react";

import type { Detail, FleetSnapshot } from "../../contract";
import type { Camera, Rect } from "../camera";
import { NO_LABELS, planLabels, type LabelPlan } from "../labels";
import { markerRect, markerSpots } from "../marker-spots";
import type { Scene } from "../scene";
import { useFontReady } from "./use-font-ready";
import type { RestView } from "./use-rest-view";

const NO_MARKERS: readonly Rect[] = [];

export interface LabelPlanInput {
  scene: Scene;
  snapshot: FleetSnapshot;
  camera: Camera;
  zoom: number;
  detail: Detail;
  rest: RestView | null;
  /** The drawn part of the world, or null when the plan is for the view at rest. */
  window: Rect | null;
  selectedId: string | null;
}

export function useLabelPlan({
  scene,
  snapshot,
  camera,
  zoom,
  detail,
  rest,
  window,
  selectedId,
}: LabelPlanInput): LabelPlan {
  const locale = useLocale();
  const fontReady = useFontReady();
  if (!fontReady) return NO_LABELS;
  const markers = rest
    ? markerSpots(camera, scene.asking, rest.controls).map(markerRect)
    : NO_MARKERS;
  const { links } = scene;
  return planLabels({
    scene,
    snapshot,
    links,
    locale,
    zoom,
    detail,
    width: rest?.view.width ?? camera.viewport.width,
    rest,
    window,
    markers,
    selectedId,
  });
}
