import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer";
import { useLocale } from "@compozy/i18n/react";
import { Trash2 } from "@compozy/ui/icons";
import { AnimatePresence, m as motionElement, useReducedMotionConfig } from "motion/react";
import { useState, type KeyboardEvent, type ReactNode } from "react";

import { cn } from "@/lib/utils";
import { Button, Spinner, toast } from "@compozy/ui";

import { SessionApiError } from "../adapters/session-api-errors";
import {
  canEditQueuedPrompt,
  isOperatorQueuedPrompt,
  isQueuedPromptMutable,
  operatorQueuedCount,
  type QueuedPrompt,
  type QueuedPromptEditOutcome,
} from "../lib/queued-prompt";
import { useQueuedEditNotices, type EditNotice } from "../hooks/use-queued-edit-notices";
import { splitQuotedPrompt } from "../lib/session-terminal-quote-prompt";
import type { UnconfirmedSend } from "../lib/session-unconfirmed-send";
import { SessionQueueEditingRow } from "./session-queue-strip-editor";
import { SessionQueueEntryRow, SessionUnconfirmedRow } from "./session-queue-strip-row";

const EMPTY_UNCONFIRMED: UnconfirmedSend[] = [];

/** A row leaves in one 180ms fade (`--duration-base` / `--ease-out`); nothing else animates. */
const ROW_EXIT_TRANSITION = { duration: 0.18, ease: [0.22, 1, 0.36, 1] as const };

export interface SessionQueueStripProps {
  /** Durable entries from the daemon list, in dispatch order. */
  prompts: QueuedPrompt[];
  /** Client-local sends whose acknowledgment was lost (never in the daemon list). */
  unconfirmedSends?: UnconfirmedSend[];
  /** The daemon's queue cap (queue summary, or the last refusal); the header reads "full" at cap. */
  queueCap?: number | null;
  onSteer: (prompt: QueuedPrompt) => void;
  onRemove: (id: string) => void;
  /**
   * Saves an in-row edit as one atomic replacement; absent when the surface
   * cannot offer editing. Resolves with how the edit ended, never rejects.
   */
  onSaveEdit?: (prompt: QueuedPrompt, text: string) => Promise<QueuedPromptEditOutcome>;
  /** Session and computer identity for interrupted edits across navigation. */
  sessionKey?: string;
  /** Explicit clear-all; absent when the surface cannot offer it. Resolves once the daemon answered. */
  onClear?: (expectedQueuedIds: string[]) => Promise<unknown>;
  onRetryUnconfirmed?: (id: string) => void;
  onDiscardUnconfirmed?: (id: string) => void;
  /** Row verbs and Retry are suspended while a send or queue mutation is in flight. */
  disabled?: boolean;
  className?: string;
}

/**
 * The strip is in exactly one of these: idle, editing one row, asking to clear
 * everything, or clearing. Editing and clearing are mutually exclusive, so the
 * row verbs are absent whenever the strip is not idle.
 */
type StripMode =
  | { kind: "idle"; notice?: EditNotice }
  | {
      kind: "editing";
      id: string;
      original: string;
      text: string;
      saving: boolean;
      notice?: EditNotice;
    }
  | { kind: "confirming-clear"; ids: string[] }
  | { kind: "clearing" };

const IDLE: StripMode = { kind: "idle" };

function interruptedEdit(
  edit: Extract<StripMode, { kind: "editing" }>,
  prompts: QueuedPrompt[],
  locale: Locale = getLocale()
): StripMode {
  if (edit.text.trim() === edit.original.trim()) return IDLE;
  const row = prompts.find(prompt => prompt.id === edit.id);
  const message =
    row?.status === "dispatching"
      ? m.composer_this_message_is_already_sending({}, { locale })
      : m.composer_this_message_is_no_longer_in_the_queue({}, { locale });
  return { kind: "idle", notice: { message, annotation: edit.text } };
}

