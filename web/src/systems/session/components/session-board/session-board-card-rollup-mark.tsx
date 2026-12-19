import * as m from "@compozy/i18n/messages/session_board";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { ListTree } from "@compozy/ui/icons";

import { Pill, Tooltip, TooltipContent } from "@compozy/ui";

import type { SessionBoardCardRollup } from "../../lib/session-board-card";

export function SessionBoardCardRollupMark({
  sessionId,
  rollup,
}: {
  sessionId: string;
  rollup: SessionBoardCardRollup;
}) {
  const locale = useLocale();

  const [anchor, setAnchor] = useState<HTMLElement | null>(null);
  const openTooltip = (event: React.MouseEvent<HTMLElement>) => setAnchor(event.currentTarget);
  const closeTooltip = () => setAnchor(null);
  return (
    <>
      <span
        className="relative z-10 inline-flex shrink-0 items-center gap-1 text-muted-foreground tabular-nums"
        data-needs-you={rollup.needsYou ? "true" : undefined}
        data-testid={`session-board-card-children-${sessionId}`}
        onMouseEnter={openTooltip}
        onMouseLeave={closeTooltip}
        onPointerEnter={openTooltip}
        onPointerLeave={closeTooltip}
      >
        <ListTree aria-hidden="true" className="size-3 text-subtle" />
        {rollup.total}
        {rollup.needsYou ? <Pill.Dot className="ml-px" tone="attn" /> : null}
      </span>
      {anchor !== null ? (
        <Tooltip
          onOpenChange={next => {
            if (!next) setAnchor(null);
          }}
          open
        >
          <TooltipContent anchor={anchor} className="flex-col items-stretch gap-0">
            <div>
              {m.session_board_child_count(
                {
                  total: rollup.total,
                  noun:
                    rollup.total === 1
                      ? m.session_board_session({}, { locale })
                      : m.session_board_sessions_2({}, { locale }),
                },
                { locale }
              )}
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
      ) : null}
    </>
  );
}
