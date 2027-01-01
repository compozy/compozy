import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, CircleSlash, ListFilter, Play } from "@compozy/ui/icons";

import { Button, Empty, SkeletonRegion, Spinner, Time } from "@compozy/ui";

import type { AutomationDiscarded } from "../../hooks/use-automation-checks";
import type { AutomationDiscardedRow } from "../../lib/automation-discarded";
import { AutomationDetailSection } from "./automation-detail-section";
import { AutomationRunLinkButton } from "./automation-run-link";
import { PANEL_SHELL } from "./automation-run-list-classes";
import { AutomationRunRowsSkeleton } from "./automation-run-list-skeleton";

/** The last events that the filter stopped. A person can start the run of each one time. */
export function AutomationDiscardedEvents({ discarded }: { discarded: AutomationDiscarded }) {
  const locale = useLocale();
  const { rows, isLoading, error } = discarded;
  return (
    <AutomationDetailSection
      count={isLoading || error ? undefined : rows.length}
      data-testid="automation-discarded"
      gist={m.automation_discarded_gist({}, { locale })}
      icon={ListFilter}
      label={m.automation_discarded_events({}, { locale })}
    >
      <div className={PANEL_SHELL}>
        {isLoading ? (
          <SkeletonRegion label={m.automation_loading_discarded({}, { locale })}>
            <AutomationRunRowsSkeleton />
          </SkeletonRegion>
        ) : error ? (
          <Empty
            action={
              <Button onClick={discarded.onRetry} size="sm" type="button" variant="neutral">
                {m.automation_try_again({}, { locale })}
              </Button>
            }
            className="px-4 py-7"
            data-testid="automation-discarded-error"
            description={error.message}
            fill={false}
            icon={AlertCircle}
            title={m.automation_couldnt_load_discarded({}, { locale })}
          />
        ) : rows.length === 0 ? (
          <p className="px-4 py-3 text-small-body text-muted-foreground">
            {m.automation_nothing_discarded({}, { locale })}
          </p>
        ) : (
          <ul className="divide-y divide-line-soft">
            {rows.map(row => (
              <DiscardedRow
                failure={discarded.failure?.id === row.id ? discarded.failure.message : null}
                key={row.id}
                locked={discarded.startingId !== null}
                onRun={() => discarded.onRun(row.id)}
                row={row}
                starting={discarded.startingId === row.id}
              />
            ))}
          </ul>
        )}
      </div>
    </AutomationDetailSection>
  );
}

interface DiscardedRowProps {
  row: AutomationDiscardedRow;
  starting: boolean;
  /** One run starts at a time. */
  locked: boolean;
  failure: string | null;
  onRun: () => void;
}

function DiscardedRow({ row, starting, locked, failure, onRun }: DiscardedRowProps) {
  const locale = useLocale();
  return (
    <li
      className="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3"
      data-testid={`automation-discarded-${row.id}`}
    >
      <div className="min-w-0 flex-1 basis-64">
        <p className="text-small-body font-medium text-pretty wrap-anywhere text-fg">{row.title}</p>
        {row.summary ? (
          <p className="mt-0.5 line-clamp-2 text-small-body wrap-anywhere text-muted-foreground">
            {row.summary}
          </p>
        ) : null}
        <p className="mt-1 flex items-start gap-1.5 text-eyebrow text-subtle">
          <CircleSlash aria-hidden="true" className="mt-0.5 size-3 shrink-0" />
          <span className="min-w-0 text-pretty wrap-anywhere">
            {m.automation_did_not_match({ rule: row.rule }, { locale })}
          </span>
        </p>
        {failure ? (
          <p className="mt-1 text-small-body wrap-anywhere text-destructive" role="alert">
            {failure}
          </p>
        ) : null}
      </div>
      <Time
        className="text-meta whitespace-nowrap tabular-nums text-muted-foreground"
        iso={row.at}
      />
      <div className="flex min-w-34 justify-end @max-lg/runs:ms-auto">
        {row.link ? (
          <AutomationRunLinkButton
            data-testid={`automation-discarded-open-${row.id}`}
            link={row.link}
          />
        ) : row.started ? (
          <span className="text-small-body text-subtle">
            {m.automation_discarded_started({}, { locale })}
          </span>
        ) : (
          <Button
            aria-label={m.automation_run_anyway_for({ title: row.title }, { locale })}
            data-testid={`automation-discarded-run-${row.id}`}
            disabled={locked}
            onClick={onRun}
            size="xs"
            type="button"
            variant="secondary"
          >
            {starting ? <Spinner className="size-3" /> : <Play aria-hidden="true" />}
            {starting
              ? m.automation_starting({}, { locale })
              : m.automation_run_anyway({}, { locale })}
          </Button>
        )}
      </div>
    </li>
  );
}
