import { useState } from "react";
import { ListTree } from "@compozy/ui/icons";

import { Pill, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import type { SessionBoardCardRollup } from "../../lib/session-board-card";

export function SessionBoardCardRollupMark({
  sessionId,
  rollup,
}: {
  sessionId: string;
  rollup: SessionBoardCardRollup;
}) {
  const [open, setOpen] = useState(false);
  const openTooltip = () => setOpen(true);
  const closeTooltip = () => setOpen(false);
  const content = (
    <>
      <ListTree aria-hidden="true" className="size-3 text-subtle" />
      {rollup.total}
      {rollup.needsYou ? <Pill.Dot className="ml-px" tone="attn" /> : null}
    </>
  );
  if (!open) {
    return (
      <span
        className="relative z-10 inline-flex shrink-0 items-center gap-1 text-muted-foreground tabular-nums"
        data-needs-you={rollup.needsYou ? "true" : undefined}
        data-testid={`session-board-card-children-${sessionId}`}
        onMouseEnter={openTooltip}
        onPointerEnter={openTooltip}
      >
        {content}
      </span>
    );
  }
  return (
    <Tooltip onOpenChange={setOpen} open={open}>
      <TooltipTrigger
        render={
          <span
            className="relative z-10 inline-flex shrink-0 items-center gap-1 text-muted-foreground tabular-nums"
            data-needs-you={rollup.needsYou ? "true" : undefined}
            data-testid={`session-board-card-children-${sessionId}`}
            onPointerLeave={closeTooltip}
          />
        }
      >
        {content}
      </TooltipTrigger>
      <TooltipContent className="flex-col items-stretch gap-0">
        <div>
          {rollup.total} child {rollup.total === 1 ? "session" : "sessions"}
        </div>
        <div className="mt-1.5 grid gap-0.5">
          {rollup.breakdown.map(row => (
            <div className="flex justify-between gap-4 whitespace-nowrap" key={row.label}>
              <span className="font-normal text-subtle">{row.label}</span>
              <span className="tabular-nums">{row.count}</span>
            </div>
          ))}
        </div>
      </TooltipContent>
    </Tooltip>
  );
}
