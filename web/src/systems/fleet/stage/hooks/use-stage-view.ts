/**
 * The nodes of the map, its camera with the pointer input, and what React reads from them: the
 * coarse camera values, the view at rest and the character under the pointer.
 */
import { useLayoutEffect, useRef, type RefObject } from "react";

import type { Camera } from "../camera";
import type { Readout } from "../readout";
import { useCameraInput } from "./use-camera-input";
import { useHovered, type Hovered } from "./use-hovered";
import { useReadout } from "./use-readout";
import { useRestView, type RestView } from "./use-rest-view";

export interface StageView {
  stageRef: RefObject<HTMLDivElement | null>;
  layerRef: RefObject<HTMLDivElement | null>;
  readout: Readout;
  hovered: Hovered;
  rest: RestView | null;
}

export interface StageViewInput {
  camera: Camera;
  /** The controls over the map. The view at rest looks at them again when they change. */
  controls: unknown;
  /** World pixels that the drawn window can add around the view. */
  reach: number;
  /** The owner wants less motion, so the camera moves without a flight. */
  still: boolean;
}

export function useStageView({ camera, controls, reach, still }: StageViewInput): StageView {
  const stageRef = useRef<HTMLDivElement>(null);
  const layerRef = useRef<HTMLDivElement>(null);
  const readout = useReadout(camera, reach);
  const hovered = useHovered(stageRef);
  const rest = useRestView(camera, stageRef, controls);
  useLayoutEffect(() => camera.setStill(still), [camera, still]);
  useLayoutEffect(() => camera.attach(stageRef.current!, layerRef.current!), [camera]);
  useCameraInput(camera, stageRef);
  return { stageRef, layerRef, readout, hovered, rest };
}
