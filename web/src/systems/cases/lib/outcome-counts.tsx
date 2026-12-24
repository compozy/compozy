/** `2 failed`, `1 got stuck`: every outcome with its count, worst first. */
import { useLocale } from "@compozy/i18n/react";

import { OutcomeMark } from "../components/outcome-mark";
import { outcomeCount } from "./labels";
import type { OutcomeCount } from "./selectors";

export function OutcomeCounts({ outcomes }: { outcomes: readonly OutcomeCount[] }) {
  const locale = useLocale();
  return outcomes.map(({ status, count }) => (
    <span className="inline-flex items-center gap-1.5 text-muted-foreground" key={status}>
      <OutcomeMark className="size-3" status={status} />
      {outcomeCount(status, count, locale)}
    </span>
  ));
}
