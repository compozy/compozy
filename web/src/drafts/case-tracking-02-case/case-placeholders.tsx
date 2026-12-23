/** The case screen without a case to show: loading, an error, and one answer for absent or denied. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert, Lock } from "@compozy/ui/icons";

import { Alert, AlertAction, AlertTitle, Button, Empty, Skeleton } from "@compozy/ui";

import { clock } from "../case-tracking-shared/format";

export function CaseLoading() {
  const locale = useLocale();
  return (
    <div
      aria-busy="true"
      aria-label={m.cases_loading_case({}, { locale })}
      className="mx-auto flex w-full max-w-260 flex-col gap-7"
      role="status"
    >
      <div className="flex flex-col gap-3.5">
        <Skeleton className="h-4 w-48 max-w-full" />
        <Skeleton className="h-7 w-120 max-w-full" />
        <Skeleton className="h-4 w-72 max-w-full" />
      </div>
      <Skeleton className="h-16 w-full" />
      {[0, 1, 2, 3].map(row => (
        <div className="grid grid-cols-[1.75rem_minmax(0,1fr)] gap-x-4" key={row}>
          <Skeleton className="size-7 rounded-full" />
          <div className="flex flex-col gap-2 pb-4">
            <Skeleton className="h-4 w-36" />
            <Skeleton className="h-4 w-full" />
            <Skeleton className="h-4 w-2/3" />
          </div>
        </div>
      ))}
    </div>
  );
}

/** The last read stays on screen under this alert. */
export function CaseReadError({ at, onRetry }: { at: string; onRetry: () => void }) {
  const locale = useLocale();
  return (
    <Alert className="mx-auto max-w-260" variant="destructive">
      <CircleAlert aria-hidden="true" />
      <AlertTitle>
        {m.cases_error_case({}, { locale })}{" "}
        {m.cases_last_read({ time: clock(at, locale) }, { locale })}
      </AlertTitle>
      <AlertAction>
        <Button onClick={onRetry} size="sm" type="button" variant="secondary">
          {m.cases_try_again({}, { locale })}
        </Button>
      </AlertAction>
    </Alert>
  );
}

export function CaseUnavailable({ onBack }: { onBack: () => void }) {
  const locale = useLocale();
  return (
    <Empty
      action={
        <Button onClick={onBack} type="button" variant="secondary">
          {m.cases_back_to_cases({}, { locale })}
        </Button>
      }
      icon={Lock}
      title={m.cases_unavailable({}, { locale })}
    />
  );
}
