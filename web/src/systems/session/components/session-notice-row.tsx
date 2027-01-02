import type { ReactNode } from "react";

export interface SessionNoticeRowProps {
  /** One 16 px icon. Its color says if the row needs the operator. */
  icon: ReactNode;
  title: string;
  /** Why the work stopped, or what to do first. */
  reason: ReactNode;
  /** The actions that can work now. An action that cannot work is absent, not disabled. */
  children?: ReactNode;
}

/** A transcript row about work that stopped, with its reason and its actions. */
export function SessionNoticeRow({ icon, title, reason, children }: SessionNoticeRowProps) {
  return (
    <section
      aria-label={title}
      className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-lg bg-card px-4 py-3 shadow-card"
    >
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-2.5">
        <span aria-hidden="true" className="mt-0.5 shrink-0 *:[svg]:size-4">
          {icon}
        </span>
        <div className="flex min-w-0 flex-col gap-0.5">
          <p className="text-body font-medium text-fg-strong">{title}</p>
          <p className="text-small-body text-pretty wrap-anywhere text-muted-foreground">
            {reason}
          </p>
        </div>
      </div>
      {children ? <div className="flex flex-wrap items-center gap-2">{children}</div> : null}
    </section>
  );
}
