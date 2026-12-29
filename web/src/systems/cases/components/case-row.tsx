/** One case in one row. A narrow window moves everything but the title and the state below them. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";

import { ListingRow } from "@compozy/ui";

import { ProfileOwnerTag, type ProfileOwner } from "@/systems/profiles";

import { list, number, plural, whenText } from "../lib/format";
import {
  agentRefText,
  caseDuration,
  caseStateText,
  caseTitle,
  isUntouched,
  outcomeCount,
  seenAgainText,
} from "../lib/labels";
import { caseAgentScope } from "../lib/selectors";
import { caseStateOf, type CaseSummary } from "../types";
import { CaseStateMark, OutcomeMark } from "./outcome-mark";
import { AgentFace } from "./step-face";
import { UntrustedText } from "./untrusted-text";

function elapsed(data: CaseSummary, now: number, locale: Locale) {
  const label = data.closed_at
    ? m.cases_row_total({}, { locale })
    : m.cases_row_elapsed({}, { locale });
  return `${caseDuration(data, now, locale)} ${label}`;
}

function failuresOf({ counts }: CaseSummary, locale: Locale) {
  if (counts.failures > 0) {
    return {
      status: "failed",
      count: counts.failures,
      text: outcomeCount("failed", counts.failures, locale),
    } as const;
  }
  if (counts.stalls === 0) return null;
  return {
    status: "stalled",
    count: counts.stalls,
    text: outcomeCount("stalled", counts.stalls, locale),
  } as const;
}

function rowName(
  data: CaseSummary,
  owner: ProfileOwner | null,
  now: number,
  locale: Locale
): string {
  const failures = failuresOf(data, locale);
  return list(
    [
      m.cases_row_open({ title: caseTitle(data, locale) }, { locale }),
      ...(owner ? [owner.name] : []),
      caseStateText(data, locale),
      ...(failures ? [failures.text] : []),
      ...(data.last_agent ? [agentRefText(data.last_agent, locale)] : []),
      ...(isUntouched(data) ? [] : [elapsed(data, now, locale)]),
    ],
    locale
  );
}

function Facts({
  data,
  owner,
  now,
}: {
  data: CaseSummary;
  owner: ProfileOwner | null;
  now: number;
}) {
  const locale = useLocale();
  const { last_agent: agent, matched_signal: matched, origin } = data;
  const signals = data.signals_total ?? 1;
  return (
    <ListingRow.Meta className="text-xs text-muted-foreground">
      <span className="font-medium text-fg-2 @min-[52em]/listing-row:hidden">
        {caseStateText(data, locale)}
      </span>
      {owner ? <ProfileOwnerTag owner={owner} /> : null}
      {origin.accessible ? (
        <>
          <UntrustedText>{origin.label}</UntrustedText>
          <span className="tabular-nums">
            {signals > 1 ? (
              plural(signals, m.cases_signals_one, m.cases_signals_other, locale)
            ) : (
              <UntrustedText>{data.case_key}</UntrustedText>
            )}
          </span>
        </>
      ) : null}
      {agent ? (
        <span className="inline-flex items-center gap-1.5">
          <AgentFace
            label={agentRefText(agent, locale)}
            name={agent.agent_name}
            scope={caseAgentScope(data)}
            size={14}
          />
          {agentRefText(agent, locale)}
        </span>
      ) : null}
      {data.seen_again ? <span>{seenAgainText(data.seen_again, locale)}</span> : null}
      {matched ? (
        <span className="text-fg-2">
          {m.cases_matched_signal({ key: matched.key }, { locale })}
        </span>
      ) : null}
      <span className="tabular-nums @min-[52em]/listing-row:hidden">
        {whenText(data.updated_at, now, locale)}
      </span>
    </ListingRow.Meta>
  );
}

function Failures({ data }: { data: CaseSummary }) {
  const locale = useLocale();
  const failures = failuresOf(data, locale);
  if (!failures) return null;
  return (
    <span
      className="inline-flex items-center gap-1 text-xs text-muted-foreground tabular-nums"
      title={failures.text}
    >
      <OutcomeMark className="size-3" status={failures.status} />
      {number(failures.count, locale)}
    </span>
  );
}

export function CaseRow({
  data,
  owner,
  position,
  total,
  tabStop,
  now,
}: {
  data: CaseSummary;
  /** Named only while the list shows every profile. */
  owner: ProfileOwner | null;
  position: number;
  total: number;
  tabStop: boolean;
  now: number;
}) {
  const locale = useLocale();
  const untouched = isUntouched(data);
  return (
    <ListingRow
      aria-posinset={position + 1}
      aria-setsize={total}
      className="relative grid-cols-[1.25rem_minmax(0,1fr)_auto] items-start px-3 text-small-body last:border-b"
      data-case={data.id}
      role="listitem"
    >
      <span
        aria-hidden="true"
        className="grid h-[1.55em] place-items-center @min-[52em]/listing-row:self-center"
      >
        <CaseStateMark state={caseStateOf(data.state)} />
      </span>
      <ListingRow.Main>
        <Link
          aria-label={rowName(data, owner, now, locale)}
          className="block min-w-0 outline-none after:absolute after:inset-0 after:rounded-sm focus-visible:after:shadow-focus-inset"
          data-row={position}
          params={{ id: data.id }}
          tabIndex={tabStop ? 0 : -1}
          to="/cases/$id"
        >
          <ListingRow.Title className="block font-medium wrap-anywhere whitespace-normal @min-[52em]/listing-row:truncate">
            {data.origin.accessible ? (
              <UntrustedText>{data.title}</UntrustedText>
            ) : (
              m.cases_origin_denied({}, { locale })
            )}
          </ListingRow.Title>
        </Link>
        <Facts data={data} now={now} owner={owner} />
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
          {caseStateText(data, locale)}
        </span>
        <span className="hidden w-[11em] text-right whitespace-nowrap text-small-body text-muted-foreground tabular-nums @min-[59em]/listing-row:block">
          {untouched ? null : elapsed(data, now, locale)}
        </span>
        <time
          className="hidden w-[7em] text-right whitespace-nowrap text-xs text-subtle tabular-nums @min-[52em]/listing-row:block"
          dateTime={data.updated_at}
        >
          {whenText(data.updated_at, now, locale)}
        </time>
      </span>
    </ListingRow>
  );
}
