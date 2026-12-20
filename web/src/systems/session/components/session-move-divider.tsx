import { getLocale, type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_moves";
import { ArrowRight, ArrowRightLeft } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, cn, HoverCard, HoverCardContent, HoverCardTrigger, Separator } from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import type { SessionMoveComputer } from "../lib/session-move-view";

export type SessionMoveDividerSide = "from" | "to";

/** `moved` after activation; `waiting` while committed but not active; `failed` when it aborted. */
export type SessionMoveDividerState = "moved" | "waiting" | "failed";

export interface SessionMoveDividerProps {
  from: SessionMoveComputer;
  to: SessionMoveComputer;
  state?: SessionMoveDividerState;
  /** Opens the other copy. A side that is not reachable reads as plain text. */
  onOpen?: (side: SessionMoveDividerSide) => void;
  reachable?: { from: boolean; to: boolean };
  /** What the move carried, shown in a hover card on the lead words. */
  detail?: ReactNode;
  /** Opens the detail card at first render (gallery and stories). */
  detailOpen?: boolean;
}

const LEAD = (locale: Locale): Record<SessionMoveDividerState, string> => ({
  get moved() {
    return m.session_moves_session_moved({}, { locale });
  },
  get waiting() {
    return m.session_moves_moving({}, { locale });
  },
  get failed() {
    return m.session_moves_move_failed({}, { locale });
  },
});

/** The divider reads as one sentence to assistive tech (UT-063); the arrow is visual only. */
const ACCESSIBLE_NAME: Record<SessionMoveDividerState, (from: string, to: string) => string> = {
  moved: (from, to) =>
    m.session_moves_session_moved_from_from_to_to({ from, to }, { locale: getLocale() }),
  waiting: (from, to) =>
    m.session_moves_session_moving_from_from_to_to({ from, to }, { locale: getLocale() }),
  failed: (from, to) =>
    m.session_moves_move_from_from_to_to_failed({ from, to }, { locale: getLocale() }),
};

function Side({
  computer,
  side,
  onOpen,
  reachable,
}: {
  computer: SessionMoveComputer;
  side: SessionMoveDividerSide;
  onOpen?: (side: SessionMoveDividerSide) => void;
  reachable: boolean;
}) {
  const words = (
    <>
      <ComputerPlatformIcon
        className="size-3 shrink-0"
        iconKind={computer.iconKind}
        platform={computer.platform}
        size="sm"
        tone="muted"
      />
      <span className="max-w-[14ch] truncate sm:max-w-[18ch]">{computer.name}</span>
    </>
  );
  if (onOpen && reachable) {
    return (
      <Button
        className="h-auto gap-1 px-0 text-fg-2"
        data-testid={`session-move-divider-${side}`}
        onClick={() => onOpen(side)}
        size="xs"
        type="button"
        variant="link"
      >
        {words}
      </Button>
    );
  }
  return <span className="inline-flex min-w-0 items-center gap-1">{words}</span>;
}

/**
 * The transcript boundary of a move: "Session moved · MacBook → devbox" on a hairline. On the
 * target it sits between the copied history and the first turn there; on the source it is the
 * last row. It joins the continue and fork divider family, with computer marks for the two ends.
 */
export function SessionMoveDivider({
  from,
  to,
  state = "moved",
  onOpen,
  reachable = { from: true, to: true },
  detail,
  detailOpen = false,
}: SessionMoveDividerProps) {
  const locale = useLocale();

  const label = ACCESSIBLE_NAME[state](from.name, to.name);
  return (
    <Separator
      aria-label={label}
      className="pt-2 pb-3"
      data-state={state}
      data-testid="session-move-divider"
      label={
        <span
          className={cn(
            "inline-flex min-w-0 flex-wrap items-center justify-center gap-x-1.5 gap-y-0.5 text-muted-foreground",
            state === "failed" && "text-destructive"
          )}
        >
          <ArrowRightLeft aria-hidden="true" className="size-3 shrink-0 text-subtle" />
          {detail ? (
            <HoverCard defaultOpen={detailOpen}>
              <HoverCardTrigger
                render={
                  <Button
                    className={cn(
                      "h-auto rounded-sm px-1 py-0.5 text-muted-foreground",
                      "underline decoration-dotted decoration-line-strong underline-offset-4",
                      "hover:bg-surface-2 hover:text-fg hover:no-underline"
                    )}
                    data-testid="session-move-divider-detail"
                    size="xs"
                    type="button"
                    variant="ghost"
                  />
                }
              >
                {LEAD(locale)[state]}
              </HoverCardTrigger>
              <HoverCardContent
                align="center"
                className="w-80 overflow-hidden p-0 shadow-floating"
                side="bottom"
                sideOffset={8}
              >
                {detail}
              </HoverCardContent>
            </HoverCard>
          ) : (
            <span className="shrink-0">{LEAD(locale)[state]}</span>
          )}
          <span aria-hidden="true" className="text-faint">
            ·
          </span>
          <Side computer={from} onOpen={onOpen} reachable={reachable.from} side="from" />
          <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
          <Side computer={to} onOpen={onOpen} reachable={reachable.to} side="to" />
        </span>
      }
      labelClassName="flex min-w-0 normal-case tracking-normal"
      lineClassName={state === "waiting" ? "bg-line-soft opacity-60" : "bg-line-soft"}
    />
  );
}
