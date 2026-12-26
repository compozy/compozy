import { useCallback, useState, type ReactNode } from "react";
import { useVirtualList } from "@compozy/ui";

import { useSelectedBoardRows } from "../../hooks/use-sessions-board-view-selection";
import type { SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionOwnerKeyFor, sessionRowKeyFor } from "../../lib/session-row-ref";

interface CardsProps {
  sessions: readonly SessionBoardPayload[];
  currentSessionId?: string | null;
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

// Previous and Next read the rendered order. Keep the neighbours and column boundaries reachable.
function drawerKeys(
  sessions: CardsProps["sessions"],
  currentSessionId: CardsProps["currentSessionId"]
) {
  const keys = new Set<string>();
  if (!currentSessionId) return keys;
  const current = sessions.findIndex(session => sessionOwnerKeyFor(session) === currentSessionId);
  const indices = [0, sessions.length - 1];
  if (current >= 0) indices.push(current - 1, current, current + 1);
  for (const index of indices) {
    const session = sessions[index];
    if (session) keys.add(sessionRowKeyFor(session));
  }
  return keys;
}

function initialRows(sessions: CardsProps["sessions"], pinned: ReadonlySet<string>) {
  const rows = [];
  for (const [index, session] of sessions.entries()) {
    if (index < INITIAL_ROWS || pinned.has(sessionRowKeyFor(session))) {
      rows.push({ index, start: index * ESTIMATED_ROW_PX });
    }
  }
  return rows;
}

function WindowedCards({ sessions, currentSessionId, children }: CardsProps) {
  const selected = useSelectedBoardRows();
  const [focus, setFocus] = useState<string>();
  const [drag, setDrag] = useState<string>();
  const pinnedKeys = drawerKeys(sessions, currentSessionId);
  for (const key of selected) pinnedKeys.add(key);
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
  const rows = virtualItems.length > 0 ? virtualItems : initialRows(sessions, pinnedKeys);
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
