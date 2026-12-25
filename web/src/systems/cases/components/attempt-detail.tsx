/** What one session was asked, what came back, and how CompozyOS knows it belongs to the case. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ArrowUpRight } from "@compozy/ui/icons";

import { buttonVariants, cn, MetadataList, MonoId } from "@compozy/ui";

import { number, plural } from "../lib/format";
import { GapNotes } from "../lib/gap-notes";
import {
  attemptTime,
  evidenceText,
  linkText,
  questionText,
  relationLabel,
  ruleLabel,
  stepLabel,
} from "../lib/labels";
import { inboundLinks, isDeniedStep, signalsOf, stepOf } from "../lib/selectors";
import {
  evidenceOf,
  relationKindOf,
  type Attempt,
  type Case,
  type CaseLink,
  type Evidence,
} from "../types";
import { EvidenceLine, EvidenceTag } from "./evidence";
import { AskedText, ReplyText } from "./exchange-text";
import { UntrustedText } from "./untrusted-text";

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
      <UntrustedText className="min-w-0 text-fg-2">{text}</UntrustedText>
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

function LinkRow({ data, link }: { data: Case; link: CaseLink }) {
  const locale = useLocale();
  const from = stepOf(data, link.from);
  const to = stepOf(data, link.to);
  const caller = from ? stepLabel(data, from, locale) : link.from;
  return (
    <EvidenceRow
      evidence={evidenceOf(link.evidence)}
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

/** Absent, not disabled: a deleted or denied session has nothing to open. It opens in its own window. */
export function OpenSessionLink({
  attempt,
  label,
  primary = false,
}: {
  attempt: Attempt;
  /** Accessible name that says which session, when several actions sit together. */
  label?: string;
  primary?: boolean;
}) {
  const locale = useLocale();
  const id = attempt.session?.accessible ? attempt.session.session_id : undefined;
  if (!id) return null;
  return (
    <Link
      aria-label={label}
      className={buttonVariants({ size: "sm", variant: primary ? "default" : "secondary" })}
      params={{ id }}
      to="/session/$id"
    >
      {m.cases_open_session({}, { locale })}
      <ArrowUpRight aria-hidden="true" />
    </Link>
  );
}

function Text({ children }: { children: string }) {
  return <UntrustedText className="whitespace-pre-wrap">{children}</UntrustedText>;
}

/** Who sent the request. The row above on the path is often not the caller. */
function AskedBy({ data, attempt }: { data: Case; attempt: Attempt }) {
  const locale = useLocale();
  const link = inboundLinks(data, attempt.id).find(
    item => item.kind === "delegated" || item.kind === "prompted"
  );
  if (!link) return null;
  const { sender } = link;
  const step = sender ? null : stepOf(data, link.from);
  const name = sender
    ? sender.session?.title || sender.title || sender.session?.agent_name
    : step && !isDeniedStep(step)
      ? stepLabel(data, step, locale)
      : undefined;
  if (!name) return null;
  return (
    <MetadataList.Row label={m.cases_asked_by({}, { locale })}>
      <UntrustedText>{name}</UntrustedText>
    </MetadataList.Row>
  );
}

/** The request and the answer, in the words of the records. A denied session has none to show. */
function AttemptWords({ data, attempt }: { data: Case; attempt: Attempt }) {
  const locale = useLocale();
  const question = questionText(attempt, locale);
  if (attempt.session?.accessible === false) return null;
  return (
    <>
      <MetadataList.Row label={m.cases_asked({}, { locale })}>
        <AskedText attempt={attempt} data={data} />
      </MetadataList.Row>
      <MetadataList.Row label={m.cases_replied({}, { locale })}>
        <ReplyText attempt={attempt} data={data} />
      </MetadataList.Row>
      {question ? (
        <MetadataList.Row label={m.cases_asks_you({}, { locale })}>
          <Text>{question}</Text>
        </MetadataList.Row>
      ) : null}
    </>
  );
}

/** Who asked, asked, replied and the error, in that order (`_uiux.md` S5). */
function AttemptFacts({ data, attempt, brief }: { data: Case; attempt: Attempt; brief: boolean }) {
  const locale = useLocale();
  const signals = signalsOf(data, attempt);
  return (
    <MetadataList className="gap-y-2.5 empty:hidden">
      {brief ? null : <AskedBy attempt={attempt} data={data} />}
      {signals.length > 0 ? (
        <MetadataList.Row label={m.cases_signal({}, { locale })}>
          <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
            <UntrustedText>{signals.map(signal => signal.title).join(", ")}</UntrustedText>
            <EvidenceTag evidence={evidenceOf(attempt.signal_evidence)} />
          </span>
        </MetadataList.Row>
      ) : null}
      {brief ? null : <AttemptWords attempt={attempt} data={data} />}
      {attempt.stated?.note ? (
        <MetadataList.Row label={m.cases_refused_because({}, { locale })}>
          <Text>{attempt.stated.note}</Text>
        </MetadataList.Row>
      ) : null}
      {attempt.error ? (
        <MetadataList.Row label={m.cases_failed_because({}, { locale })}>
          <span className="flex flex-col gap-0.5">
            {attempt.error.code ? <MonoId value={attempt.error.code} /> : null}
            <Text>{attempt.error.detail}</Text>
          </span>
        </MetadataList.Row>
      ) : null}
    </MetadataList>
  );
}

function AttemptTimes({ attempt }: { attempt: Attempt }) {
  const locale = useLocale();
  const time = attemptTime(attempt, locale);
  if (!time) return null;
  return (
    <MetadataList>
      <MetadataList.Row label={m.cases_time({}, { locale })}>
        <span className="tabular-nums">{time}</span>
      </MetadataList.Row>
    </MetadataList>
  );
}

/** How the attempt is joined to the case, one line for each record. */
function AttemptJoins({ data, attempt }: { data: Case; attempt: Attempt }) {
  const locale = useLocale();
  const links = inboundLinks(data, attempt.id);
  const relation = attempt.relation;
  const relationKind = relationKindOf(relation?.kind);
  if (links.length === 0 && !(relation && relationKind)) return null;
  return (
    <ul
      aria-label={m.cases_joined({}, { locale })}
      className="m-0 flex list-none flex-col gap-1.5 p-0 text-xs"
    >
      {links.map(link => (
        <LinkRow data={data} key={link.id} link={link} />
      ))}
      {relation && relationKind ? (
        <EvidenceRow
          evidence={evidenceOf(relation.evidence)}
          rule={relation.rule}
          text={relationLabel(relationKind, locale)}
        />
      ) : null}
    </ul>
  );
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
  const shared = attempt.shared_with_case_ids?.length;
  return (
    <div
      className={cn("flex min-w-0 flex-col gap-4 text-small-body", className)}
      data-nav-owner={owner}
    >
      {brief ? null : <GapNotes attempt={attempt} data={data} />}
      <AttemptFacts attempt={attempt} brief={brief} data={data} />
      {attempt.truncated ? (
        <p className="m-0 text-muted-foreground">{m.cases_text_cut({}, { locale })}</p>
      ) : null}
      <AttemptJoins attempt={attempt} data={data} />
      <AttemptTimes attempt={attempt} />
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
      <div className="empty:hidden">
        <OpenSessionLink attempt={attempt} />
      </div>
    </div>
  );
}
