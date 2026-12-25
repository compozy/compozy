import { useRef, useState } from "react";
import { Button, Input, NativeSelect, NativeSelectOptGroup, Pill, useMeasure } from "@compozy/ui";
import { GripVertical, Lock, RotateCw, X } from "@compozy/ui/icons";
import { StorePage } from "./checkout";
import { visit, type Scene } from "./navigation";

import { presets } from "./presets";

const catalog = Object.assign({}, ...Object.values(presets)) as Record<string, [number, number]>;
const initial: Record<string, string> = {
  phone: "iPhone 14 Pro Max",
  tablet: "iPad Air",
  desktop: "Laptop",
  landscape: "iPhone 14 Pro Max",
  fill: "Fill",
};
type Dimension = "width" | "height";

export function DeviceToolbar({ state, viewer }: Scene) {
  const [preset, setPreset] = useState(initial[state] ?? "Responsive");
  const [w, h] = catalog[preset] ?? [980, 640];
  const [size, setSize] = useState({
    width: state === "invalid" ? 5000 : state === "landscape" ? h : w,
    height: state === "landscape" ? w : h,
  });
  const [locked, setLocked] = useState(state === "locked");
  const drag = useRef<{ x: number; y: number; width: number; height: number } | null>(null);
  const [measure, box] = useMeasure<HTMLDivElement>();
  const invalid = Object.values(size).some(
    value => !Number.isInteger(value) || value < 100 || value > 4096
  );
  const { width, height } = invalid ? { width: 980, height: 640 } : size;
  const scale = Math.min(1, (box.width || width) / width, (box.height || height) / height);

  function resize(axis: Dimension, next: number) {
    const value = { ...size, [axis]: next };
    if (locked && !invalid) {
      if (axis === "height") value.width = Math.round((next * width) / height);
      else value.height = Math.round((next * height) / width);
    }
    setPreset("Responsive");
    setSize(value);
  }

  function handle(axis: Dimension) {
    const horizontal = axis === "width";
    return (
      <Button
        variant="quiet"
        size="icon-sm"
        aria-label={"Resize " + axis}
        disabled={viewer}
        className={
          horizontal
            ? "absolute top-1/2 left-full -translate-y-1/2 touch-none cursor-ew-resize"
            : "absolute top-full left-1/2 -translate-x-1/2 rotate-90 touch-none cursor-ns-resize"
        }
        onKeyDown={event => {
          if (["ArrowRight", "ArrowDown", "ArrowLeft", "ArrowUp"].includes(event.key)) {
            event.preventDefault();
            resize(axis, size[axis] + (["ArrowRight", "ArrowDown"].includes(event.key) ? 1 : -1));
          }
        }}
        onPointerDown={event => {
          event.currentTarget.setPointerCapture(event.pointerId);
          drag.current = { x: event.clientX, y: event.clientY, width, height };
        }}
        onLostPointerCapture={() => {
          drag.current = null;
        }}
        onPointerMove={event => {
          const start = drag.current;
          if (!start) return;
          const delta = horizontal ? event.clientX - start.x : event.clientY - start.y;
          resize(
            axis,
            Math.max(100, Math.min(4096, start[axis] + Math.round((2 * delta) / scale)))
          );
        }}
      >
        <GripVertical />
      </Button>
    );
  }
  if (preset === "Fill")
    return (
      <div className="flex-1 overflow-auto">
        <StorePage disabled={viewer} />
      </div>
    );
  return (
    <>
      <div className="flex h-window-toolbar shrink-0 items-center justify-center gap-2 overflow-x-auto border-b border-line px-3">
        <NativeSelect
          size="sm"
          aria-label="Device"
          value={preset}
          disabled={viewer}
          onChange={e => {
            const name = e.target.value;
            setPreset(name);
            const dimensions = catalog[name];
            if (dimensions) setSize({ width: dimensions[0], height: dimensions[1] });
          }}
        >
          <option>Fill</option>
          <option>Responsive</option>
          {Object.entries(presets).map(([group, items]) => (
            <NativeSelectOptGroup label={group} key={group}>
              {Object.keys(items).map(name => (
                <option key={name}>{name}</option>
              ))}
            </NativeSelectOptGroup>
          ))}
        </NativeSelect>
        {(["width", "height"] as const).map(axis => (
          <label key={axis} className="flex items-center gap-2 text-meta">
            {axis === "height" ? "×" : "W"}
            <Input
              className="w-20 tabular-nums"
              type="number"
              aria-label={"Viewport " + axis}
              min={100}
              max={4096}
              disabled={viewer}
              aria-invalid={size[axis] < 100 || size[axis] > 4096}
              value={size[axis] || ""}
              onChange={e => resize(axis, Number(e.target.value))}
            />
          </label>
        ))}
        <Button
          size="icon-sm"
          variant="quiet"
          aria-label="Rotate"
          title="Rotate"
          disabled={invalid || viewer}
          onClick={() => setSize({ width: height, height: width })}
        >
          <RotateCw />
        </Button>
        <Button
          size="icon-sm"
          variant="quiet"
          aria-label="Lock aspect ratio"
          title="Lock aspect ratio"
          disabled={viewer}
          aria-pressed={locked}
          onClick={() => setLocked(!locked)}
        >
          <Lock />
        </Button>
        <Pill>{Math.round(scale * 100)}%</Pill>
        <Button
          size="icon-sm"
          variant="quiet"
          aria-label="Close device toolbar"
          onClick={() => visit("tab", "desktop")}
        >
          <X />
        </Button>
      </div>
      {invalid && (
        <p role="alert" className="p-2 text-center text-small-body text-destructive">
          Enter a width and height from 100 to 4,096 px.
        </p>
      )}
      <div
        ref={measure}
        className="grid min-h-0 flex-1 place-items-center overflow-hidden bg-sunken p-8"
      >
        <div
          className="relative bg-canvas shadow-card"
          style={{ width: width * scale, height: height * scale }}
        >
          <div
            className="origin-top-left overflow-auto"
            style={{ width, height, transform: `scale(${scale})` }}
          >
            <StorePage disabled={viewer} />
          </div>
          {handle("width")}
          {handle("height")}
          <Pill className="absolute right-0 bottom-full mb-1 tabular-nums">
            {width} × {height}
          </Pill>
        </div>
      </div>
    </>
  );
}
