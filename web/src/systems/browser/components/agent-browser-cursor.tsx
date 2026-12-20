import { browserFrameRect } from "../lib/browser-input";
import { Pill, useMeasure } from "@compozy/ui";
import { MousePointerClick } from "@compozy/ui/icons";
import type { BrowserPoint } from "../lib/browser-wire-client";
import type { BrowserViewport } from "../types";

export function AgentBrowserCursor({
  point,
  viewport,
  maxScale,
  label,
}: {
  point: BrowserPoint;
  viewport: BrowserViewport;
  maxScale?: number;
  label: string;
}) {
  const [measure, box] = useMeasure<HTMLDivElement>();
  const frame = browserFrameRect(box, viewport, maxScale);
  return (
    <div ref={measure} className="pointer-events-none absolute inset-0">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute z-10 text-info transition-[left,top] duration-150 motion-reduce:transition-none"
        style={{
          left: frame.left + (point.x * frame.width) / Math.max(1, viewport.width),
          top: frame.top + (point.y * frame.height) / Math.max(1, viewport.height),
        }}
      >
        <MousePointerClick className="size-5 fill-canvas" />
        <Pill tone="info" className="ml-4 bg-elevated">
          {label}
        </Pill>
      </div>
    </div>
  );
}
