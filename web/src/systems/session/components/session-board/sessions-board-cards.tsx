import { useCallback, useState, type ReactNode } from "react";
import { useVirtualList } from "@compozy/ui";

import { useSelectedBoardRows } from "../../hooks/use-sessions-board-view-selection";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionRowKeyFor } from "../../lib/session-row-ref";

interface CardsProps {
  sessions: readonly SessionBoardPayload[];
  children: (session: SessionBoardPayload) => ReactNode;
}

const INITIAL_ROWS = 12;
const ESTIMATED_ROW_PX = 120;
const cardVisibility =
  "[content-visibility:auto] [contain-intrinsic-block-size:auto_112px] shrink-0";

export function SessionsBoardCards(props: CardsProps) {
  if (props.sessions.length > INITIAL_ROWS) return <WindowedCards {...props} />;
  return props.sessions.map(session => (
    <div key={sessionRowKeyFor(session)} className={cardVisibility}>
      {props.children(session)}
    </div>
  ));
}

function WindowedCards({ sessions, children }: CardsProps) {
  const selected = useSelectedBoardRows();
  const [focus, setFocus] = useState<string>();
  const [drag, setDrag] = useState<string>();
  const pinnedKeys = new Set(selected);
  if (focus) pinnedKeys.add(focus);
  if (drag) pinnedKeys.add(drag);
  const { scrollRef, virtualizer, totalSize, virtualItems } = useVirtualList({
    items: sessions,
    getKey: sessionRowKeyFor,
    estimateSize: () => ESTIMATED_ROW_PX,
    pinnedKeys,
  });
  // The existing column owns scrolling, including its errors and paging button.
  const attach = useCallback(
    (node: HTMLDivElement | null) => {
      const body = node?.parentElement;
      scrollRef(body instanceof HTMLDivElement ? body : null);
    },
    [scrollRef]
  );
  // Retain a bounded first screen while the column has no measured height.
  const rows =
    virtualItems.length > 0
      ? virtualItems
      : sessions.slice(0, INITIAL_ROWS).map((_, index) => ({
          index,
          start: index * ESTIMATED_ROW_PX,
        }));
  return (
    <div
      ref={attach}
      className="relative w-full shrink-0"
      style={{ height: totalSize || sessions.length * ESTIMATED_ROW_PX }}
    >
      {rows.map(({ index, start }) => {
        const session = sessions[index];
        if (!session) return null;
        const key = sessionRowKeyFor(session);
        return (
          <div
            key={key}
            ref={virtualizer.measureElement}
            data-index={index}
            className="absolute top-0 left-0 w-full pb-2"
            style={{ transform: `translateY(${start}px)` }}
            onFocusCapture={() => setFocus(key)}
            onBlurCapture={() => setFocus(undefined)}
            onDragStartCapture={() => setDrag(key)}
            onDragEndCapture={() => setDrag(undefined)}
          >
            <div className={cardVisibility}>{children(session)}</div>
          </div>
        );
      })}
    </div>
  );
}
