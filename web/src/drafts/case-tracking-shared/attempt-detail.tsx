/** What one session was asked, what came back, and how CompozyOS knows it belongs to the case. */
import { ArrowUpRight } from "@compozy/ui/icons";

import { Button, cn, MetadataList, MonoId, toast } from "@compozy/ui";

import { attemptDuration, clock, EVIDENCE, linkText, RULE_LABEL } from "./labels";
import { EvidenceLine, EvidenceTag } from "./marks";
import type { Attempt, Case, Link } from "./model";
import { findRow, gapFor, inboundLinks, signalsOf } from "./selectors";

function linkSource(data: Case, link: Link): string {
  const row = findRow(data, link.from);
  return row?.step.label ?? data.steps.find(step => step.id === link.from)?.label ?? "Unknown";
}

function LinkLine({ data, link }: { data: Case; link: Link }) {
  const target = findRow(data, link.to)?.step.label ?? "";
  const reason = link.rule ? (RULE_LABEL[link.rule] ?? link.rule) : null;
  return (
    <li className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
      <EvidenceLine evidence={link.evidence} />
      <span className="text-fg-2">{linkText(link.kind, linkSource(data, link), target)}</span>
      <span className="text-muted-foreground">
        {EVIDENCE[link.evidence].label}
        {reason ? `: ${reason}` : null}
      </span>
      {link.source_field ? <MonoId value={link.source_field} /> : null}
    </li>
  );
}

export function OpenSessionButton({ attempt }: { attempt: Attempt }) {
  const { session } = attempt;
  if (!session) return null;
  return (
    <Button
      disabled={!session.accessible}
      onClick={() => toast(`Opens the session "${session.title}"`)}
      size="sm"
      type="button"
      variant="secondary"
    >
      Open session
      <ArrowUpRight aria-hidden="true" />
    </Button>
  );
}

export function AttemptDetail({
  data,
  attempt,
  className,
}: {
  data: Case;
  attempt: Attempt;
  className?: string;
}) {
  const links = inboundLinks(data, attempt.id);
  const gap = gapFor(data, attempt.id);
  const signals = signalsOf(data, attempt);
  const length = attemptDuration(attempt);
  return (
    <div className={cn("flex min-w-0 flex-col gap-4 text-small-body", className)}>
      {gap ? (
        <p className="m-0 border-l-2 border-dotted border-line-focus pl-3 text-fg-2">
          {gap.detail}
        </p>
      ) : null}
      <MetadataList className="gap-y-2.5">
        {signals.length > 0 ? (
          <MetadataList.Row label="Signal">
            <span className="flex flex-wrap items-center gap-x-3 gap-y-1">
              {signals.map(signal => signal.title).join(", ")}
              <EvidenceTag evidence={attempt.signal_evidence ?? "unknown"} />
            </span>
          </MetadataList.Row>
        ) : null}
        {attempt.asked ? <MetadataList.Row label="Asked">{attempt.asked}</MetadataList.Row> : null}
        {attempt.returned ? (
          <MetadataList.Row label={attempt.status === "waiting" ? "Asks you" : "Replied"}>
            {attempt.returned}
          </MetadataList.Row>
        ) : null}
        {attempt.error ? (
          <MetadataList.Row label="Failed because">{attempt.error.detail}</MetadataList.Row>
        ) : null}
        {attempt.started_at ? (
          <MetadataList.Row label="Time">
            <span className="tabular-nums">
              {clock(attempt.started_at)}
              {attempt.ended_at ? ` to ${clock(attempt.ended_at)}` : ", no end recorded"}
              {length ? `, ${length}` : null}
            </span>
          </MetadataList.Row>
        ) : null}
      </MetadataList>
      {links.length > 0 ? (
        <ul
          aria-label="How this session joined the case"
          className="m-0 flex list-none flex-col gap-1.5 p-0 text-xs"
        >
          {links.map(link => (
            <LinkLine data={data} key={link.id} link={link} />
          ))}
        </ul>
      ) : null}
      {attempt.session ? (
        <div>
          <OpenSessionButton attempt={attempt} />
        </div>
      ) : null}
    </div>
  );
}
