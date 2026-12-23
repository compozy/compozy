/** One case in one row. A narrow window moves everything but the title and the state below them. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { protoHref } from "@protohq/cli";

import { ListingRow } from "@compozy/ui";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { agentName } from "../case-tracking-shared/fixtures/agents";
import { LIST_NOW, screenOf } from "../case-tracking-shared/fixtures/cases";
import { clock, day, duration, list, number, plural } from "../case-tracking-shared/format";
import {
  agentText,
  caseStateLabel,
  outcomeCount,
  seenAgainText,
} from "../case-tracking-shared/labels";
import { CaseStateMark, OutcomeMark } from "../case-tracking-shared/marks";
import type { AgentRef, CaseSummary } from "../case-tracking-shared/model";
import { hasWork, isUntouched } from "./query";

const stateText = (data: CaseSummary, locale: Locale) =>
  isUntouched(data)
    ? m.cases_no_work_state({}, { locale })
    : caseStateLabel(data.state, locale, data.outcome !== undefined);

const agentLabel = ({ agent_name, role }: AgentRef, locale: Locale) =>
  agentText({ label: agentName(agent_name), role }, locale);

const updatedText = (at: string, locale: Locale) =>
  at.slice(0, 10) === LIST_NOW.slice(0, 10) ? clock(at, locale) : day(at, locale);

function elapsed(data: CaseSummary, locale: Locale) {
  const length = Date.parse(data.updated_at) - Date.parse(data.opened_at);
  return {
    value: duration(length, locale),
    label: data.closed_at ? m.cases_row_total({}, { locale }) : m.cases_row_elapsed({}, { locale }),
  };
}

function failuresOf({ counts }: CaseSummary, locale: Locale) {
  if (counts.failures > 0) {
    return { status: "failed", text: outcomeCount("failed", counts.failures, locale) } as const;
  }
  if (counts.stalls === 0) return null;
  return { status: "stalled", text: outcomeCount("stalled", counts.stalls, locale) } as const;
}

function titleOf(data: CaseSummary, locale: Locale) {
  return data.origin.accessible ? data.title : m.cases_origin_denied({}, { locale });
}

function rowName(data: CaseSummary, locale: Locale): string {
  const failures = failuresOf(data, locale);
  const time = elapsed(data, locale);
  return list(
    [
      m.cases_row_open({ title: titleOf(data, locale) }, { locale }),
      stateText(data, locale),
      ...(failures ? [failures.text] : []),
      ...(data.last_agent ? [agentLabel(data.last_agent, locale)] : []),
      ...(hasWork(data) ? [`${time.value} ${time.label}`] : []),
    ],
    locale
  );
}

function Facts({ data }: { data: CaseSummary }) {
  const locale = useLocale();
  const { last_agent: agent, matched_signal: matched, origin } = data;
  const signals = data.signals_total ?? 1;
  return (
    <ListingRow.Meta className="text-xs text-muted-foreground">
      <span className="font-medium text-fg-2 @min-[52em]/listing-row:hidden">
        {stateText(data, locale)}
      </span>
      {origin.accessible ? (
        <>
          <span>{origin.label}</span>
          <span className="tabular-nums">
            {signals > 1
              ? plural(signals, m.cases_signals_one, m.cases_signals_other, locale)
              : data.case_key}
          </span>
        </>
      ) : null}
      {agent ? (
        <span className="inline-flex items-center gap-1.5">
          <AgentAvatar
            appearance={{ avatar: "generated", seed: agent.agent_name }}
            label={agentLabel(agent, locale)}
            quietIdle
            size={14}
            state="unknown"
          />
          {agentLabel(agent, locale)}
        </span>
      ) : null}
      {data.seen_again ? <span>{seenAgainText(data.seen_again, locale)}</span> : null}
      {matched ? (
        <span className="text-fg-2">
          {m.cases_matched_signal({ key: matched.key }, { locale })}
        </span>
      ) : null}
      <span className="tabular-nums @min-[52em]/listing-row:hidden">
        {updatedText(data.updated_at, locale)}
      </span>
    </ListingRow.Meta>
  );
}

function Failures({ data }: { data: CaseSummary }) {
  const locale = useLocale();
  const failures = failuresOf(data, locale);
  if (!failures) return null;
  const count = failures.status === "failed" ? data.counts.failures : data.counts.stalls;
  return (
    <span
      className="inline-flex items-center gap-1 text-xs text-muted-foreground tabular-nums"
      title={failures.text}
    >
      <OutcomeMark className="size-3" status={failures.status} />
      {number(count, locale)}
    </span>
  );
}

export function CaseRow({
  data,
  position,
  total,
  tabStop,
}: {
  data: CaseSummary;
  position: number;
  total: number;
  tabStop: boolean;
}) {
  const locale = useLocale();
  const time = elapsed(data, locale);
  const worked = hasWork(data);
  return (
    <ListingRow
      aria-posinset={position + 1}
      aria-setsize={total}
      className="relative grid-cols-[1.25rem_minmax(0,1fr)_auto] items-start px-3 text-small-body last:border-b"
      role="listitem"
    >
      <span
        className="grid h-[1.55em] place-items-center @min-[52em]/listing-row:self-center"
        aria-hidden="true"
      >
        <CaseStateMark state={data.state} />
      </span>
      <ListingRow.Main>
        <a
          aria-label={rowName(data, locale)}
          className="block min-w-0 outline-none after:absolute after:inset-0 after:rounded-sm focus-visible:after:shadow-focus-inset"
          data-row={position}
          href={protoHref("case-tracking-02-case", screenOf(data.id))}
          tabIndex={tabStop ? 0 : -1}
        >
          <ListingRow.Title className="block font-medium wrap-anywhere whitespace-normal @min-[52em]/listing-row:truncate">
            {titleOf(data, locale)}
          </ListingRow.Title>
        </a>
        <Facts data={data} />
      </ListingRow.Main>
      <span className="flex h-[1.55em] items-center gap-4 @min-[52em]/listing-row:self-center">
        <Failures data={data} />
        <span
          className={
            data.needs_operator
              ? "hidden w-[17em] truncate text-small-body font-medium text-attn @min-[52em]/listing-row:block"
              : "hidden w-[17em] truncate text-small-body text-fg-2 @min-[52em]/listing-row:block"
          }
        >
          {stateText(data, locale)}
        </span>
        <span className="hidden w-[11em] text-right whitespace-nowrap text-small-body text-muted-foreground tabular-nums @min-[59em]/listing-row:block">
          {worked ? `${time.value} ${time.label}` : null}
        </span>
        <time
          className="hidden w-[7em] text-right whitespace-nowrap text-xs text-subtle tabular-nums @min-[52em]/listing-row:block"
          dateTime={data.updated_at}
        >
          {updatedText(data.updated_at, locale)}
        </time>
      </span>
    </ListingRow>
  );
}
