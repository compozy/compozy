import type { ReactNode } from "react";

import { cn } from "@/lib/utils";
import { onDisclosureArrowKey } from "../../lib/session-list-stops";
import {
  SessionListDisclosureMark,
  type SessionListLeadingSignal,
} from "./session-list-disclosure-mark";

export interface SessionListGroupToggleProps {
  collapsed: boolean;
  /** The rows the group holds; `null` shows none (a search narrows what it would count). */
  count: number | string | null;
  identity: ReactNode;
  /** Top-level sections keep their own icon when the disclosure shows activity. */
  sectionIcon?: ReactNode;
  detail?: ReactNode;
  title?: string;
  onToggle?: () => void;
  /** What a collapsed group still has to say about its rows, after its identity. */
  signal?: ReactNode;
  /** A collapsed group's needs-you and running counts, for its leading glyph (#1926). */
  leading?: SessionListLeadingSignal;
  /** The group's own mark in the leading cell at rest; hover shows the chevron. */
  mark?: ReactNode;
  testId?: string;
}

/** A group header's collapse toggle: chevron (or leading state glyph), identity, collapsed signal and count. */
export function SessionListGroupToggle({
  collapsed,
  count,
  identity,
  sectionIcon,
  detail,
  title,
  onToggle,
  signal,
  leading,
  mark,
  testId,
}: SessionListGroupToggleProps) {
  const disclosure = <SessionListDisclosureMark mark={mark} open={!collapsed} signal={leading} />;
  return (
    <button
      type="button"
      aria-expanded={!collapsed}
      data-testid={testId}
      data-sidebar-stop="group"
      title={title}
      className={cn(
        "group/disclosure flex min-w-0 flex-1 items-center gap-2 rounded-sm py-1 ps-2 text-left transition-colors hover:bg-surface-2 focus-visible:shadow-focus-ring focus-visible:outline-none",
        sectionIcon ? "min-h-8 pe-1 whitespace-nowrap" : "min-h-7 pe-2"
      )}
      onClick={onToggle}
      onKeyDown={event => onDisclosureArrowKey(event, !collapsed, onToggle)}
    >
      {sectionIcon ? (
        <span className="grid size-4 shrink-0 place-items-center">{sectionIcon}</span>
      ) : (
        disclosure
      )}
      <span className="flex min-w-0 flex-1 items-center gap-1.5">
        {identity}
        {sectionIcon ? disclosure : null}
        {detail}
      </span>
      {collapsed ? signal : null}
      {count === null ? null : (
        <span className="shrink-0 text-eyebrow text-subtle tabular-nums">{count}</span>
      )}
    </button>
  );
}
