import { cn } from "@compozy/ui";
import type { ReactNode } from "react";

export interface ListDividerProps {
  /** The line before the first new message. */
  fresh?: boolean;
  children: ReactNode;
}

/** One line across the chat with a few words. */
export function ListDivider({ fresh = false, children }: ListDividerProps) {
  const line = cn("h-px flex-1", fresh ? "bg-brand/40" : "bg-line-soft");
  return (
    <div
      className={cn(
        "flex items-center gap-3 py-1 text-meta",
        fresh ? "font-medium text-brand-strong" : "text-subtle"
      )}
      role="separator"
    >
      <span className={line} />
      <span className="flex items-center gap-1.5">{children}</span>
      <span className={line} />
    </div>
  );
}
