/** The route of the quiet heartbeats: the address owns the filters, the daemon owns the groups. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import { PillGroup } from "@compozy/ui";

import { useCasesTopbar } from "../hooks/use-cases-topbar";
import { useQuietHeartbeats } from "../hooks/use-quiet-heartbeats";
import { DEFAULT_QUIET_PERIOD, type QuietPeriod, type QuietSearch } from "../lib/quiet-search";
import { QuietHeartbeats } from "./quiet-heartbeats";
import { QuietError, QuietLoading } from "./quiet-placeholders";

export function QuietPage({ search, onBack }: { search: QuietSearch; onBack: () => void }) {
  const locale = useLocale();
  const navigate = useNavigate();
  useCasesTopbar(onBack, "quiet");
  const { read, since, scope, now } = useQuietHeartbeats(search);
  const go = (next: QuietSearch) =>
    void navigate({ to: "/quiet-heartbeats", search: next, replace: true });
  const period = search.period ?? DEFAULT_QUIET_PERIOD;
  return (
    <div className="@container/case min-h-0 flex-1 overflow-y-auto">
      <div className="mx-auto flex w-full max-w-300 flex-col gap-8 px-3 pt-4 pb-12 @md/case:px-6">
        <div className="flex justify-end">
          <PillGroup<QuietPeriod>
            aria-label={m.cases_quiet_period({}, { locale })}
            className="max-w-full flex-wrap"
            items={[
              { value: "today", label: m.cases_quiet_today({}, { locale }) },
              { value: "24h", label: m.cases_quiet_24h({}, { locale }) },
              { value: "7d", label: m.cases_quiet_7d({}, { locale }) },
            ]}
            onChange={next =>
              go({ ...search, period: next === DEFAULT_QUIET_PERIOD ? undefined : next })
            }
            size="sm"
            value={period}
          />
        </div>
        {read.isPending ? <QuietLoading /> : null}
        {read.isError ? <QuietError onRetry={() => void read.refetch()} /> : null}
        {read.data ? (
          <QuietHeartbeats
            filtered={Boolean(search.instance || search.reason)}
            instance={search.instance}
            key={since}
            now={now}
            onClear={() => go(search.period ? { period: search.period } : {})}
            read={read.data}
            scope={scope}
            since={since}
          />
        ) : null}
      </div>
    </div>
  );
}
