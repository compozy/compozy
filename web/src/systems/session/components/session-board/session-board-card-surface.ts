import { cn } from "@compozy/ui";

import { SESSION_BOARD_CARD_FRAME } from "./sessions-board-frame";

export function sessionBoardCardSurfaceClassName({
  embedded,
  current,
  archived,
  selected,
  offline,
  underlay,
}: {
  embedded: boolean;
  current: boolean;
  archived: boolean;
  selected: boolean;
  offline: boolean;
  underlay?: boolean;
}) {
  return cn(
    SESSION_BOARD_CARD_FRAME,
    underlay
      ? "relative text-left transition-colors duration-base ease-out hover:bg-surface-2 has-[>button:focus-visible]:shadow-focus-ring"
      : "cursor-pointer text-left transition-colors duration-base ease-out outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring",
    embedded && "bg-transparent shadow-none hover:bg-transparent",
    current && !embedded && "bg-selected shadow-inset-strong",
    archived && !embedded && "bg-transparent shadow-hairline-inset",
    selected && !embedded && "bg-selected shadow-inset-strong hover:bg-selected",
    offline && !embedded && "opacity-70"
  );
}
