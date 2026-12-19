import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useDimensions } from "../hooks/use-browser-dimensions";
import { useEffect, useRef, type ReactNode } from "react";
import {
  Button,
  Input,
  NativeSelect,
  NativeSelectOptGroup,
  Pill,
  useMeasure,
  cn,
} from "@compozy/ui";
import { GripVertical, Lock, RotateCw, X } from "@compozy/ui/icons";
import type { BrowserViewport } from "../types";
import { browserDevices, resizeBrowserViewport } from "../lib/browser-devices";

export interface BrowserDeviceToolbarProps {
  viewport: BrowserViewport;
  onResize: (viewport: BrowserViewport) => void;
  onClose: () => void;
  readOnly?: boolean;
  open?: boolean;
  children?: ReactNode;
  zoom?: number;
  autoFill?: boolean;
}
type Dimensions = ReturnType<typeof useDimensions>;

export function BrowserDeviceToolbar(props: BrowserDeviceToolbarProps) {
  const { readOnly, open = true, children, onClose, viewport, zoom = 100 } = props;
  const dimensions = useDimensions(props);
  const { size, invalid } = dimensions;
  const [measure, box] = useMeasure<HTMLDivElement>();
  const { width, height } = invalid ? viewport : size;
  const { autoFill, onResize } = props;
  const lastFill = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (
      !autoFill ||
      readOnly ||
      open ||
      viewport.mode !== "fill" ||
      box.width < 100 ||
      box.height < 100
    )
      return;
    const nextWidth = Math.min(4096, Math.round(box.width));
    const nextHeight = Math.min(4096, Math.round(box.height));
    const sizeId = nextWidth + "x" + nextHeight;
    if (nextWidth === viewport.width && nextHeight === viewport.height) {
      lastFill.current = undefined;
      return;
    }
    if (lastFill.current === sizeId) return;

    const timer = setTimeout(() => {
      lastFill.current = sizeId;
      onResize({ mode: "fill", width: nextWidth, height: nextHeight });
    }, 180);
    return () => clearTimeout(timer);
  }, [
    autoFill,
    readOnly,
    open,
    viewport.mode,
    viewport.width,
    viewport.height,
    box.width,
    box.height,
    onResize,
  ]);
  const scale = viewportScale(box, width, height, zoom);
  const fill = viewport.mode === "fill" && !open && zoom === 100;
  return (
    <>
      {open && <DeviceControls dimensions={dimensions} readOnly={readOnly} onClose={onClose} />}
      <div
        ref={measure}
        className={cn(
          "grid min-h-0 min-w-0 flex-1 place-items-center overflow-auto bg-sunken",
          open && "p-8"
        )}
      >
        <div
          className={cn("relative bg-canvas", fill && "size-full", open && "shadow-card")}
          style={fill ? undefined : { width: width * scale, height: height * scale }}
        >
          <div
            className="relative size-full origin-top-left overflow-hidden"
            style={fill ? undefined : { width, height, transform: "scale(" + scale + ")" }}
          >
            {children}
          </div>
          {open && (
            <>
              <ResizeHandles dimensions={dimensions} scale={scale} readOnly={readOnly} />
              <Pill className="absolute right-0 bottom-full mb-1 tabular-nums">
                {width} × {height}
              </Pill>
            </>
          )}
        </div>
      </div>
    </>
  );
}

function viewportScale(
  box: { width: number; height: number },
  width: number,
  height: number,
  zoom: number
) {
  const fit =
    width && height ? Math.min((box.width || width) / width, (box.height || height) / height) : 1;
  return (Math.min(1, fit) * zoom) / 100;
}

type DeviceControlProps = {
  dimensions: Dimensions;
  readOnly?: boolean;
};

