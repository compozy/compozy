/** Heartbeats that ended for the same reason. Closed, it still says how many, when and why. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import {
  ChevronRight,
  CircleAlert,
  Circle,
  CircleHelp,
  Minus,
  Moon,
  SkipForward,
} from "@compozy/ui/icons";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  toast,
} from "@compozy/ui";

import type { QuietFacts, QuietPeriod } from "../case-tracking-shared/fixtures/quiet";
import { plural } from "../case-tracking-shared/format";
import type { QuietAgentState, QuietCheckGroup, QuietSource } from "../case-tracking-shared/model";
import { QuietCheckIns } from "./quiet-check-ins";
import { isUnproven, rangeText, reasonHelp, reasonLabel, stamp } from "./quiet-text";

const ICON = "h-[1lh] w-3.5 shrink-0";

function ReasonIcon({ group }: { group: QuietCheckGroup }) {
  if (group.reason === "source_failed") {
    return <CircleAlert aria-hidden="true" className={cn(ICON, "text-destructive")} />;
  }
  const quiet = cn(ICON, "text-subtle");
  if (isUnproven(group)) return <CircleHelp aria-hidden="true" className={quiet} />;
  if (group.reason === "outside_active_window") {
    return <Moon aria-hidden="true" className={quiet} />;
  }
  if (group.reason === "not_run") return <SkipForward aria-hidden="true" className={quiet} />;
  if (group.reason === "nothing_changed") return <Minus aria-hidden="true" className={quiet} />;
  return <Circle aria-hidden="true" className={quiet} />;
}

/** What one source returned. The error is text of the source, so it is never markup. */
function SourceRow({ source }: { source: QuietSource }) {
  const locale = useLocale();
  const { error, items, last_success_at: success } = source;
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-x-4 gap-y-0.5 py-2 text-small-body @xl/case:grid-cols-[14em_minmax(0,1fr)]">
      <span className="wrap-anywhere text-fg-2">{source.source_id}</span>
      {error ? (
        <span className="flex min-w-0 flex-col gap-0.5">
          <span className="font-mono text-xs/5 wrap-anywhere text-fg">{error.detail}</span>
          <span className="text-xs text-muted-foreground tabular-nums">
            {success
              ? m.cases_quiet_last_success({ time: stamp(success, locale) }, { locale })
              : m.cases_quiet_never_success({}, { locale })}
          </span>
        </span>
      ) : (
        <span className="text-muted-foreground tabular-nums">
          {items === 0
            ? m.cases_quiet_no_items({}, { locale })
            : plural(items, m.cases_quiet_items_one, m.cases_quiet_items_other, locale)}
        </span>
      )}
    </li>
  );
}

export function QuietGroupRow({
  agent,
  group,
  period,
  facts,
  checkIns,
  defaultOpen,
}: {
  agent: QuietAgentState;
  group: QuietCheckGroup;
  period: QuietPeriod;
  facts: QuietFacts;
  /** What the read of the open group does. */
  checkIns?: "loading" | "error";
  defaultOpen: boolean;
}) {
  const locale = useLocale();
  const failed = group.reason === "source_failed";
  const help = reasonHelp(agent, group, locale);
  const openSources = m.cases_quiet_show_source({}, { locale });
  return (
    <Collapsible className="border-t border-line-soft" defaultOpen={defaultOpen}>
      <CollapsibleTrigger className="group/quiet flex w-full items-start gap-3 rounded-md px-3 py-3 text-left text-small-body outline-none transition-colors duration-fast hover:bg-hover focus-visible:shadow-focus-inset">
        <ReasonIcon group={group} />
        <span className="flex min-w-0 flex-1 flex-col gap-x-6 gap-y-1 @2xl/case:flex-row @2xl/case:items-baseline">
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="text-small-body font-medium text-fg">
              {reasonLabel(group, locale)}
            </span>
            {help ? (
              <span className="text-small-body wrap-anywhere text-muted-foreground">{help}</span>
            ) : null}
          </span>
          <span className="flex shrink-0 flex-wrap gap-x-4 text-small-body tabular-nums @2xl/case:justify-end">
            <span className="text-fg-2">
              {plural(group.count, m.cases_quiet_count_one, m.cases_quiet_count_other, locale)}
            </span>
            <span className="text-muted-foreground @2xl/case:min-w-36 @2xl/case:text-right">
              {rangeText(group, locale)}
            </span>
          </span>
        </span>
        <ChevronRight
          aria-hidden="true"
          className="h-[1lh] w-3.5 shrink-0 text-subtle transition-transform duration-fast group-data-panel-open/quiet:rotate-90 motion-reduce:transition-none"
        />
      </CollapsibleTrigger>
      <CollapsibleContent className="flex flex-col gap-4 pt-1 pr-3 pb-5 pl-9.5">
        {group.sources?.length ? (
          <ul className="m-0 list-none divide-y divide-line-soft p-0">
            {group.sources.map(source => (
              <SourceRow key={source.source_id} source={source} />
            ))}
          </ul>
        ) : null}
        <QuietCheckIns
          facts={facts}
          filter={{
            agent_instance_id: group.agent_instance_id,
            quiet_reason: group.reason,
            raw_reason: group.raw_reason,
            evidence: group.evidence,
          }}
          period={period}
          read={checkIns}
          total={group.count}
        />
        {failed ? (
          <Button
            className="h-auto min-h-7 max-w-full self-start py-1 whitespace-normal"
            onClick={() => toast.message(openSources)}
            size="sm"
            type="button"
            variant="secondary"
          >
            {openSources}
          </Button>
        ) : null}
      </CollapsibleContent>
    </Collapsible>
  );
}
