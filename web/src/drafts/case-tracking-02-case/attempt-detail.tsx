/** What one session was asked, what came back, and how CompozyOS knows it belongs to the case. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpRight } from "@compozy/ui/icons";

import { Button, cn, MetadataList, MonoId, toast } from "@compozy/ui";

import { number, plural } from "../case-tracking-shared/format";
import {
  attemptTime,
  evidenceText,
  gapHelp,
  gapLabel,
  linkText,
  questionText,
  relationLabel,
  ruleLabel,
  stepLabel,
} from "../case-tracking-shared/labels";
import { EvidenceLine, EvidenceTag } from "../case-tracking-shared/marks";
import type { Attempt, Case, Evidence, Gap, Link } from "../case-tracking-shared/model";
import {
  gapsFor,
  inboundLinks,
  isDeniedStep,
  signalsOf,
  stepOf,
} from "../case-tracking-shared/selectors";

function EvidenceRow({
  text,
  evidence,
  rule,
  field,
}: {
  text: string;
  evidence: Evidence;
  rule?: string;
  field?: string;
}) {
  const locale = useLocale();
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
      <EvidenceLine evidence={evidence} />
      <span className="min-w-0 wrap-anywhere text-fg-2">{text}</span>
      <span className="text-muted-foreground">{evidenceText(evidence, locale).label}</span>
      {rule ? (
        <span className="min-w-0 wrap-anywhere text-muted-foreground">
          {ruleLabel(rule, locale)}
        </span>
      ) : null}
      {field ? <MonoId className="min-w-0 max-w-full" value={field} /> : null}
    </li>
  );
}

function LinkRow({ data, link }: { data: Case; link: Link }) {
  const locale = useLocale();
  const from = stepOf(data, link.from);
  const to = stepOf(data, link.to);
  const caller = link.sender?.title ?? (from ? stepLabel(data, from, locale) : link.from);
  return (
    <EvidenceRow
      evidence={link.evidence}
      field={link.source_field}
      rule={link.rule}
      text={linkText(
        link.kind,
        caller,
        to && isDeniedStep(to) ? null : to ? stepLabel(data, to, locale) : "",
        locale
      )}
    />
  );
}

export function OpenSessionButton({ attempt }: { attempt: Attempt }) {
  const locale = useLocale();
  const { session } = attempt;
  // Absent, not disabled: a deleted or denied session has nothing to open.
  if (!session?.accessible) return null;
  return (
    <Button
      onClick={() =>
        toast.message(m.cases_opens_session({ title: session.title ?? "" }, { locale }))
      }
      size="sm"
      type="button"
      variant="secondary"
    >
      {m.cases_open_session({}, { locale })}
      <ArrowUpRight aria-hidden="true" />
    </Button>
  );
}

export function GapNotes({ data, attempt }: { data: Case; attempt: Attempt }) {
  const locale = useLocale();
  const step = stepOf(data, attempt.id);
  const agent = step ? stepLabel(data, step, locale) : "";
  return gapsFor(data, attempt.id).map((gap: Gap) => {
    const help = gapHelp(gap.kind, locale);
    return (
      <p
        className="m-0 flex flex-col gap-0.5 border-l-2 border-dotted border-line-focus pl-3 text-small-body"
        key={gap.id}
      >
        <span className="text-fg">{gapLabel(gap, agent, locale)}</span>
        {help ? <span className="text-muted-foreground">{help}</span> : null}
      </p>
    );
  });
}

export function AttemptDetail({
  data,
  attempt,
  owner,
  brief = false,
  className,
}: {
  data: Case;
  attempt: Attempt;
  /** `data-nav` of the item that opened this detail, so `Esc` can return to it. */
  owner: string;
  /** The place around it already shows the request, the reply and the missing records. */
  brief?: boolean;
  className?: string;
}) {
  const locale = useLocale();
  const links = inboundLinks(data, attempt.id);
  const signals = signalsOf(data, attempt);
  const { relation } = attempt;
  const question = questionText(attempt, locale);
  const time = attemptTime(attempt, locale);
  const shared = attempt.shared_with_case_ids?.length;
  return (
    <div
      className={cn("flex min-w-0 flex-col gap-4 text-small-body", className)}
      data-nav-owner={owner}
    >
      {brief ? null : <GapNotes attempt={attempt} data={data} />}
      <MetadataList className="gap-y-2.5">
        {signals.length > 0 ? (
          <MetadataList.Row label={m.cases_signal({}, { locale })}>
            <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
              {signals.map(signal => signal.title).join(", ")}
              <EvidenceTag evidence={attempt.signal_evidence ?? "unknown"} />
            </span>
          </MetadataList.Row>
        ) : null}
        {attempt.asked && !brief ? (
          <MetadataList.Row label={m.cases_asked({}, { locale })}>{attempt.asked}</MetadataList.Row>
        ) : null}
        {attempt.returned && !brief ? (
          <MetadataList.Row label={m.cases_replied({}, { locale })}>
            {attempt.returned}
          </MetadataList.Row>
        ) : null}
        {question && !brief ? (
          <MetadataList.Row label={m.cases_asks_you({}, { locale })}>{question}</MetadataList.Row>
        ) : null}
        {attempt.stated?.note ? (
          <MetadataList.Row label={m.cases_refused_because({}, { locale })}>
            {attempt.stated.note}
          </MetadataList.Row>
        ) : null}
        {attempt.error ? (
          <MetadataList.Row label={m.cases_failed_because({}, { locale })}>
            {attempt.error.detail}
          </MetadataList.Row>
        ) : null}
        {time ? (
          <MetadataList.Row label={m.cases_time({}, { locale })}>
            <span className="tabular-nums">{time}</span>
          </MetadataList.Row>
        ) : null}
      </MetadataList>
      {links.length > 0 || relation ? (
        <ul
          aria-label={m.cases_joined({}, { locale })}
          className="m-0 flex list-none flex-col gap-1.5 p-0 text-xs"
        >
          {links.map(link => (
            <LinkRow data={data} key={link.id} link={link} />
          ))}
          {relation ? (
            <EvidenceRow
              evidence={relation.evidence}
              rule={relation.rule}
              text={relationLabel(relation.kind, locale)}
            />
          ) : null}
        </ul>
      ) : null}
      {shared ? (
        <p className="m-0 text-muted-foreground">
          {m.cases_shared_by({ count: number(shared + 1, locale) }, { locale })}
        </p>
      ) : null}
      {attempt.native_subagents ? (
        <p className="m-0 text-muted-foreground">
          {plural(
            attempt.native_subagents,
            m.cases_native_subagents_one,
            m.cases_native_subagents_other,
            locale
          )}
        </p>
      ) : null}
      {attempt.session?.accessible ? (
        <div>
          <OpenSessionButton attempt={attempt} />
        </div>
      ) : null}
    </div>
  );
}
