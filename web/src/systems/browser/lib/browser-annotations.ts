import type { BrowserPoint } from "./browser-wire-client";
import type { BrowserElement } from "../types";

export type BrowserAnnotationTool = "select" | "marquee" | "draw" | "erase";
export interface BrowserMark {
  id: string;
  region: boolean;
  points: BrowserPoint[];
}
export interface BrowserTarget {
  element: BrowserElement;
  quad: number[];
}

export function browserRegion(a: BrowserPoint, b: BrowserPoint) {
  return {
    X: Math.min(a.x, b.x),
    Y: Math.min(a.y, b.y),
    Width: Math.abs(a.x - b.x),
    Height: Math.abs(a.y - b.y),
  };
}
function toPoint({ x, y }: BrowserPoint) {
  return { X: x, Y: y };
}
export function browserMarks(marks: readonly BrowserMark[]) {
  const Rectangles: ReturnType<typeof browserRegion>[] = [];
  const Strokes: {
    Start: ReturnType<typeof toPoint>;
    Segments: { Control: ReturnType<typeof toPoint>; End: ReturnType<typeof toPoint> }[];
  }[] = [];
  for (const { points, region } of marks) {
    const first = points[0];
    const last = points.at(-1);
    if (!first || !last) continue;
    if (region) {
      Rectangles.push(browserRegion(first, last));
      continue;
    }
    for (let i = 0; i < points.length - 1; i += 100) {
      const start = points[i];
      if (!start) continue;
      const path = points.slice(i + 1, i + 101);
      Strokes.push({
        Start: toPoint(start),
        Segments: path.map(p => ({ Control: toPoint(p), End: toPoint(p) })),
      });
    }
  }
  return { Rectangles, Strokes };
}

export function mergeBrowserTargets(
  previous: BrowserTarget[],
  next: BrowserTarget[],
  append: boolean
) {
  if (!append) return next;
  const keys = new Map(previous.map(t => [t.element.target_id, t]));
  for (const target of next) {
    const id = target.element.target_id;
    if (keys.has(id) && next.length === 1) keys.delete(id);
    else keys.set(id, target);
  }
  return Array.from(keys.values());
}
