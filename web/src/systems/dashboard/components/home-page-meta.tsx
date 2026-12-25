import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ComponentProps } from "react";

import { cn } from "@compozy/ui";

export interface HomePageMetaProps extends ComponentProps<"div"> {
  workspaceName: string | null;
  /** Injected for deterministic tests; defaults to the current date. */
  today?: Date;
}

/**
 * Demoted page meta line — the window head owns identity, so the body opens
 * with a 12px date · project line instead of a second H1.
 */
export function HomePageMeta({ workspaceName, today, className, ...props }: HomePageMetaProps) {
  const locale = useLocale();

  const [mountedAt] = useState(() => new Date());
  return (
    <div
      className={cn(
        "mb-4 flex flex-wrap items-center gap-2 border-b border-line pb-3.5 text-small-body text-subtle",
        className
      )}
      data-slot="home-page-meta"
      {...props}
    >
      <span>
        {(today ?? mountedAt).toLocaleDateString(locale, {
          weekday: "long",
          month: "short",
          day: "numeric",
        })}
      </span>
      {workspaceName ? (
        <>
          <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
          <span>
            {m.dashboard_project({}, { locale })}
            <span className="font-medium text-muted-foreground">{workspaceName}</span>
          </span>
        </>
      ) : null}
    </div>
  );
}
