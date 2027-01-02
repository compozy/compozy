/** One line per affected item, shared by the restart dialog, the waiting list and the report. */
import { Eye, MessageCircleQuestion, SquareTerminal } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { cn, StateGlyph } from "@compozy/ui";

import type { RestartItemKind } from "./model";

const ICON_CLASS = "size-3.5 text-subtle";

export function RestartItemIcon({ kind }: { kind: RestartItemKind }) {
  switch (kind) {
    case "turn":
      return <StateGlyph size="md" state="running" still />;
    case "terminal":
      return <SquareTerminal aria-hidden="true" className={ICON_CLASS} />;
    case "question":
      return <MessageCircleQuestion aria-hidden="true" className={ICON_CLASS} />;
    case "monitor":
      return <Eye aria-hidden="true" className={ICON_CLASS} />;
  }
}

export interface RestartItemRowProps {
  icon: ReactNode;
  label: ReactNode;
  /** Commands read in mono. */
  mono?: boolean;
  /** The session and the project. */
  place: string;
  /** Facts and controls on the right. */
  end?: ReactNode;
  className?: string;
}

/** Icon, label over its place, and one fact or action on the right. */
export function RestartItemRow({
  icon,
  label,
  mono = false,
  place,
  end,
  className,
}: RestartItemRowProps) {
  return (
    <li className={cn("flex min-h-11 min-w-0 items-center gap-3 py-1.5", className)}>
      <span className="grid size-4 shrink-0 place-items-center">{icon}</span>
      <span className="flex min-w-0 flex-1 flex-col">
        <span
          className={cn(
            "truncate text-small-body text-fg-strong",
            mono ? "font-mono" : "font-medium"
          )}
          title={typeof label === "string" ? label : undefined}
        >
          {label}
        </span>
        <span className="truncate text-meta text-muted-foreground">{place}</span>
      </span>
      {end ? (
        <span className="flex shrink-0 items-center gap-2 text-meta text-muted-foreground tabular-nums">
          {end}
        </span>
      ) : null}
    </li>
  );
}
