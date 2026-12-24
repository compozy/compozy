/** Quiet heartbeats without a read to show. None of these says that everything was quiet. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert, HeartPulse } from "@compozy/ui/icons";

import { Alert, AlertAction, AlertTitle, Button, Empty, Skeleton } from "@compozy/ui";

const BLOCKS = [
  { id: "first", rows: ["a", "b", "c", "d"] },
  { id: "second", rows: ["a", "b"] },
] as const;

export function QuietLoading() {
  const locale = useLocale();
  return (
    <div
      aria-busy="true"
      aria-label={m.cases_quiet_loading({}, { locale })}
      className="flex flex-col gap-8"
      role="status"
    >
      <Skeleton className="h-4 w-80 max-w-full" />
      {BLOCKS.map(block => (
        <div className="flex flex-col gap-4" key={block.id}>
          <Skeleton className="h-5 w-36" />
          {block.rows.map(row => (
            <Skeleton className="h-9 w-full" key={row} />
          ))}
        </div>
      ))}
    </div>
  );
}

export function QuietError({ onRetry }: { onRetry: () => void }) {
  const locale = useLocale();
  return (
    <Alert variant="destructive">
      <CircleAlert aria-hidden="true" />
      <AlertTitle>{m.cases_quiet_error({}, { locale })}</AlertTitle>
      <AlertAction>
        <Button onClick={onRetry} size="sm" type="button" variant="secondary">
          {m.cases_try_again({}, { locale })}
        </Button>
      </AlertAction>
    </Alert>
  );
}

export function QuietEmpty() {
  const locale = useLocale();
  return (
    <Empty
      description={m.cases_quiet_empty_help({}, { locale })}
      icon={HeartPulse}
      title={m.cases_quiet_empty({}, { locale })}
    />
  );
}
