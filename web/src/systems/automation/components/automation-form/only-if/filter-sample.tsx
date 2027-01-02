import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Check, FileText, Radio, TriangleAlert, X } from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";

import { MetadataList, Pill } from "@compozy/ui";

import {
  rowMatches,
  rowPath,
  sampleFieldText,
  sampleValue,
  type SampleEvent,
} from "../../../lib/automation-filter-match";
import {
  ruleFieldLabel,
  ruleValueLabel,
  rowText,
  type FilterRuleRow,
} from "../../../lib/automation-filter-rules";
import type { ReadyTriggerId } from "../../../lib/automation-trigger-templates";

interface FilterSampleProps {
  trigger: ReadyTriggerId | null;
  event: SampleEvent;
  /** The complete rows of both kinds. A row without a value decides nothing yet. */
  rows: readonly FilterRuleRow[];
}

/** An example event, and each row that stops it. */
export function FilterSample({ trigger, event, rows }: FilterSampleProps) {
  const locale = useLocale();
  const failing = rows.filter(row => !rowMatches(row, event));
  const failed = new Set(failing.map(rowPath));
  const shown = Object.entries(event.data).filter(
    ([field]) => field !== "url" || failed.has(`data.${field}`)
  );
  const listed = new Set(shown.map(([field]) => `data.${field}`));
  // The list has only the fields of the event. A field of each event, or a part of a field, goes below.
  const others = failing.filter(row => !listed.has(rowPath(row)));
  const stops = failing.length > 0;
  const Icon = trigger === "github.issue_opened" ? GithubLogo : trigger === null ? Radio : FileText;
  return (
    <section
      aria-label={m.automation_sample_event({}, { locale })}
      className="overflow-hidden rounded-lg bg-sunken"
      data-testid="automation-filter-sample"
    >
      <header className="flex min-h-11 items-center gap-2 border-b border-line-soft px-3.5">
        <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <span className="min-w-0 flex-1 text-small-body font-medium text-fg">
          {m.automation_sample_event({}, { locale })}
        </span>
        <span role="status">
          <Pill data-testid="automation-filter-sample-result" tone={stops ? "neutral" : "success"}>
            {stops ? <X aria-hidden="true" /> : <Check aria-hidden="true" />}
            {stops
              ? m.automation_would_not_start({}, { locale })
              : m.automation_would_start({}, { locale })}
          </Pill>
        </span>
      </header>
      <MetadataList className="px-3.5 py-3">
        {shown.map(([field, value]) => (
          <MetadataList.Row key={field} label={ruleFieldLabel(field, locale)}>
            <span className={failed.has(`data.${field}`) ? "text-warning" : "text-fg"}>
              {ruleValueLabel(field, sampleFieldText(value), locale)}
              {failed.has(`data.${field}`) ? (
                <SampleNote text={m.automation_does_not_match({}, { locale })} />
              ) : null}
            </span>
          </MetadataList.Row>
        ))}
      </MetadataList>
      {others.length > 0 ? (
        <ul className="border-t border-line-soft px-3.5 py-2.5 text-small-body text-warning">
          {others.map(row => (
            <li key={row.id}>
              {rowText(row, locale)}
              <SampleNote
                text={
                  (sampleValue(event, rowPath(row)) ?? null) === null
                    ? m.automation_not_in_this_event({}, { locale })
                    : m.automation_does_not_match({}, { locale })
                }
              />
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  );
}

function SampleNote({ text }: { text: string }) {
  return (
    <span className="ms-2 inline-flex items-center gap-1 text-eyebrow">
      <TriangleAlert aria-hidden="true" className="size-3" />
      {text}
    </span>
  );
}
