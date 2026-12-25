import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Fragment } from "react";
import { KeyRound, TimerOff, TriangleAlert, Unplug } from "@compozy/ui/icons";
import type { LucideIcon } from "@compozy/ui/icons";

import {
  formatAbsoluteTime,
  formatRelativeTime,
  StatusDot,
  Time,
  Timeline,
  TimelineEvent,
  useRelativeTick,
  type PillTone,
} from "@compozy/ui";

import type { LoopQuarantineChainRow, LoopQuarantineEntry } from "../../lib/loop-quarantine-entry";
import { quarantineChainRows } from "../../lib/loop-quarantine-entry";

const DISPOSITION_TONE: Record<string, PillTone> = {
  retried: "warning",
  routed: "info",
  absorbed: "neutral",
  escalated: "warning",
  quarantined: "warning",
  canceled: "neutral",
};

const FAILURE_ICONS: Record<string, LucideIcon> = {
  transport: Unplug,
  attempt_timeout: TimerOff,
  payload_declared: KeyRound,
};

function attemptSpan(row: LoopQuarantineChainRow, locale: Locale): string | null {
  if (!row.startedAt && !row.endedAt) return null;
  const start = row.startedAt ? formatAbsoluteTime(row.startedAt, locale) : null;
  const end = row.endedAt ? formatAbsoluteTime(row.endedAt, locale) : null;
  if (start && end) return `${start} → ${end}`;
  return start ?? end;
}

function EpisodeBoundary({ row }: { row: LoopQuarantineChainRow }) {
  const locale = useLocale();

  const openedBy = row.openedBy;
  if (!openedBy) return null;
  const who = openedBy.actorId || openedBy.actorKind || m.loops_you({}, { locale });
  return (
    <li
      className="relative flex items-center gap-2 py-1.5 pl-6"
      data-testid={`loop-quarantine-episode-${row.episodeIndex}`}
    >
      <StatusDot
        className="absolute top-1/2 left-2 -translate-x-1/2 -translate-y-1/2"
        size="sm"
        tone="faint"
      />
      <span className="min-w-0 text-form-hint text-faint">
        {m.loops_retried_by_who({ who }, { locale })}
        {openedBy.requestedAt ? (
          <>
            {" "}
            <Time iso={openedBy.requestedAt} />
          </>
        ) : null}
        {openedBy.reason ? ` · ${openedBy.reason}` : ""}
      </span>
    </li>
  );
}

interface LoopQuarantineChainProps {
  entry: LoopQuarantineEntry;
}

/** Classified attempt chain on the canonical timeline spine. */
export function LoopQuarantineChain({ entry }: LoopQuarantineChainProps) {
  const locale = useLocale();

  const rows = quarantineChainRows(entry);
  const now = useRelativeTick(rows.at(-1)?.endedAt ?? "");
  return (
    <Timeline
      ariaLabel={m.loops_classified_failure_chain({}, { locale })}
      data-testid="loop-quarantine-chain-list"
    >
      {rows.map(row => {
        const span = attemptSpan(row, locale);
        const trail = [row.failureClass, row.disposition].filter(Boolean).join(" → ");
        return (
          <Fragment key={row.key}>
            {row.openedBy ? <EpisodeBoundary row={row} /> : null}
            <TimelineEvent
              data-testid={`loop-quarantine-attempt-${row.key}`}
              description={row.hint}
              icon={FAILURE_ICONS[row.failureClass ?? ""] ?? TriangleAlert}
              meta={
                <span className="font-mono text-pill-group-badge">
                  {[trail || null, span].filter(Boolean).join(" · ")}
                </span>
              }
              time={m.loops_attempt_attempt_value(
                {
                  attempt: row.attempt,
                  value: row.endedAt ? ` · ${formatRelativeTime(row.endedAt, now, locale)}` : "",
                },
                { locale }
              )}
              title={row.cause || row.failureCode || m.loops_an_attempt_failed({}, { locale })}
              tone={DISPOSITION_TONE[row.disposition ?? ""] ?? "neutral"}
            />
          </Fragment>
        );
      })}
    </Timeline>
  );
}
