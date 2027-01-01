import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { Check, FileText, Radio, TriangleAlert, X } from "@compozy/ui/icons";
import { GithubLogo } from "@compozy/ui/logos";

import { MetadataList, Pill } from "@compozy/ui";

import {
  ruleFieldLabel,
  ruleMatches,
  ruleText,
  ruleValueLabel,
  sampleFieldText,
  type SampleFields,
} from "../../../lib/automation-filter-rules";
import type { ReadyTriggerId } from "../../../lib/automation-trigger-templates";
import type { AutomationFilterRule } from "../../../types";

interface FilterSampleProps {
  trigger: ReadyTriggerId | null;
  sample: SampleFields;
  /** The fields that each event has. A rule can use them, and the example does not list them. */
  envelope?: SampleFields;
  /** The complete rows. A row without a value decides nothing yet. */
  rules: readonly AutomationFilterRule[];
}

function bareField(field: string): string {
  return field.trim().replace(/^data\./, "");
}

/** An example event, and the rows that stop it. */
export function FilterSample({ trigger, sample, envelope, rules }: FilterSampleProps) {
  const locale = useLocale();
  const failing = rules.filter(rule => !ruleMatches(rule, { ...envelope, ...sample }));
  const failed = new Set(failing.map(rule => bareField(rule.field)));
  const shown = Object.entries(sample).filter(([field]) => field !== "url" || failed.has(field));
  const absent = failing.filter(rule => !(bareField(rule.field) in sample));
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
            <span className={failed.has(field) ? "text-warning" : "text-fg"}>
              {ruleValueLabel(field, sampleFieldText(value), locale)}
              {failed.has(field) ? (
                <SampleNote text={m.automation_does_not_match({}, { locale })} />
              ) : null}
            </span>
          </MetadataList.Row>
        ))}
      </MetadataList>
      {absent.length > 0 ? (
        <ul className="border-t border-line-soft px-3.5 py-2.5 text-small-body text-warning">
          {absent.map(rule => (
            <li key={ruleText(rule, locale)}>
              {ruleText(rule, locale)}
              <SampleNote text={m.automation_not_in_this_event({}, { locale })} />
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
