/** Missing records, each named by its kind. The view never closes the space around one (BR-09). */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { gapHelp, gapLabel, stepLabel } from "../lib/labels";
import { stepOf } from "../lib/selectors";
import type { Case, Gap } from "../types";
import { UntrustedText } from "./untrusted-text";

export function GapNote({ data, gap }: { data: Case; gap: Gap }) {
  const locale = useLocale();
  const step = gap.between?.[1] ? stepOf(data, gap.between[1]) : null;
  const help = gapHelp(gap.kind, locale);
  return (
    <p className="m-0 flex flex-col gap-0.5 border-l-2 border-dotted border-line-focus pl-3 text-small-body">
      <span className="text-fg">
        {gapLabel(gap, step ? stepLabel(data, step, locale) : "", locale)}
      </span>
      {help ? <span className="text-muted-foreground">{help}</span> : null}
      {gap.detail ? (
        <UntrustedText className="text-muted-foreground">{gap.detail}</UntrustedText>
      ) : null}
    </p>
  );
}

export function GapList({ data, gaps }: { data: Case; gaps: readonly Gap[] }) {
  const locale = useLocale();
  if (gaps.length === 0) return null;
  return (
    <section
      aria-label={m.cases_gaps_title({}, { locale })}
      className="flex flex-col gap-2 px-2"
      data-gaps=""
    >
      <h2 className="m-0 text-xs font-medium text-muted-foreground">
        {m.cases_gaps_title({}, { locale })}
      </h2>
      {gaps.map(gap => (
        <GapNote data={data} gap={gap} key={gap.id} />
      ))}
    </section>
  );
}