function DeviceControls({
  dimensions,
  readOnly,
  onClose,
}: DeviceControlProps & { onClose: () => void }) {
  const locale = useLocale();

  const { size, apply, preset, locked, setLocked, invalid, reset } = dimensions;
  return (
    <>
      <div className="flex h-window-toolbar shrink-0 items-center justify-center gap-2 overflow-x-auto border-b border-line px-3">
        <NativeSelect
          size="sm"
          aria-label={m.browser_device({}, { locale })}
          value={size.preset_id || size.mode}
          disabled={readOnly}
          onChange={event => preset(event.target.value)}
        >
          <option value="fill">{m.browser_fill({}, { locale })}</option>
          <option value="freeform">{m.browser_responsive({}, { locale })}</option>
          {Object.entries({
            Phone: m.browser_phone({}, { locale }),
            Tablet: m.browser_tablet({}, { locale }),
            Desktop: m.browser_desktop({}, { locale }),
          }).map(([group, groupLabel]) => (
            <NativeSelectOptGroup key={group} label={groupLabel}>
              {browserDevices.map(
                ([name, id, label]) =>
                  group === name && (
                    <option key={id} value={id}>
                      {label}
                    </option>
                  )
              )}
            </NativeSelectOptGroup>
          ))}
        </NativeSelect>
        <ViewportSizeInputs dimensions={dimensions} readOnly={readOnly} />
        <Button
          size="icon-sm"
          variant="quiet"
          disabled={readOnly || invalid}
          aria-label={m.browser_rotate({}, { locale })}
          onClick={() =>
            apply({
              ...size,
              mode: size.mode === "fill" ? "freeform" : size.mode,
              width: size.height,
              height: size.width,
            })
          }
        >
          <RotateCw />
        </Button>
        <Button
          size="icon-sm"
          variant="quiet"
          disabled={readOnly}
          aria-label={m.browser_lock_aspect_ratio({}, { locale })}
          aria-pressed={locked}
          onClick={() => setLocked(!locked)}
        >
          <Lock />
        </Button>
        <Button size="sm" variant="ghost" disabled={readOnly} onClick={() => preset("fill")}>
          {m.browser_fill({}, { locale })}
        </Button>
        <Button
          size="icon-sm"
          variant="quiet"
          aria-label={m.browser_close_device_toolbar({}, { locale })}
          onClick={() => {
            reset();
            onClose();
          }}
        >
          <X />
        </Button>
      </div>
      {invalid && (
        <p role="alert" className="p-2 text-center text-small-body text-destructive">
          {m.browser_enter_a_width_and_height_from_100_to({}, { locale })}
        </p>
      )}
    </>
  );
}

function ViewportSizeInputs({ dimensions, readOnly }: DeviceControlProps) {
  const locale = useLocale();

  const { size, change, commit, reset } = dimensions;
  return (["width", "height"] as const).map(axis => (
    <label key={axis} className="flex items-center gap-2 text-meta">
      {axis === "width" ? "W" : "×"}
      <Input
        type="number"
        className="w-20 tabular-nums"
        aria-label={
          axis === "width"
            ? m.browser_viewport_width({}, { locale })
            : m.browser_viewport_height({}, { locale })
        }
        min={100}
        max={4096}
        disabled={readOnly}
        value={Number.isNaN(size[axis]) ? "" : size[axis]}
        onChange={e => change(axis, e.target.valueAsNumber)}
        onBlur={commit}
        onKeyDown={e => {
          if (e.key === "Enter") commit();
          if (e.key === "Escape") reset();
        }}
      />
    </label>
  ));
}

function ResizeHandles({
  dimensions,
  scale,
  readOnly,
}: {
  dimensions: Dimensions;
  scale: number;
  readOnly?: boolean;
}) {
  const locale = useLocale();

  const drag = useRef<{ coordinate: number; value: number } | null>(null);
  const { size, change, commit, reset, apply, locked } = dimensions;
  return (["width", "height"] as const).map(axis => {
    const horizontal = axis === "width";
    return (
      <Button
        variant="quiet"
        key={axis}
        disabled={readOnly}
        size="icon-sm"
        aria-label={
          horizontal
            ? m.browser_resize_width({}, { locale })
            : m.browser_resize_height({}, { locale })
        }
        className={
          horizontal
            ? "absolute top-1/2 left-full -translate-y-1/2 touch-none cursor-ew-resize"
            : "absolute top-full left-1/2 -translate-x-1/2 rotate-90 touch-none cursor-ns-resize"
        }
        onKeyDown={event => {
          const delta = (
            { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 } as Record<string, number>
          )[event.key];
          if (delta) {
            event.preventDefault();
            apply(resizeBrowserViewport(size, axis, size[axis] + delta, locked));
          }
        }}
        onPointerDown={event => {
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = {
            coordinate: horizontal ? event.clientX : event.clientY,
            value: size[axis],
          };
        }}
        onPointerMove={event => {
          const start = drag.current;
          if (!start) return;
          const delta = (horizontal ? event.clientX : event.clientY) - start.coordinate;
          change(
            axis,
            Math.max(100, Math.min(4096, start.value + Math.round((2 * delta) / scale)))
          );
        }}
        onPointerCancel={() => {
          drag.current = null;
          reset();
        }}
        onLostPointerCapture={() => {
          if (drag.current) commit();
          drag.current = null;
        }}
      >
        <GripVertical />
      </Button>
    );
  });
}
