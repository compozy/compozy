import * as m from "@compozy/i18n/messages/session_background";
import { useLocale } from "@compozy/i18n/react";
/**
 * S11: what an agent leaves in its conversation while you're away. Nothing here starts a turn.
 * Two weights: a proposal taps you on the shoulder and asks; a notice says what happened and what
 * you can do. Neither looks like a log.
 */
import { ArrowRight, Check, Clock3, RotateCcw, X } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  AgentAvatar,
  Button,
  ChoiceKey,
  ChoiceList,
  ChoiceRow,
  CodeBlock,
  Dock,
  Pill,
  Receipt,
  cn,
  type AgentAvatarState,
} from "@compozy/ui";

import { formatSnoozedUntilLabel } from "@/systems/agent/lib/proposal-snooze";
import { profileSpriteUrl } from "@/systems/profiles/lib/profile-identity";

import { useVisibleProposal } from "../../../hooks/use-visible-proposal";
import type { ActiveProposalDisposition } from "../../../lib/session-report";
import type { ReportAgent } from "../../../lib/session-report-identity";
import { ProposalSnoozeMenu } from "../proposal-snooze-menu";

export interface ProposalChoice {
  proposalIndex?: number;
  impression?: { id: string; record: () => void };
  fact?: string;
  actionText?: string;
  title: string;
  body: string;
  /** Ran without a pick: the declared action it ran as. Such a choice offers no Pick. */
  autoAccepted?: { action: string };
  /** Why it still waits, such as the daily auto-accept limit. */
  note?: string;
  /** Settled operator disposition on pick-tracked proposals (`dismissed` or active `snoozed`). */
  disposition?: ActiveProposalDisposition | null;
}

function Face({
  agent,
  state,
  size,
}: {
  agent: ReportAgent;
  state: AgentAvatarState;
  size: number;
}) {
  return (
    <AgentAvatar
      appearance={agent.appearance}
      className="mt-0.5"
      label={agent.label}
      provider={agent.provider}
      quietIdle
      size={size}
      spriteUrl={profileSpriteUrl}
      state={state}
    />
  );
}

function PendingChoice({ choice, children }: { choice: ProposalChoice; children: ReactNode }) {
  const visible = useVisibleProposal(
    choice.impression?.id ?? choice.title,
    choice.impression?.record
  );
  return (
    <div className="flex flex-col gap-1.5" ref={visible}>
      {children}
    </div>
  );
}

function ChoiceText({ choice }: { choice: ProposalChoice }) {
  return (
    <span className="flex min-w-0 flex-[1_1_10rem] flex-col gap-0.5 wrap-anywhere">
      <span className="text-item-title font-medium text-fg-strong">{choice.title}</span>
      {choice.fact && choice.fact !== choice.body ? (
        <span className="text-small-body text-muted-foreground">{choice.fact}</span>
      ) : null}
      <span className="text-small-body text-muted-foreground">{choice.body}</span>
      {choice.actionText && choice.actionText !== choice.title ? (
        <span className="text-small-body text-fg">{choice.actionText}</span>
      ) : null}
      {choice.note ? <span className="text-small-body text-warning">{choice.note}</span> : null}
    </span>
  );
}

/** A choice the agent already ran as a declared action: a record, not a button. */
function AutoAcceptedChoice({ choice, index }: { choice: ProposalChoice; index: number }) {
  const locale = useLocale();

  return (
    <div
      className="flex min-h-0 flex-wrap items-start gap-3 rounded-lg bg-card px-3.5 py-3 shadow-card"
      data-testid="auto-accepted-choice"
    >
      <ChoiceKey>{index + 1}</ChoiceKey>
      <ChoiceText choice={choice} />
      <span className="ms-auto flex min-w-0 max-w-full flex-col items-end gap-1 wrap-anywhere">
        <Pill size="sm" tone="success">
          {m.session_background_auto_accepted({}, { locale })}
        </Pill>
        <span className="text-meta text-subtle">{choice.autoAccepted?.action}</span>
      </span>
    </div>
  );
}

