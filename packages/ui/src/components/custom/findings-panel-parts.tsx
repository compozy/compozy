"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { KeyboardEvent } from "react";

import { Check, ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { Disclosure } from "./disclosure";
import {
  agreementLabel,
  type FindingDisposition,
  type FindingRecord,
  type FindingsActor,
  type FindingSeverity,
} from "./findings-panel-model";
import { MonoId } from "./mono-id";
import { StateGlyph } from "./state-glyph";

const DISPOSITION_LABEL = {
  open: m.ui_controls_open,
  sent_back: m.ui_controls_sent_back_for_a_fix,
  fixed: m.ui_controls_fixed,
  verified: m.ui_controls_verified,
} satisfies Record<FindingDisposition, () => string>;

const SEVERITY_LABEL = {
  blocker: m.ui_controls_must_fix,
  nit: m.ui_controls_suggestion,
  deferred: m.ui_controls_later,
} satisfies Record<FindingSeverity, () => string>;

/**
 * Reviewer consensus card ported from AffectUI `agent-consensus-clean.tsx`:
 * calm >= 44 px row, plain progress count, and zero cryptic shorthand badges.
 */
export function FindingActorRow({
  actor,
  blockerCount,
  selected,
  dimmed,
  onToggle,
}: {
  actor: FindingsActor;
  blockerCount: number;
  selected: boolean;
  dimmed: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  const pct = actor.total > 0 ? Math.min(100, Math.round((actor.done / actor.total) * 100)) : 0;
  const stepText =
    actor.status === "done"
      ? m.ui_controls_checks_complete({}, { locale })
      : actor.status === "failed"
        ? m.ui_controls_stopped({}, { locale })
        : (actor.step ?? m.ui_controls_checking_changes({}, { locale }));

  return (
    <button
      aria-pressed={selected}
      className={cn(
        "flex min-h-12 w-full items-center gap-3 rounded-lg border px-3.5 py-2.5 text-left outline-none",
        "transition-colors duration-fast focus-visible:shadow-focus-ring",
        selected
          ? "border-line-strong bg-selected"
          : "border-line-soft bg-canvas hover:bg-surface-2",
        dimmed && "opacity-55"
      )}
      data-actor-id={actor.id}
      data-slot="findings-actor-row"
      onClick={onToggle}
      type="button"
    >
      {actor.avatar ? <span className="shrink-0">{actor.avatar}</span> : null}

      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flex items-center gap-2">
          <span className="truncate text-small-body font-medium text-fg-strong">{actor.name}</span>
          {actor.status === "running" ? <StateGlyph size="sm" state="running" /> : null}
        </span>
        <span className="truncate text-xs text-muted-foreground">{stepText}</span>
      </span>

      <span className="hidden h-1.5 w-14 shrink-0 overflow-hidden rounded-pill bg-surface-2 @min-[24rem]/findings:block">
        <span
          className="block h-full origin-left rounded-pill bg-fg-2 transition-transform duration-base ease-out motion-reduce:transition-none"
          style={{ transform: `scaleX(${pct / 100})` }}
        />
      </span>

      <span className="flex shrink-0 flex-col items-end gap-0.5 text-xs tabular-nums">
        <span className="font-medium text-fg-2">
          {actor.done.toLocaleString(locale)} {m.ui_controls_of({}, { locale })}{" "}
          {actor.total.toLocaleString(locale)}
        </span>
        {blockerCount > 0 ? (
          <span className="text-subtle">
            {blockerCount === 1
              ? m.ui_controls_one_must_fix({}, { locale })
              : m.ui_controls_must_fix_count(
                  { count: blockerCount.toLocaleString(locale) },
                  { locale }
                )}
          </span>
        ) : null}
      </span>
    </button>
  );
}

function FindingRowGlyph({
  showRedGlyph,
  isSettled,
}: {
  showRedGlyph: boolean;
  isSettled: boolean;
}) {
  if (showRedGlyph) return <StateGlyph size="sm" state="failed" still />;
  if (isSettled) return <Check aria-hidden="true" className="size-3.5 text-subtle" />;
  return <span aria-hidden="true" className="block size-1.5 rounded-pill bg-indicator" />;
}

function FindingTechnicalDetails({
  finding,
  technicalEvidence,
}: {
  finding: FindingRecord;
  technicalEvidence: string | undefined;
}) {
  const locale = useLocale();
  return (
    <Disclosure label={m.ui_controls_technical_details({}, { locale })} size="sm" variant="inline">
      <div className="flex flex-col gap-2.5 text-xs text-muted-foreground">
        {technicalEvidence ? (
          <p className="m-0 rounded-md border border-line bg-canvas px-3 py-2 font-mono leading-relaxed text-fg">
            {technicalEvidence}
          </p>
        ) : null}
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-subtle">
          {finding.location ? (
            <MonoId className="text-muted-foreground" preserveCase value={finding.location} />
          ) : null}
          {finding.reference ? (
            <span>
              {m.ui_controls_ref({}, { locale })}{" "}
              <MonoId className="text-fg-2" preserveCase value={finding.reference} />
            </span>
          ) : null}
          {finding.timeLabel ? <span className="ml-auto">{finding.timeLabel}</span> : null}
        </div>
      </div>
    </Disclosure>
  );
}

/** Expanded finding body: plain explanation, repair status, then collapsed technical facts. */
function FindingDetail({ finding, isSettled }: { finding: FindingRecord; isSettled: boolean }) {
  const plainExplanation = finding.summary ?? finding.evidence;
  const technicalEvidence = finding.summary ? finding.evidence : undefined;
  const hasTechnical = Boolean(technicalEvidence || finding.location || finding.reference);

  return (
    <div
      className="mt-1.5 mb-1 flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4 text-meta"
      data-slot="findings-detail"
    >
      {plainExplanation ? (
        <p className="m-0 text-small-body leading-relaxed text-fg">{plainExplanation}</p>
      ) : null}

      {finding.repairStatus && !isSettled ? (
        <div className="flex items-center gap-2 text-xs text-fg-2">
          <StateGlyph size="sm" state="running" />
          <span>{finding.repairStatus}</span>
        </div>
      ) : null}

      {hasTechnical ? (
        <FindingTechnicalDetails finding={finding} technicalEvidence={technicalEvidence} />
      ) : null}
    </div>
  );
}

/**
 * Calm read-only finding row (>= 44 px): plain title and one quiet meta line on the surface.
 * Expanding shows: 1) plain explanation, 2) the repair status when present, and
 * 3) collapsed `Technical details` holding evidence, the location and the reference.
 */
export function FindingItemRow({
  finding,
  actorName,
  agreedCount,
  showRedGlyph,
  expanded,
  tabIndex,
  buttonRef,
  onToggle,
  onKeyDown,
}: {
  finding: FindingRecord;
  actorName: string;
  agreedCount: number;
  showRedGlyph: boolean;
  expanded: boolean;
  tabIndex: 0 | -1;
  buttonRef: (el: HTMLButtonElement | null) => void;
  onToggle: () => void;
  onKeyDown: (event: KeyboardEvent<HTMLButtonElement>) => void;
}) {
  const locale = useLocale();
  const isSettled = finding.disposition === "verified" || finding.disposition === "fixed";

  return (
    <li className="flex flex-col" data-finding-id={finding.id}>
      <button
        aria-expanded={expanded}
        className={cn(
          "flex min-h-12 w-full items-start gap-3 rounded-lg border px-3.5 py-2.5 text-left outline-none",
          "transition-colors duration-fast focus-visible:shadow-focus-ring",
          expanded
            ? "border-line-strong bg-selected"
            : "border-line-soft bg-canvas hover:bg-surface-2"
        )}
        data-slot="findings-row"
        onClick={onToggle}
        onKeyDown={onKeyDown}
        ref={buttonRef}
        tabIndex={tabIndex}
        type="button"
      >
        <span className="mt-0.5 grid size-3.5 shrink-0 place-items-center">
          <FindingRowGlyph isSettled={isSettled} showRedGlyph={showRedGlyph} />
        </span>

        <span className="flex min-w-0 flex-1 flex-col gap-1">
          <span className="flex min-w-0 items-start justify-between gap-2">
            <span
              className={cn(
                "min-w-0 flex-1 text-small-body leading-snug font-medium",
                isSettled ? "text-muted-foreground" : "text-fg-strong"
              )}
            >
              {finding.title}
            </span>
            {agreedCount > 1 ? (
              <span className="shrink-0 whitespace-nowrap rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                {agreementLabel(agreedCount, locale)}
              </span>
            ) : null}
          </span>
          <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-subtle">
            <span>{SEVERITY_LABEL[finding.severity]({}, { locale })}</span>
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
            <span>{DISPOSITION_LABEL[finding.disposition]({}, { locale })}</span>
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
            <span>{actorName}</span>
          </span>
        </span>

        <ChevronRight
          aria-hidden="true"
          className={cn(
            "mt-0.5 size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
            expanded && "rotate-90"
          )}
        />
      </button>

      {expanded ? <FindingDetail finding={finding} isSettled={isSettled} /> : null}
    </li>
  );
}
