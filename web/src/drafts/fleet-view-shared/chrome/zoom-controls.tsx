/** Zoom out, the zoom itself, zoom in and fit all. The number follows the camera without a render. */
import { Maximize, Minus, Plus } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { Camera } from "../stage/camera";

const STEP = 1.3;

function percent(camera: Camera): string {
  return `${Math.round(camera.pose.zoom * 100)}%`;
}

export interface ZoomControlsProps {
  camera: Camera;
  onFitAll: () => void;
  /** A phone zooms with two fingers, so it keeps only the button that shows everything. */
  fitOnly?: boolean;
}

const PLATE =
  "flex items-center gap-0.5 rounded-lg bg-elevated p-1 shadow-[0_1px_4px_rgb(0_0_0/0.25)]";

export function ZoomControls({ camera, onFitAll, fitOnly = false }: ZoomControlsProps) {
  const zoomRef = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const write = () => {
      if (zoomRef.current) zoomRef.current.textContent = percent(camera);
    };
    write();
    return camera.subscribe(write);
  }, [camera, fitOnly]);

  const fit = (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label="Show every computer"
            onClick={onFitAll}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Maximize aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>Show every computer</TooltipContent>
    </Tooltip>
  );
  if (fitOnly) {
    return (
      <div className={PLATE} data-fv-chrome="">
        {fit}
      </div>
    );
  }
  return (
    <div className={PLATE} data-fv-chrome="">
      <Button
        aria-label="Zoom out"
        onClick={() => camera.zoomStep(1 / STEP)}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <Minus aria-hidden="true" />
      </Button>
      <Button
        aria-label="Zoom to 100%"
        className="w-12 px-0 tabular-nums"
        onClick={() => camera.zoomStep(1 / camera.pose.zoom)}
        size="sm"
        type="button"
        variant="quiet"
      >
        <span ref={zoomRef} />
      </Button>
      <Button
        aria-label="Zoom in"
        onClick={() => camera.zoomStep(STEP)}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <Plus aria-hidden="true" />
      </Button>
      {fit}
    </div>
  );
}
