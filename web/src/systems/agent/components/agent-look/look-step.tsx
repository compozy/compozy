/** One step of the chooser: its name, the pick of now, a count and a short note. */
import type { ReactNode } from "react";

export interface LookStepProps {
  title: string;
  value: string;
  count?: string;
  note?: string | null;
  action?: ReactNode;
  children: ReactNode;
}

export function LookStep({ title, value, count, note, action, children }: LookStepProps) {
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-2">
      <div className="flex min-h-6 min-w-0 items-center gap-2">
        <h3 className="shrink-0 text-small-body font-medium text-muted-foreground">{title}</h3>
        <span className="truncate text-small-body font-medium text-fg-strong">{value}</span>
        {count ? <span className="shrink-0 text-meta text-subtle">{count}</span> : null}
        <span
          aria-live="polite"
          className="ml-auto min-w-0 truncate text-meta text-muted-foreground"
        >
          {note}
        </span>
        {action}
      </div>
      {children}
    </section>
  );
}
