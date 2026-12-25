import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useDimensions } from "../hooks/use-browser-dimensions";
import { useEffect, useRef, useState, type ReactNode } from "react";
import {
  Button,
  Input,
  NativeSelect,
  NativeSelectOptGroup,
  Pill,
  useMeasure,
  cn,
} from "@compozy/ui";
import { GripVertical, Link2, Unlink, RotateCw, X } from "@compozy/ui/icons";
import type { BrowserViewport } from "../types";
import { browserDevices, resizeBrowserViewport } from "../lib/browser-devices";

export interface BrowserDeviceToolbarProps {
  viewport: BrowserViewport;
  onResize: (viewport: BrowserViewport, options?: { onError: () => void }) => void;
  onClose: () => void;
  readOnly?: boolean;
  open?: boolean;
  children?: ReactNode;
  zoom?: number;
  driving?: boolean;
  /**
   * This window is on screen and has the stream of the page. Two windows of one operator both
   * drive, so without this check each one would answer the size of the other without end.
   */
  shown?: boolean;
}
type Dimensions = ReturnType<typeof useDimensions>;

export function BrowserDeviceToolbar(props: BrowserDeviceToolbarProps) {
  const { readOnly, open = true, children, onClose, viewport, zoom = 100 } = props;
  const [measure, box] = useMeasure<HTMLDivElement>();
  const nextWidth = Math.min(4096, Math.round(box.width));
  const nextHeight = Math.min(4096, Math.round(box.height));
  const dimensions = useDimensions(props, { mode: "fill", width: nextWidth, height: nextHeight });
  const { size, invalid } = dimensions;
  const { width, height } = invalid ? viewport : size;
  const { driving, shown = true, onResize } = props;
  const [attempt, setAttempt] = useState(0);
  const lastFill = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!shown) {
      // Another window can change the size now, so the return sends this one again.
      lastFill.current = undefined;
      return;
    }
    // The stream handles Fill on a free page. A resize action would claim it.
    if (
      !driving ||
      readOnly ||
      open ||
      viewport.mode !== "fill" ||
      nextWidth < 100 ||
      nextHeight < 100
    )
      return;
    const sizeId = nextWidth + "x" + nextHeight;
    const css = (n: number) => Math.min(4096, Math.max(100, Math.round((n * 100) / zoom)));
    if (css(nextWidth) === viewport.width && css(nextHeight) === viewport.height) {
      lastFill.current = undefined;
      return;
    }
    if (lastFill.current === sizeId) return;

    const timer = setTimeout(
      () => {
        lastFill.current = sizeId;
        onResize(
          { mode: "fill", width: nextWidth, height: nextHeight },
          {
            onError: () => {
              if (lastFill.current !== sizeId) return;
              lastFill.current = undefined;
              setAttempt(value => value + 1);
            },
          }
        );
      },
      Math.min(4000, 150 * 2 ** Math.min(5, attempt))
    );
    return () => clearTimeout(timer);
  }, [
    attempt,
    zoom,
    driving,
    shown,
    readOnly,
    open,
    viewport.mode,
    viewport.width,
    viewport.height,
    nextWidth,
    nextHeight,
    onResize,
  ]);
  const scale = viewportScale(box, width, height);
  // The previous canvas can be wider than the new pane. Keep it out of grid track sizing.
  const preview =
    size.mode === "fill"
      ? { width: box.width || "100%", height: box.height || "100%" }
      : { width: width * scale, height: height * scale };
  return (
    <>
      {open && <DeviceControls dimensions={dimensions} readOnly={readOnly} onClose={onClose} />}
      <div
        ref={measure}
        className={cn(
          "grid min-h-0 min-w-0 flex-1 grid-cols-1 grid-rows-1 place-items-center bg-sunken",
          open ? "overflow-auto p-8" : "overflow-hidden"
        )}
      >
        <div
          className={cn("relative min-h-0 min-w-0 bg-canvas", open && "shadow-card")}
          style={preview}
        >
          <div className="relative size-full origin-top-left overflow-hidden">{children}</div>
          {open && (
            <>
              <ResizeHandles dimensions={dimensions} scale={scale} readOnly={readOnly} />
              <Pill className="absolute right-0 bottom-full mb-1 tabular-nums">
                {width} × {height} · {Math.round(scale * 100)}%
              </Pill>
            </>
          )}
        </div>
      </div>
    </>
  );
}

function viewportScale(box: { width: number; height: number }, width: number, height: number) {
  const fit =
    width && height ? Math.min((box.width || width) / width, (box.height || height) / height) : 1;
  return Math.min(1, fit);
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
          <option value="fill" disabled={!dimensions.canFill}>
            {m.browser_fill({}, { locale })}
          </option>
          <option value="freeform">{m.browser_responsive({}, { locale })}</option>
          {(["Phone", "Tablet", "Desktop"] as const).map(group => (
            <NativeSelectOptGroup
              key={group}
              label={
                {
                  Phone: m.browser_phone({}, { locale }),
                  Tablet: m.browser_tablet({}, { locale }),
                  Desktop: m.browser_desktop({}, { locale }),
                }[group]
              }
            >
              {browserDevices.map(
                ([name, id, label, , , traits]) =>
                  group === name && (
                    <option key={id} value={id}>
                      {label} ·{" "}
                      {traits.touch
                        ? m.browser_ratio_touch(
                            { ratio: traits.dpr.toLocaleString(locale) },
                            { locale }
                          )
                        : m.browser_size_only({}, { locale })}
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
          {locked ? <Link2 /> : <Unlink />}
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
      {axis === "width" ? m.browser_width({}, { locale }) : m.browser_height({}, { locale })}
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
          axis === "width"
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
