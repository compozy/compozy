import { Pill } from "@compozy/ui";
import { MousePointerClick } from "@compozy/ui/icons";
import type { BrowserPoint } from "../lib/browser-wire-client";
import type { BrowserViewport } from "../types";

export function AgentBrowserCursor({
  point,
  viewport,
  label,
}: {
  point: BrowserPoint;
  viewport: BrowserViewport;
  label: string;
}) {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute z-10 text-info transition-[left,top] duration-150 motion-reduce:transition-none"
      style={{
        left: (100 * point.x) / Math.max(1, viewport.width) + "%",
        top: (100 * point.y) / Math.max(1, viewport.height) + "%",
      }}
    >
      <MousePointerClick className="size-5 fill-canvas" />
      <Pill tone="info" className="ml-4 bg-elevated">
        {label}
      </Pill>
    </div>
  );
}