function SessionQueueHeader({
  count,
  full,
  sending,
  unconfirmed,
  onClearRequested,
}: {
  count: number;
  full: boolean;
  sending: number;
  unconfirmed: number;
  onClearRequested: (() => void) | null;
}) {
  const locale = useLocale();

  return (
    <div
      data-testid="composer-queue-header"
      data-full={full ? "true" : undefined}
      className="flex h-8 items-center gap-2 pr-1.5 pl-3.5 text-eyebrow text-subtle"
    >
      <span role="status" className="min-w-0 truncate">
        {count > 0 ? (
          <>
            <span
              className="font-mono text-muted-foreground tabular-nums"
              data-testid="composer-queue-count"
            >
              {count}
            </span>{" "}
            {m.composer_queued({}, { locale })}
          </>
        ) : null}
        {sending > 0
          ? m.composer_value_sending_sending({ value: count ? " · " : "", sending }, { locale })
          : null}
        {unconfirmed > 0
          ? m.composer_value_unconfirmed_unconfirmed(
              { value: count || sending ? " · " : "", unconfirmed },
              { locale }
            )
          : null}
      </span>
      {full ? (
        <>
          <span aria-hidden="true" className="text-faint">
            ·
          </span>
          <span data-testid="composer-queue-full">{m.composer_full({}, { locale })}</span>
        </>
      ) : null}
      <span className="flex-1" />
      {onClearRequested ? (
        <Button
          type="button"
          variant="ghost"
          size="xs"
          onClick={onClearRequested}
          data-testid="composer-queue-clear"
          className="text-muted-foreground hover:text-fg"
        >
          {m.composer_clear_all({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

/**
 * The confirmation takes the header's place — no dialog. Clear all wears the
 * destructive tint, Keep is the quiet way out, Escape is Keep.
 */
function SessionQueueClearConfirm({
  count,
  clearing,
  includesOtherSources,
  disabled,
  onConfirm,
  onKeep,
}: {
  count: number;
  clearing: boolean;
  includesOtherSources: boolean;
  disabled: boolean;
  onConfirm: () => void;
  onKeep: () => void;
}) {
  const locale = useLocale();

  const handleKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key === "Escape" && !clearing) {
      event.preventDefault();
      event.stopPropagation();
      onKeep();
    }
  };
  return (
    <div
      role="group"
      aria-label={m.composer_clear_the_queue({}, { locale })}
      data-testid="composer-queue-clear-confirm"
      onKeyDown={handleKeyDown}
      className="flex min-h-8 flex-wrap items-center gap-x-2 gap-y-1 py-1 pr-1.5 pl-3.5 text-eyebrow text-fg"
    >
      <Trash2 aria-hidden="true" className="size-3 shrink-0 text-subtle" />
      <span className="min-w-0 flex-1 wrap-anywhere">
        {includesOtherSources
          ? m.composer_remove_all_count_queued_noun_from_every_source(
              {
                count,
                noun:
                  count === 1 ? m.composer_item({}, { locale }) : m.composer_items({}, { locale }),
              },
              { locale }
            )
          : m.composer_remove_all_count_queued_noun(
              {
                count,
                noun:
                  count === 1
                    ? m.composer_follow_up({}, { locale })
                    : m.composer_follow_ups({}, { locale }),
              },
              { locale }
            )}
      </span>
      <Button
        type="button"
        variant="destructive"
        size="xs"
        onClick={onConfirm}
        disabled={clearing || disabled || count === 0}
        aria-busy={clearing ? "true" : undefined}
        data-testid="composer-queue-clear-confirm-button"
      >
        {clearing ? <Spinner className="size-3" /> : null}
        {m.composer_clear_all({}, { locale })}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="xs"
        onClick={onKeep}
        disabled={clearing}
        autoFocus
        data-testid="composer-queue-clear-keep"
      >
        {m.composer_keep({}, { locale })}
      </Button>
    </div>
  );
}

/** Each row leaves with a short fade; reduced motion removes it at once. */
function SessionQueueRowExit({
  children,
  reducedMotion,
}: {
  children: ReactNode;
  reducedMotion: boolean;
}) {
  return (
    <motionElement.div
      className="shrink-0"
      layout={false}
      initial={false}
      exit={{ opacity: 0 }}
      transition={reducedMotion ? { duration: 0 } : ROW_EXIT_TRANSITION}
    >
      {children}
    </motionElement.div>
  );
}

function queueStripState({
  mode,
  prompts,
  queueCap,
  onClear,
  disabled,
}: {
  mode: StripMode;
  prompts: QueuedPrompt[];
  queueCap: number | null;
  onClear: SessionQueueStripProps["onClear"];
  disabled: boolean;
}) {
  // A hold suspends saving without ending an edit of the same operator row.
  const editing =
    mode.kind === "editing" &&
    prompts.some(
      prompt =>
        prompt.id === mode.id &&
        isQueuedPromptMutable(prompt) &&
        isOperatorQueuedPrompt(prompt) &&
        !prompt.componentTitle
    )
      ? mode
      : null;
  const clearPhase =
    mode.kind === "confirming-clear" || mode.kind === "clearing" ? mode.kind : null;
  const idle = mode.kind === "idle";
  // The daemon preserves dispatching rows when clearing the queue.
  const queuedIds: string[] = [];
  for (const prompt of prompts) {
    if (isQueuedPromptMutable(prompt)) queuedIds.push(prompt.id);
  }
  const queuedCount = queuedIds.length;
  const clearable = idle && !disabled && queuedCount > 0 && onClear !== undefined;
  const full = queueCap !== null && operatorQueuedCount(prompts) >= queueCap;
  const rowsSuspended = disabled || !idle;

  return { editing, clearPhase, idle, clearable, queuedIds, queuedCount, full, rowsSuspended };
}

/**
 * The queue as a place the operator manages (S2): a sunken inset panel above
 * the composer card, one row per parked follow-up with position, owner attribution,
 * a one-line preview, and the verbs the runtime will honor. Every row is a
 * durable entry the daemon accepted, except the client-local unconfirmed rows.
 * Quiet by design: no accent, no row dividers — bookkeeping, not an event.
 */
export function SessionQueueStrip({
  prompts,
  unconfirmedSends = EMPTY_UNCONFIRMED,
  queueCap = null,
  onSteer,
  onRemove,
  onSaveEdit,
  sessionKey,
  onClear,
  onRetryUnconfirmed,
  onDiscardUnconfirmed,
  disabled = false,
  className,
}: SessionQueueStripProps) {
  const locale = useLocale();

  const [mode, setMode] = useState<StripMode>(IDLE);
  const reducedMotion = useReducedMotionConfig() === true;
  const { editing, clearPhase, idle, clearable, queuedIds, queuedCount, full, rowsSuspended } =
    queueStripState({
      mode,
      prompts,
      queueCap,
      onClear,
      disabled,
    });

  // A refreshed list must never inherit confirmation for a different batch,
  // even when the new entries have exactly the same count.
  const staleConfirmation =
    mode.kind === "confirming-clear" &&
    (mode.ids.length !== queuedCount || mode.ids.some((id, index) => id !== queuedIds[index]));
  if (staleConfirmation) setMode(IDLE);
  // An entry can leave before Save settles. Keep its annotation until the
  // outcome tells us whether the operator still needs a copy.
  if (mode.kind === "editing" && !mode.saving && !editing)
    setMode(interruptedEdit(mode, prompts, locale));
  const notice = mode.kind === "idle" ? mode.notice : editing?.notice;
  const beginSave = useQueuedEditNotices(sessionKey, notice);
  if (prompts.length === 0 && unconfirmedSends.length === 0) return null;

  const handleEditRequested = (prompt: QueuedPrompt) => {
    if (!idle || disabled || !canEditQueuedPrompt(prompt)) return;
    // The editor holds the annotation only; the terminal-context envelope
    // (when any) rides back unchanged on save.
    const { annotation } = splitQuotedPrompt(prompt.text);
    setMode({
      id: prompt.id,
      kind: "editing",
      saving: false,
      original: annotation,
      text: annotation,
    });
  };

  const handleSaveEdit = () => {
    if (!editing || !onSaveEdit || editing.saving || disabled) return;
    const prompt = prompts.find(candidate => candidate.id === editing.id);
    if (!prompt || !canEditQueuedPrompt(prompt)) return;
    setMode({ ...editing, saving: true, notice: undefined });
    const settle = beginSave(editing.text, editing.original);
    onSaveEdit(prompt, editing.text).then(outcome => {
      const failure = settle(outcome);
      setMode(current => {
        if (current.kind !== "editing" || current.id !== editing.id) return current;
        if (!failure) return IDLE;
        return { ...current, saving: false, notice: failure };
      });
    });
  };

  const handleConfirmClear = () => {
    if (!onClear || disabled || mode.kind !== "confirming-clear") return;
    if (staleConfirmation || mode.ids.length === 0) return;
    setMode({ kind: "clearing" });
    onClear(mode.ids).then(
      () => setMode(IDLE),
      error => {
        if (error instanceof SessionApiError && error.code === "queue_changed") {
          toast.warning(
            m.composer_the_queue_changed_review_it_before_clearing_again({}, { locale })
          );
        } else {
          console.error("Failed to clear the queue", error);
          toast.error(m.composer_couldnt_clear_the_queue({}, { locale }));
        }
        setMode(IDLE);
      }
    );
  };

  return (
    <div
      data-testid="composer-queued-prompts"
      data-clear-phase={clearPhase ?? undefined}
      className={cn(
        // A secondary list: the sunken inset (no border), set apart above the composer card.
        "@container/queue flex flex-col overflow-hidden rounded-lg bg-sunken pb-1",
        className
      )}
    >
      {clearPhase === null ? (
        <SessionQueueHeader
          count={queuedCount}
          full={full}
          sending={prompts.filter(prompt => prompt.status === "dispatching").length}
          unconfirmed={unconfirmedSends.length}
          onClearRequested={
            clearable ? () => setMode({ kind: "confirming-clear", ids: queuedIds }) : null
          }
        />
      ) : (
        <SessionQueueClearConfirm
          count={queuedCount}
          clearing={clearPhase === "clearing"}
          includesOtherSources={prompts.some(
            prompt => isQueuedPromptMutable(prompt) && !isOperatorQueuedPrompt(prompt)
          )}
          disabled={disabled}
          onConfirm={handleConfirmClear}
          onKeep={() => setMode(IDLE)}
        />
      )}
      {/* Four rows tall at most; the header count tells the truth, the body scrolls. */}
      <div
        className={cn(
          "flex flex-col overflow-y-auto overscroll-contain",
          editing ? "max-h-48" : "max-h-33"
        )}
      >
        <AnimatePresence initial={false}>
          {prompts.map(prompt =>
            editing?.id === prompt.id ? (
              <SessionQueueRowExit key={prompt.id} reducedMotion={reducedMotion}>
                <SessionQueueEditingRow
                  prompt={prompt}
                  text={editing.text}
                  disabled={disabled}
                  saving={editing.saving}
                  onTextChange={text => setMode({ ...editing, text })}
                  onSave={handleSaveEdit}
                  onCancel={() => setMode(IDLE)}
                />
              </SessionQueueRowExit>
            ) : (
              <SessionQueueRowExit key={prompt.id} reducedMotion={reducedMotion}>
                <SessionQueueEntryRow
                  prompt={prompt}
                  disabled={rowsSuspended}
                  actionsHidden={!idle}
                  onSteer={onSteer}
                  onEdit={onSaveEdit ? handleEditRequested : undefined}
                  onRemove={onRemove}
                />
              </SessionQueueRowExit>
            )
          )}
          {unconfirmedSends.map(send => (
            <SessionQueueRowExit key={send.id} reducedMotion={reducedMotion}>
              <SessionUnconfirmedRow
                send={send}
                disabled={rowsSuspended}
                onRetry={onRetryUnconfirmed}
                onDiscard={onDiscardUnconfirmed}
              />
            </SessionQueueRowExit>
          ))}
        </AnimatePresence>
      </div>
    </div>
  );
}
