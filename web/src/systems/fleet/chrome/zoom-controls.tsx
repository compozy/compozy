/** Zoom out, the zoom itself, zoom in and fit all. The number follows the camera without a render. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { Maximize, Minus, Plus } from "@compozy/ui/icons";
import { useEffect, useRef } from "react";

import { Button, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import type { Camera } from "../stage/camera";
import { PLATE } from "./plate";

const STEP = 1.3;

function percentIn(locale: Locale): (zoom: number) => string {
  const format = new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 0 });
  return zoom => format.format(zoom);
}

export interface ZoomControlsProps {
  camera: Camera;
  onFitAll: () => void;
  /** A phone zooms with two fingers, so it keeps only the button that shows everything. */
  fitOnly?: boolean;
}

const ROW = cn(PLATE, "flex items-center gap-0.5 p-1");

export function ZoomControls({ camera, onFitAll, fitOnly = false }: ZoomControlsProps) {
  const locale = useLocale();
  const zoomRef = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    const percent = percentIn(locale);
    const write = () => {
      if (zoomRef.current) zoomRef.current.textContent = percent(camera.pose.zoom);
    };
    write();
    return camera.subscribe(write);
  }, [camera, fitOnly, locale]);

  const fit = (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={m.fleet_show_every_computer({}, { locale })}
            onClick={onFitAll}
            size="icon-sm"
            type="button"
            variant="quiet"
          />
        }
      >
        <Maximize aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>{m.fleet_show_every_computer({}, { locale })}</TooltipContent>
    </Tooltip>
  );
  if (fitOnly) {
    return (
      <div className={ROW} data-fv-chrome="">
        {fit}
      </div>
    );
  }
  return (
    <div className={ROW} data-fv-chrome="">
      <Button
        aria-label={m.fleet_zoom_out({}, { locale })}
        onClick={() => camera.zoomStep(1 / STEP)}
        size="icon-sm"
        type="button"
        variant="quiet"
      >
        <Minus aria-hidden="true" />
      </Button>
      <Button
        aria-label={m.fleet_zoom_reset({}, { locale })}
        className="w-12 px-0 tabular-nums"
        onClick={() => camera.zoomStep(1 / camera.pose.zoom)}
        size="sm"
        type="button"
        variant="quiet"
      >
        <span ref={zoomRef} />
      </Button>
      <Button
        aria-label={m.fleet_zoom_in({}, { locale })}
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
