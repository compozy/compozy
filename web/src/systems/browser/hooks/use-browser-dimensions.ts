import { useState } from "react";
import type { BrowserDeviceToolbarProps } from "../components/browser-device-toolbar";
import type { BrowserViewport } from "../types";
import { browserDevices, validBrowserSize, resizeBrowserViewport } from "../lib/browser-devices";
type Axis = "width" | "height";
export function useDimensions(
  { viewport, onResize }: BrowserDeviceToolbarProps,
  fill: BrowserViewport
) {
  const [locked, setLocked] = useState(false);
  const [draft, setDraft] = useState<BrowserViewport>();
  const size = draft ?? viewport;
  const invalid = !validBrowserSize(size);
  const canFill = validBrowserSize(fill);
  const apply = (next: BrowserViewport) => {
    if (!validBrowserSize(next)) return;
    setDraft(undefined);
    onResize(next);
  };
  const change = (axis: Axis, value: number) =>
    setDraft(resizeBrowserViewport(locked ? viewport : size, axis, value, locked));
  const preset = (id: string) => {
    if (id === "fill") return apply(fill);
    const item = browserDevices.find(([, key]) => key === id);
    if (item) apply({ mode: "preset", preset_id: item[1], width: item[3], height: item[4] });
    else apply({ mode: id, width: viewport.width, height: viewport.height });
  };
  const commit = () => {
    if (draft) apply(draft);
  };
  return {
    size,
    canFill,
    locked,
    setLocked,
    invalid,
    apply,
    preset,
    commit,
    change,
    reset: () => setDraft(undefined),
  };
}