/** A choice snoozed until a future time: shows wake label and an Unsnooze button when live. */
function SnoozedChoice({
  choice,
  now,
  busy,
  onUnsnooze,
}: {
  choice: ProposalChoice;
  now?: Date;
  busy: boolean;
  onUnsnooze?: () => void;
}) {
  const locale = useLocale();

  const untilLabel =
    choice.disposition?.state === "snoozed"
      ? formatSnoozedUntilLabel(choice.disposition.snoozedUntil, now, locale)
      : "";
  return (
    <div
      className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-sunken px-3.5 py-2.5"
      data-testid="snoozed-choice"
    >
      <div className="flex min-w-0 items-center gap-2 text-small-body text-muted-foreground">
        <Clock3 aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <span className="min-w-0 wrap-anywhere">
          <span className="font-medium text-fg">{choice.title}</span>
          {untilLabel
            ? m.session_background_snoozed_until_until_label(
                { until_label: untilLabel },
                { locale }
              )
            : m.session_background_snoozed({}, { locale })}
        </span>
      </div>
      {onUnsnooze ? (
        <Button
          aria-label={m.session_background_unsnooze_title({ title: choice.title }, { locale })}
          disabled={busy}
          onClick={onUnsnooze}
          size="xs"
          type="button"
          variant="secondary"
        >
          <RotateCcw aria-hidden="true" className="size-3" />
          {m.session_background_unsnooze({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

/** The agent asks, in a sentence, and you answer with one click. */
export function ShoulderTap({
  agent,
  when,
  ask,
  choices,
  onChoose,
  onSnooze,
  onUnsnooze,
  onDismiss,
  chosen,
  picking,
  disposing,
  now,
  error,
  footnote,
  footer,
  source,
}: {
  agent: ReportAgent;
  when: string;
  ask: string;
  /** What prompted the ask, such as an event, read before any choice (S13). */
  source?: ReactNode;
  choices: readonly ProposalChoice[];
  /** Absent where nothing can be sent, such as a conversation that moved on. */
  onChoose?: (choice: ProposalChoice, index: number) => void;
  /** Present only on live, pick-tracked reports: snoozes proposal `index` until RFC3339 `until`. */
  onSnooze?: (index: number, until: string) => void;
  /** Present only on live, pick-tracked reports: clears an active snooze on proposal `index`. */
  onUnsnooze?: (index: number) => void;
  /** Present only on live, pick-tracked reports: dismisses proposal `index`. */
  onDismiss?: (index: number) => void;
  /** The title that was picked; the ask folds down to a record of it. */
  chosen?: string;
  /** The choice whose pick is on its way. */
  picking?: number;
  /** The choice whose dismiss/snooze/unsnooze mutation is in flight. */
  disposing?: number;
  /** Optional reference clock for deterministic Snooze presets and labels. */
  now?: Date;
  /** A pick or disposition that failed, said inline under the choices. */
  error?: ReactNode;
  footnote?: ReactNode;
  /** What the check-in did with its tools, under the ask or the record. */
  footer?: ReactNode;
}) {
  const locale = useLocale();

  if (chosen) {
    return (
      <div className="flex flex-col gap-2">
        <Receipt icon={<Check aria-hidden="true" />} tone="allowed">
          {m.session_background_you_picked({}, { locale })} <b>{chosen}</b>
        </Receipt>
        {footer}
      </div>
    );
  }
  const busy = picking !== undefined || disposing !== undefined;
  const hasPending = choices.some(choice => !choice.autoAccepted && !choice.disposition);
  const showDispositions = Boolean(onSnooze || onDismiss);
  return (
    <article
      aria-label={m.session_background_label_asks({ label: agent.label }, { locale })}
      className="flex gap-4 py-1"
    >
      <Face agent={agent} size={48} state={hasPending ? "needs-you" : "idle"} />
      <div className="flex min-w-0 flex-1 flex-col gap-3">
        <div className="flex flex-col gap-1">
          <p className="flex flex-wrap items-baseline gap-x-2 gap-y-1">
            <span className="text-body font-medium text-fg">{agent.label}</span>
            <span className="text-eyebrow text-subtle tabular-nums">{when}</span>
          </p>
          <h3 className="text-detail-h1 font-medium text-fg-strong">{ask}</h3>
        </div>
        {source}
        <ChoiceList className="mt-0 gap-1.5">
          {choices.map((choice, position) => {
            const index = choice.proposalIndex ?? position;
            if (choice.autoAccepted) {
              return <AutoAcceptedChoice choice={choice} index={index} key={choice.title} />;
            }
            if (choice.disposition?.state === "dismissed") {
              return (
                <Receipt
                  data-testid="dismissed-choice"
                  icon={<X aria-hidden="true" />}
                  key={choice.title}
                  tone="neutral"
                >
                  {m.session_background_dismissed({}, { locale })} <b>{choice.title}</b>
                </Receipt>
              );
            }
            if (choice.disposition?.state === "snoozed") {
              return (
                <SnoozedChoice
                  busy={busy}
                  choice={choice}
                  key={choice.title}
                  now={now}
                  onUnsnooze={onUnsnooze ? () => onUnsnooze(index) : undefined}
                />
              );
            }
            return (
              <PendingChoice choice={choice} key={choice.impression?.id ?? choice.title}>
                <ChoiceRow
                  aria-busy={picking === index || undefined}
                  className="group/choice min-h-0 gap-3 rounded-lg bg-card px-3.5 py-3 shadow-card"
                  disabled={!onChoose || busy}
                  onClick={() => onChoose?.(choice, index)}
                >
                  <ChoiceKey>{index + 1}</ChoiceKey>
                  <ChoiceText choice={choice} />
                  <ArrowRight
                    aria-hidden="true"
                    className="size-4 shrink-0 text-subtle transition-transform duration-base app-motion-safe:group-hover/choice:translate-x-0.5 motion-reduce:transition-none"
                  />
                </ChoiceRow>
                {showDispositions ? (
                  <div className="flex flex-wrap items-center justify-end gap-1.5 px-1">
                    {onSnooze ? (
                      <ProposalSnoozeMenu
                        disabled={busy}
                        now={now}
                        onSnooze={until => onSnooze(index, until)}
                        proposalTitle={choice.title}
                        size="xs"
                      />
                    ) : null}
                    {onDismiss ? (
                      <Button
                        aria-label={m.session_background_dismiss_title(
                          { title: choice.title },
                          { locale }
                        )}
                        disabled={busy}
                        onClick={() => onDismiss(index)}
                        size="xs"
                        type="button"
                        variant="ghost"
                      >
                        {m.session_background_dismiss({}, { locale })}
                      </Button>
                    ) : null}
                  </div>
                ) : null}
              </PendingChoice>
            );
          })}
        </ChoiceList>
        {error ? (
          <p className="text-small-body text-destructive" role="alert">
            {error}
          </p>
        ) : null}
        <p className="text-small-body text-subtle">
          {footnote ??
            (hasPending
              ? m.session_background_nothing_happens_until_you_pick_one_you_can({}, { locale })
              : m.session_background_all_proposals_here_are_settled({}, { locale }))}
        </p>
        {footer}
      </div>
    </article>
  );
}

/** The anatomy of a notice, with the face it speaks through left to the caller. */
export function NoticeCard({
  face,
  when,
  title,
  body,
  detail,
  actions,
  className,
}: {
  face: ReactNode;
  when: string;
  title: string;
  body: ReactNode;
  detail?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <article
      aria-label={title}
      className={cn("flex gap-4 rounded-lg bg-card p-4 shadow-card", className)}
    >
      {face}
      <div className="flex min-w-0 flex-1 flex-col gap-2.5">
        <div className="flex flex-col gap-1">
          <p className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1">
            <span className="text-item-title font-medium text-fg-strong">{title}</span>
            <span className="shrink-0 text-eyebrow text-subtle tabular-nums">{when}</span>
          </p>
          <p className="text-body text-muted-foreground">{body}</p>
        </div>
        {detail}
        {actions ? <div className="flex flex-wrap gap-2 pt-0.5">{actions}</div> : null}
      </div>
    </article>
  );
}

/** Something happened that you should know about, and what you can do about it. */
export function Notice({
  agent,
  when,
  state = "idle",
  title,
  body,
  detail,
  actions,
  className,
}: {
  agent: ReportAgent;
  when: string;
  state?: AgentAvatarState;
  title: string;
  body: ReactNode;
  /** The evidence: the pattern of heartbeats. */
  detail?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <NoticeCard
      actions={actions}
      body={body}
      className={className}
      detail={detail}
      face={<Face agent={agent} size={36} state={state} />}
      title={title}
      when={when}
    />
  );
}

function isFilePath(subject: string) {
  return subject.includes("/") && !/\s/.test(subject);
}

/**
 * A request that ended without an answer, in the live approval's anatomy so it reads as the same
 * thing, settled: who asked, what it wanted, what came of it, and the way forward.
 */
export function SettledAsk({
  agent,
  title,
  session,
  when,
  outcome,
  why,
  subject,
  actions,
}: {
  agent: ReportAgent;
  title: string;
  /** The session the request came from. */
  session: string;
  when: string;
  outcome: string;
  why: string;
  subject?: string;
  actions?: ReactNode;
}) {
  const locale = useLocale();

  return (
    <Dock aria-label={title} role="article">
      <Dock.Head className="flex-nowrap">
        <AgentAvatar
          appearance={agent.appearance}
          label={agent.label}
          provider={agent.provider}
          quietIdle
          size={32}
          spriteUrl={profileSpriteUrl}
          surfaceClassName="ring-card"
        />
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <Dock.Title>{title}</Dock.Title>
          <span className="wrap-anywhere text-small-body text-muted-foreground">
            {m.session_background_in({}, { locale })} {session} · {when}
          </span>
        </span>
        <Pill size="sm">{outcome}</Pill>
      </Dock.Head>
      {subject && !isFilePath(subject) ? (
        <CodeBlock
          caption=""
          code={subject}
          copyLabel={m.session_background_copy_command({}, { locale })}
          density="compact"
          language="bash"
          showPrompt
          wrapLines
        />
      ) : null}
      {subject && isFilePath(subject) ? (
        <Dock.Pre
          tabIndex={0}
          className="focus-visible:shadow-focus-inset focus-visible:outline-none"
        >
          {subject}
        </Dock.Pre>
      ) : null}
      <p className="text-body text-muted-foreground">{why}</p>
      {actions ? (
        <Dock.Actions className="flex-wrap justify-end border-t border-line pt-3">
          {actions}
        </Dock.Actions>
      ) : null}
    </Dock>
  );
}
