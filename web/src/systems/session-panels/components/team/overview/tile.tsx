import { cn } from "@compozy/ui";
import type { LucideIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

export interface TileProps {
  icon: LucideIcon;
  title: string;
  value: string;
  /** The second fact, for the tooltip and the accessible name. */
  hint?: string;
  onOpen: () => void;
  testId: string;
  /** One small drawing of the value. */
  children?: ReactNode;
}

/** A short look at the run. It opens the place behind it. */
export function Tile({ icon: Icon, title, value, hint, onOpen, testId, children }: TileProps) {
  return (
    <button
      aria-label={hint ? `${title}: ${value}. ${hint}` : `${title}: ${value}`}
      className="flex min-w-0 flex-col gap-2.5 bg-card px-4 py-3.5 text-left outline-none transition-colors duration-fast ease-out hover:bg-surface-2 focus-visible:shadow-focus-inset"
      data-testid={testId}
      onClick={onOpen}
      title={hint}
      type="button"
    >
      <span className="flex w-full min-w-0 items-center gap-2 text-meta">
        <Icon aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
        <span className="truncate text-fg-2">{title}</span>
        <span className="ml-auto shrink-0 font-medium text-fg-strong tabular-nums">{value}</span>
      </span>
      <span className="flex h-7 w-full items-center">{children}</span>
    </button>
  );
}

export interface SharePart {
  id: string;
  value: number;
  /** A utility class for the paint. */
  className?: string;
  /** A CSS color, for a group. */
  color?: string;
}

/** Parts of a whole on one bar. The track is what is left. */
export function ShareBar({ parts, whole }: { parts: readonly SharePart[]; whole: number }) {
  if (whole <= 0) return null;
  return (
    <span
      aria-hidden="true"
      className="flex h-2.5 w-full gap-0.5 overflow-hidden rounded-pill bg-surface-2"
    >
      {parts.map(part =>
        part.value > 0 ? (
          <span
            className={cn("h-full min-w-1 rounded-xxs", part.className)}
            key={part.id}
            style={{ width: `${(part.value / whole) * 100}%`, background: part.color }}
          />
        ) : null
      )}
    </span>
  );
}
