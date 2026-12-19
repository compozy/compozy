import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useState, type PointerEvent } from "react";
import type { BrowserAnnotationEditor } from "../hooks/use-browser-annotations";
import type { BrowserViewport } from "../types";
import { browserPoint } from "../lib/browser-input";
import { browserRegion, type BrowserMark } from "../lib/browser-annotations";

export function BrowserAnnotationOverlay({
  editor,
  viewport,
}: {
  editor: BrowserAnnotationEditor;
  viewport: BrowserViewport;
}) {
  const locale = useLocale();

  const [mark, setMark] = useState<BrowserMark>();
  const { tool, marks, setMarks, targets, setTargets } = editor;
  const point = (event: PointerEvent<SVGSVGElement>) =>
    browserPoint(event.currentTarget, event, viewport);
  const visible = mark ? [...marks, mark] : marks;
  return (
    <svg
      aria-label={m.browser_visual_annotation({}, { locale })}
      role="img"
      className="absolute inset-0 z-10 size-full touch-none cursor-crosshair text-info"
      viewBox={`0 0 ${viewport.width} ${viewport.height}`}
      preserveAspectRatio="none"
      onPointerDown={event => {
        if (editor.busy || event.button !== 0 || !event.isPrimary) return;
        if (tool === "erase") {
          const id = (event.target as Element).getAttribute("data-mark");
          if (id) setMarks(previous => previous.filter(item => item.id !== id));
          const target = (event.target as Element).getAttribute("data-target");
          if (target)
            setTargets(previous => previous.filter(item => item.element.target_id !== target));
          return;
        }
        if (tool === "select") {
          editor.select({ point: point(event), append: event.shiftKey });
          return;
        }
        event.currentTarget.setPointerCapture(event.pointerId);
        setMark({ id: crypto.randomUUID(), region: tool === "marquee", points: [point(event)] });
      }}
      onPointerMove={event => {
        if (!mark || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
        const next = point(event);
        setMark({
          ...mark,
          points: mark.region ? mark.points.slice(0, 1).concat(next) : mark.points.concat(next),
        });
      }}
      onPointerCancel={() => setMark(undefined)}
      onPointerUp={event => {
        if (!mark || !event.currentTarget.hasPointerCapture(event.pointerId)) return;
        const first = mark.points[0];
        const last = point(event);
        setMark(undefined);
        if (!first) return;
        if (mark.region) {
          const region = browserRegion(first, last);
          if (!region.Width || !region.Height) return;
          editor.select({ region, append: event.shiftKey });
        }
        setMarks(previous => previous.concat({ ...mark, points: mark.points.concat(last) }));
      }}
    >
      {targets.map(({ element, quad }) => (
        <polygon
          key={element.target_id}
          data-target={element.target_id}
          points={quad.join(" ")}
          stroke="currentColor"
          strokeWidth="2"
          fill="currentColor"
          fillOpacity=".1"
          vectorEffect="non-scaling-stroke"
        />
      ))}
      {visible.map(item => {
        const first = item.points[0],
          last = item.points.at(-1);
        if (!first || !last) return null;
        const region = browserRegion(first, last);
        return item.region ? (
          <rect
            key={item.id}
            data-mark={item.id}
            x={region.X}
            y={region.Y}
            width={region.Width}
            height={region.Height}
            vectorEffect="non-scaling-stroke"
            stroke="currentColor"
            strokeWidth="2"
            fill="currentColor"
            fillOpacity=".08"
          />
        ) : (
          <polyline
            key={item.id}
            data-mark={item.id}
            points={item.points.map(p => p.x + "," + p.y).join(" ")}
            fill="none"
            stroke="currentColor"
            strokeWidth="3"
            strokeLinecap="round"
            strokeLinejoin="round"
            vectorEffect="non-scaling-stroke"
          />
        );
      })}
    </svg>
  );
}
