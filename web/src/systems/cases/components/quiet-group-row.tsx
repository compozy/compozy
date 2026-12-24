/**
 * Heartbeats that ended for the same reason. Closed, it still says how many, when and why. The
 * quiet heartbeats screen and the Heartbeat page share this row.
 */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import {
  ChevronRight,
  Circle,
  CircleAlert,
  CircleHelp,
  Minus,
  Moon,
  SkipForward,
} from "@compozy/ui/icons";

import {
  buttonVariants,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@compozy/ui";

import { agentInstanceBinding } from "@/systems/agent";

import type { QuietScope } from "../adapters/quiet-api";
import { plural } from "../lib/format";
import { untilAfter } from "../lib/quiet-search";
import { isUnproven, rangeText, reasonHelp, reasonLabel, stamp } from "../lib/quiet-text";
import { quietReasonOf, type QuietAgent, type QuietGroup, type QuietSource } from "../types";
import { QuietCheckIns } from "./quiet-check-ins";
import { UntrustedText } from "./untrusted-text";

const ICON = "h-[1lh] w-3.5 shrink-0";

function ReasonIcon({ group }: { group: QuietGroup }) {
  const reason = quietReasonOf(group.reason);
  if (reason === "source_failed") {
    return <CircleAlert aria-hidden="true" className={cn(ICON, "text-destructive")} />;
  }
  const quiet = cn(ICON, "text-subtle");
  if (isUnproven(group)) return <CircleHelp aria-hidden="true" className={quiet} />;
  if (reason === "outside_active_window") return <Moon aria-hidden="true" className={quiet} />;
  if (reason === "not_run") return <SkipForward aria-hidden="true" className={quiet} />;
  if (reason === "nothing_changed") return <Minus aria-hidden="true" className={quiet} />;
  return <Circle aria-hidden="true" className={quiet} />;
}

/** What one source returned. The error is text of the source, so it is never markup. */
function SourceRow({ source, now }: { source: QuietSource; now: number }) {
  const locale = useLocale();
  const { error, items, last_success_at: success } = source;
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] gap-x-4 gap-y-0.5 py-2 text-small-body @xl/case:grid-cols-[14em_minmax(0,1fr)]">
      <UntrustedText className="text-fg-2">{source.source_id}</UntrustedText>
      {error ? (
        <span className="flex min-w-0 flex-col gap-0.5">
          <UntrustedText className="font-mono text-xs/5 text-fg">{error.detail}</UntrustedText>
          <span className="text-xs text-muted-foreground tabular-nums">
            {success
              ? m.cases_quiet_last_success({ time: stamp(success, now, locale) }, { locale })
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
  group,
  agent,
  since,
  scope,
  now,
}: {
  group: QuietGroup;
  /** The agent as it is now; its active hours explain an outside-hours group. */
  agent: QuietAgent | undefined;
  /** Start of the period of the read that counted the group. */
  since: string;
  scope: QuietScope;
  now: number;
}) {
  const locale = useLocale();
  const help = reasonHelp(group, agent, locale);
  return (
    <Collapsible className="@container/case border-t border-line-soft">
      <CollapsibleTrigger className="group/quiet flex w-full items-start gap-3 rounded-md px-3 py-3 text-left text-small-body outline-none transition-colors duration-fast hover:bg-hover focus-visible:shadow-focus-inset">
        <ReasonIcon group={group} />
        <span className="flex min-w-0 flex-1 flex-col gap-x-6 gap-y-1 @2xl/case:flex-row @2xl/case:items-baseline">
          <span className="flex min-w-0 flex-1 flex-col gap-0.5">
            <span className="font-medium text-fg">{reasonLabel(group, locale)}</span>
            {help ? <span className="wrap-anywhere text-muted-foreground">{help}</span> : null}
          </span>
          <span className="flex shrink-0 flex-wrap gap-x-4 tabular-nums @2xl/case:justify-end">
            <span className="text-fg-2">
              {plural(group.count, m.cases_quiet_count_one, m.cases_quiet_count_other, locale)}
            </span>
            <span className="text-muted-foreground @2xl/case:min-w-36 @2xl/case:text-right">
              {rangeText(group, now, locale)}
            </span>
          </span>
        </span>
        <ChevronRight
          aria-hidden="true"
          className="h-[1lh] w-3.5 shrink-0 text-subtle transition-transform duration-fast group-data-panel-open/quiet:rotate-90 motion-reduce:transition-none"
        />
      </CollapsibleTrigger>
      <CollapsibleContent className="flex flex-col gap-4 pt-1 pr-3 pb-5 pl-9.5">
        {group.sources.length > 0 ? (
          <ul className="m-0 list-none divide-y divide-line-soft p-0">
            {group.sources.map(source => (
              <SourceRow key={source.source_id} now={now} source={source} />
            ))}
          </ul>
        ) : null}
        <QuietCheckIns
          filter={{
            ...scope,
            quiet_reason: group.reason,
            ...(group.raw_reason ? { raw_reason: group.raw_reason } : {}),
            evidence: group.evidence,
            since,
            until: untilAfter(group.last_at),
          }}
          instanceId={group.agent_instance_id}
          total={group.count}
        />
        {group.reason === "source_failed" ? (
          <Link
            className={buttonVariants({
              className: "h-auto min-h-7 max-w-full self-start py-1 whitespace-normal",
              size: "sm",
              variant: "secondary",
            })}
            params={{ name: group.agent_name, page: "check-ins" }}
            search={agent ? agentInstanceBinding(agent) : {}}
            to="/agents/$name/$page"
          >
            {m.cases_quiet_show_source({}, { locale })}
          </Link>
        ) : null}
      </CollapsibleContent>
    </Collapsible>
  );
}
