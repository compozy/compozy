/** Every source that failed in the period, also in a heartbeat that called a model and is in no group. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@compozy/ui";
import { humanizeAgentSlug } from "@compozy/client-core/identity";

import type { QuietScope } from "../adapters/quiet-api";
import { list, number, plural } from "../lib/format";
import { untilAfter } from "../lib/quiet-search";
import { stamp } from "../lib/quiet-text";
import type { SourceFailure } from "../types";
import { QuietCheckIns } from "./quiet-check-ins";
import { UntrustedText } from "./untrusted-text";

const CHEVRON =
  "h-[1lh] w-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none";

function modelText(failure: SourceFailure, locale: Locale): string | null {
  const { count, called_model_count: called } = failure;
  if (called === 0) return null;
  if (count === 1) return m.cases_quiet_called_model({}, { locale });
  const total = number(count, locale);
  return plural(
    called,
    (input, options) => m.cases_quiet_called_model_of_one({ ...input, total }, options),
    (input, options) => m.cases_quiet_called_model_of_other({ ...input, total }, options),
    locale
  );
}

interface Window {
  since: string;
  scope: QuietScope;
  now: number;
}

/** The error is text of the source, so it is never markup. */
function FailureRow({ failure, since, scope, now }: Window & { failure: SourceFailure }) {
  const locale = useLocale();
  const { count, error, last_at: last, last_success_at: success, source_id: source } = failure;
  const model = modelText(failure, locale);
  const times = [
    plural(count, m.cases_way_failures_one, m.cases_way_failures_other, locale),
    m.cases_quiet_last_failure({ time: stamp(last, now, locale) }, { locale }),
    success
      ? m.cases_quiet_last_success({ time: stamp(success, now, locale) }, { locale })
      : m.cases_quiet_never_success({}, { locale }),
  ];
  return (
    <li>
      <Collapsible className="border-t border-line-soft">
        <CollapsibleTrigger className="group/failure flex w-full items-start gap-3 rounded-md py-2.5 text-left text-small-body outline-none transition-colors duration-fast hover:bg-hover focus-visible:shadow-focus-inset">
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="wrap-anywhere">
              <UntrustedText className="font-medium text-fg">{source}</UntrustedText>{" "}
              <span className="text-muted-foreground">{humanizeAgentSlug(failure.agent_name)}</span>
            </span>
            {error ? (
              <UntrustedText className="font-mono text-xs/5 text-fg-2">
                {error.detail}
              </UntrustedText>
            ) : null}
            <span className="text-xs text-muted-foreground tabular-nums">
              {list(times, locale)}
            </span>
            {model ? <span className="text-xs text-fg-2">{model}</span> : null}
          </span>
          <ChevronRight
            aria-hidden="true"
            className={`${CHEVRON} group-data-panel-open/failure:rotate-90`}
          />
        </CollapsibleTrigger>
        <CollapsibleContent className="pt-1 pb-4">
          <QuietCheckIns
            filter={{ ...scope, failed_source: source, since, until: untilAfter(last) }}
            instanceId={failure.agent_instance_id}
            total={count}
          />
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}

export function FailedSources({
  failures,
  ...window
}: Window & { failures: readonly SourceFailure[] }) {
  const locale = useLocale();
  if (failures.length === 0) return null;
  return (
    <Alert variant="warning">
      <TriangleAlert aria-hidden="true" />
      <AlertTitle>
        {plural(
          failures.length,
          m.cases_quiet_failed_alert_one,
          m.cases_quiet_failed_alert_other,
          locale
        )}
      </AlertTitle>
      <AlertDescription className="flex flex-col gap-1.5">
        {m.cases_quiet_failed_help({}, { locale })}
        <Collapsible>
          <CollapsibleTrigger className="group/failures flex items-center gap-1.5 rounded-xs text-small-body text-fg outline-none hover:text-fg-strong focus-visible:shadow-focus-ring">
            {m.cases_quiet_failed_show({}, { locale })}
            <ChevronRight
              aria-hidden="true"
              className={`${CHEVRON} group-data-panel-open/failures:rotate-90`}
            />
          </CollapsibleTrigger>
          <CollapsibleContent className="pt-2">
            <ul className="m-0 list-none p-0">
              {failures.map(failure => (
                <FailureRow
                  failure={failure}
                  key={`${failure.agent_instance_id}:${failure.source_id}`}
                  {...window}
                />
              ))}
            </ul>
          </CollapsibleContent>
        </Collapsible>
      </AlertDescription>
    </Alert>
  );
}
