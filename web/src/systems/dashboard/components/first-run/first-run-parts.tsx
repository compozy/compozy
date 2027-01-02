import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode, Ref } from "react";
import { ArrowLeft } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

export function FirstRunHeading({
  children,
  ref,
}: {
  children: ReactNode;
  ref?: Ref<HTMLHeadingElement>;
}) {
  return (
    <h2
      className="text-display-2xl font-semibold text-balance text-fg-strong outline-none"
      ref={ref}
      tabIndex={-1}
    >
      {children}
    </h2>
  );
}

export function FirstRunBackButton({ onBack }: { onBack: () => void }) {
  const locale = useLocale();
  return (
    <Button className="-ms-2 mb-1.5" onClick={onBack} size="sm" type="button" variant="ghost">
      <ArrowLeft aria-hidden="true" />
      {m.dashboard_first_all_tasks({}, { locale })}
    </Button>
  );
}

/** The foot of a task: one line about the actions, and the actions. */
export function FirstRunActionBar({ note, children }: { note: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-end gap-2 border-t border-line-soft pt-3">
      <p className="min-w-0 basis-full text-small-body text-pretty text-muted-foreground sm:me-auto sm:basis-0 sm:grow">
        {note}
      </p>
      {children}
    </div>
  );
}
