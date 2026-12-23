/** Every source that failed in the period, also in a heartbeat that called a model and is in no group. */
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

import { agentName } from "../case-tracking-shared/fixtures/agents";
import type { QuietPeriod } from "../case-tracking-shared/fixtures/quiet";
import { facts, number, plural } from "../case-tracking-shared/format";
import type { SourceFailure } from "../case-tracking-shared/model";
import { QuietCheckIns } from "./quiet-check-ins";
import { stamp } from "./quiet-text";
import type { QuietScenario } from "./scenarios";

const CHEVRON =
  "h-[1lh] w-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none";

function modelText(failure: SourceFailure, locale: ReturnType<typeof useLocale>): string | null {
  const { count, called_model_count: called } = failure;
  if (called === 0) return null;
  if (count === 1) return m.cases_quiet_called_model({}, { locale });
  return plural(
    called,
    (input, options) =>
      m.cases_quiet_called_model_of_one({ ...input, total: number(count, locale) }, options),
    (input, options) =>
      m.cases_quiet_called_model_of_other({ ...input, total: number(count, locale) }, options),
    locale
  );
}

/** The error is text of the source, so it is never markup. */
function FailureRow({
  failure,
  period,
  scenario,
}: {
  failure: SourceFailure;
  period: QuietPeriod;
  scenario: QuietScenario;
}) {
  const locale = useLocale();
  const { agent_instance_id, count, error, last_at, last_success_at: success, source_id } = failure;
  const model = modelText(failure, locale);
  const times = [
    plural(count, m.cases_way_failures_one, m.cases_way_failures_other, locale),
    m.cases_quiet_last_failure({ time: stamp(last_at, locale) }, { locale }),
    success
      ? m.cases_quiet_last_success({ time: stamp(success, locale) }, { locale })
      : m.cases_quiet_never_success({}, { locale }),
  ];
  return (
    <li>
      <Collapsible className="border-t border-line-soft">
        <CollapsibleTrigger className="group/failure flex w-full items-start gap-3 rounded-md py-2.5 text-left text-small-body outline-none transition-colors duration-fast hover:bg-hover focus-visible:shadow-focus-inset">
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="wrap-anywhere">
              <span className="font-medium text-fg">{source_id}</span>{" "}
              <span className="text-muted-foreground">{agentName(failure.agent_name)}</span>
            </span>
            <span className="font-mono text-xs/5 wrap-anywhere text-fg-2">{error.detail}</span>
            <span className="text-xs text-muted-foreground tabular-nums">{facts(times)}</span>
            {model ? <span className="text-xs text-fg-2">{model}</span> : null}
          </span>
          <ChevronRight
            aria-hidden="true"
            className={`${CHEVRON} group-data-panel-open/failure:rotate-90`}
          />
        </CollapsibleTrigger>
        <CollapsibleContent className="pt-1 pb-4">
          <QuietCheckIns
            facts={scenario.facts}
            filter={{ agent_instance_id, failed_source: source_id }}
            period={period}
            total={count}
          />
        </CollapsibleContent>
      </Collapsible>
    </li>
  );
}

export function FailedSources({
  failures,
  period,
  scenario,
}: {
  failures: readonly SourceFailure[];
  period: QuietPeriod;
  scenario: QuietScenario;
}) {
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
        <Collapsible defaultOpen={scenario.failuresOpen}>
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
                  period={period}
                  scenario={scenario}
                />
              ))}
            </ul>
          </CollapsibleContent>
        </Collapsible>
      </AlertDescription>
    </Alert>
  );
}
