import type { MouseEvent, ReactNode } from "react";

export interface SessionTurnSearch {
  turn?: string;
  computer?: string;
}

/** A link to one turn of a conversation. A plain click opens it in place, without a reload. */
export function SessionTurnLink({
  sessionId,
  turnId,
  computer,
  onOpen,
  children,
}: {
  sessionId: string;
  turnId?: string;
  computer?: string;
  onOpen?: (sessionId: string, search: SessionTurnSearch) => void;
  children: ReactNode;
}) {
  const search = {
    ...(turnId ? { turn: turnId } : {}),
    ...(computer ? { computer } : {}),
  };
  const query = new URLSearchParams(search).toString();
  const open = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!onOpen || event.defaultPrevented || event.button !== 0) return;
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
    event.preventDefault();
    onOpen(sessionId, search);
  };
  return (
    <a
      className="underline"
      href={"/session/" + encodeURIComponent(sessionId) + (query ? "?" + query : "")}
      onClick={open}
    >
      {children}
    </a>
  );
}
