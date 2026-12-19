import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";
import { RotateCcw, Trash2 } from "@compozy/ui/icons";
import {
  Button,
  DateTimePicker,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  FieldLabel,
  FieldLegend,
  FieldSet,
  PillGroup,
  Progress,
  ProgressLabel,
  ProgressValue,
  Spinner,
} from "@compozy/ui";
import {
  CLEANUP_RANGE_ITEMS,
  TYPED_CONFIRM_THRESHOLD,
  cleanupActionLabel,
  cleanupDay,
  formatCleanupDay,
  plural,
  rangeKeeps,
  typedMatches,
  type CleanupChoiceCounts,
  type CleanupImpact,
  type CleanupOptions,
  type CleanupPhase,
} from "../../lib/archived-cleanup-model";
import { TypedConfirm, WhatChecks } from "./archived-cleanup-fields";
import { ImpactPreview } from "./archived-cleanup-preview";

export interface ArchivedCleanupDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The list's scope, as the sidebar names it: a project, or "All projects". */
  scopeName: string;
  /** All projects: the preview breaks the count down per project. */
  acrossProjects?: boolean;
  options: CleanupOptions;
  onOptionsChange: (options: CleanupOptions) => void;
  /** The daemon's dry run for `options`; `undefined` while the first one loads. */
  impact?: CleanupImpact;
  /** Each check's own count in the chosen range; absent until a dry run has counted it. */
  counts?: CleanupChoiceCounts;
  /**
   * A dry run for the current choices is in flight: the count on screen may be the previous
   * choice's, so the action waits for the new one.
   */
  counting?: boolean;
  /** The dry run failed; the preview says so and the action stays off. */
  previewError?: string | null;
  phase: CleanupPhase;
  /** The start request is in flight. */
  starting?: boolean;
  onConfirm: () => void;
  onRetry?: () => void;
  /** Stops a running cleanup after the sessions in flight; what went stays gone. */
  onStop?: () => void;
}

function DeletingProgress({ done, total }: { done: number; total: number }) {
  const locale = useLocale();

  return (
    <Progress
      aria-label={m.session_sidebar_deleting_sessions({}, { locale })}
      className="rounded-lg bg-surface-2 px-3.5 py-3"
      data-testid="archived-cleanup-progress"
      max={total}
      value={done}
    >
      <ProgressLabel>{m.session_sidebar_deleting_sessions_2({}, { locale })}</ProgressLabel>
      <ProgressValue>
        {() =>
          m.session_sidebar_position_of_total(
            {
              position: done.toLocaleString(getLocale()),
              total: total.toLocaleString(getLocale()),
            },
            { locale }
          )
        }
      </ProgressValue>
    </Progress>
  );
}

function CleanupForm({
  scopeName,
  acrossProjects,
  options,
  onOptionsChange,
  impact,
  counts,
  counting,
  previewError,
  phase,
  starting,
  onCancel,
  onConfirm,
  onStop,
}: Omit<ArchivedCleanupDialogProps, "open" | "onOpenChange" | "phase" | "onRetry"> & {
  acrossProjects: boolean;
  phase: Extract<CleanupPhase, { kind: "form" | "deleting" }>;
  onCancel: () => void;
}) {
  const locale = useLocale();

  const [typed, setTyped] = useState("");
  const deleting = phase.kind === "deleting";
  const locked = deleting || starting === true;
  const total = impact?.total ?? 0;
  const needsTyping = total > TYPED_CONFIRM_THRESHOLD;
  const ready =
    !locked &&
    !counting &&
    !previewError &&
    total > 0 &&
    (!needsTyping || typedMatches(typed, total));
  const update = (next: Partial<CleanupOptions>) => onOptionsChange({ ...options, ...next });

  return (
    <form
      className="flex flex-col gap-4"
      noValidate
      onSubmit={event => {
        event.preventDefault();
        if (ready) onConfirm();
      }}
    >
      <DialogHeader>
        <DialogTitle>{m.session_sidebar_clean_up_history({}, { locale })}</DialogTitle>
        <DialogDescription>
          {m.session_sidebar_permanently_deletes_archived_sessions_in({}, { locale })}{" "}
          <strong className="text-fg">{scopeName}</strong>
          {m.session_sidebar_with_their_conversations_sessions_in_your_lists_and({}, { locale })}
        </DialogDescription>
      </DialogHeader>
      {/* A fieldset, not a Field: a Field fades every checkbox in it once one of them is locked. */}
      <FieldSet className="gap-0">
        <FieldLegend className="mb-2" id="archived-cleanup-what-label" variant="label">
          {m.session_sidebar_what_to_delete({}, { locale })}
        </FieldLegend>
        <WhatChecks
          counts={counts}
          disabled={locked}
          onChange={next => update({ what: { ...options.what, ...next } })}
          what={options.what}
        />
      </FieldSet>
      <Field>
        <FieldLabel id="archived-cleanup-range-label">
          {m.session_sidebar_archived({}, { locale })}
        </FieldLabel>
        <PillGroup
          aria-labelledby="archived-cleanup-range-label"
          className="flex-wrap"
          data-testid="archived-cleanup-range"
          items={CLEANUP_RANGE_ITEMS.map(item => ({
            ...item,
            disabled: locked,
            testId: `archived-cleanup-range-${item.value}`,
          }))}
          onChange={range => update({ range })}
          value={options.range}
        />
        {options.range === "before" ? (
          <DateTimePicker
            aria-labelledby="archived-cleanup-range-label"
            className="mt-1"
            data-testid="archived-cleanup-before"
            defaultTime={[0, 0]}
            disabled={locked}
            formatValue={day =>
              m.session_sidebar_before_value({ value: formatCleanupDay(day) }, { locale })
            }
            id="archived-cleanup-before"
            onValueChange={before => update({ before: before && cleanupDay(before) })}
            placeholder={m.session_sidebar_pick_a_date({}, { locale })}
            value={options.before}
          />
        ) : null}
        <FieldDescription>
          {rangeKeeps(options)}{" "}
          {m.session_sidebar_child_sessions_and_subagents_follow_their_main_session({}, { locale })}
        </FieldDescription>
      </Field>
      {deleting ? (
        <Field>
          <DeletingProgress done={phase.done} total={phase.total} />
          <FieldDescription>
            {m.session_sidebar_it_keeps_going_if_you_close_this({}, { locale })}
          </FieldDescription>
        </Field>
      ) : (
        <>
          <ImpactPreview
            acrossProjects={acrossProjects}
            error={previewError}
            impact={impact}
            options={options}
          />
          {needsTyping ? <TypedConfirm onChange={setTyped} total={total} value={typed} /> : null}
        </>
      )}
      <DialogFooter className="gap-2">
        {deleting ? (
          <>
            <Button
              data-testid="archived-cleanup-stop"
              onClick={onStop}
              type="button"
              variant="ghost"
            >
              {m.session_sidebar_stop({}, { locale })}
            </Button>
            <Button
              data-testid="archived-cleanup-close"
              onClick={onCancel}
              type="button"
              variant="secondary"
            >
              <Spinner className="size-3" />
              {m.session_sidebar_close({}, { locale })}
            </Button>
          </>
        ) : (
          <>
            <Button
              data-testid="archived-cleanup-cancel"
              onClick={onCancel}
              type="button"
              variant="ghost"
            >
              {m.session_sidebar_cancel({}, { locale })}
            </Button>
            <Button
              data-testid="archived-cleanup-confirm"
              disabled={!ready}
              type="submit"
              variant="destructive"
            >
              {starting || counting ? (
                <Spinner className="size-3" />
              ) : (
                <Trash2 className="size-3" />
              )}
              {total === 0
                ? m.session_sidebar_delete({}, { locale })
                : cleanupActionLabel({ total })}
            </Button>
          </>
        )}
      </DialogFooter>
    </form>
  );
}

/** The run failed in part or whole: say what happened in one sentence, then offer the retry. */
function CleanupOutcome({
  title,
  description,
  children,
  actions,
}: {
  title: string;
  description: ReactNode;
  children?: ReactNode;
  actions: ReactNode;
}) {
  return (
    <div className="flex flex-col gap-4">
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription className="tabular-nums" role="status">
          {description}
        </DialogDescription>
      </DialogHeader>
      {children}
      <DialogFooter className="gap-2">{actions}</DialogFooter>
    </div>
  );
}

function PartialOutcome({
  phase,
  starting,
  onClose,
  onRetry,
}: {
  phase: Extract<CleanupPhase, { kind: "partial" }>;
  starting?: boolean;
  onClose: () => void;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  const failed = phase.failedThreads;
  const listed = phase.failed.length;
  return (
    <CleanupOutcome
      actions={
        <>
          <Button onClick={onClose} variant="ghost">
            {m.session_sidebar_close({}, { locale })}
          </Button>
          <Button
            data-testid="archived-cleanup-retry"
            disabled={starting}
            onClick={onRetry}
            variant="destructive"
          >
            {starting ? <Spinner className="size-3" /> : <RotateCcw className="size-3" />}
            {m.session_sidebar_try({}, { locale })} {listed}{" "}
            {m.session_sidebar_again({}, { locale })}
          </Button>
        </>
      }
      description={m.session_sidebar_deleted_progress_threads(
        {
          deleted: phase.deleted.toLocaleString(getLocale()),
          total: plural(
            phase.total,
            m.session_sidebar_session({}, { locale }),
            m.session_sidebar_sessions_2({}, { locale })
          ),
          threads:
            failed === 1
              ? m.session_sidebar_this_thread_stays({}, { locale })
              : m.session_sidebar_these_value_threads_stay(
                  { value: failed.toLocaleString(getLocale()) },
                  { locale }
                ),
        },
        { locale }
      )}
      title={m.session_sidebar_some_sessions_werent_deleted({}, { locale })}
    >
      <ul
        className="flex max-h-60 flex-col gap-1.5 overflow-y-auto rounded-lg bg-surface-2 px-3.5 py-3"
        data-testid="archived-cleanup-failures"
      >
        {phase.failed.map(item => (
          <li className="flex min-w-0 flex-col gap-0.5" key={item.sessionId}>
            <span className="truncate text-small-body text-fg">{item.title}</span>
            <span className="text-meta break-words text-destructive">{item.reason}</span>
          </li>
        ))}
      </ul>
    </CleanupOutcome>
  );
}

/**
 * "Clean up history" for the Archived list: what to delete, from when, and a live count of what
 * goes. The count-bearing destructive action confirms; past 100 sessions the person types the
 * count first. The run happens in the daemon, so the dialog can close while it works.
 */
export function ArchivedCleanupDialog({
  open,
  onOpenChange,
  acrossProjects = false,
  phase,
  onRetry,
  ...form
}: ArchivedCleanupDialogProps) {
  const locale = useLocale();

  const close = () => onOpenChange(false);
  const body = (() => {
    switch (phase.kind) {
      case "partial":
        return (
          <PartialOutcome
            onClose={close}
            onRetry={onRetry}
            phase={phase}
            starting={form.starting}
          />
        );
      case "failed":
        return (
          <CleanupOutcome
            actions={
              <>
                <Button onClick={close} variant="ghost">
                  {m.session_sidebar_cancel({}, { locale })}
                </Button>
                <Button
                  data-testid="archived-cleanup-retry"
                  disabled={form.starting}
                  onClick={onRetry}
                  variant="destructive"
                >
                  <RotateCcw className="size-3" />
                  {m.session_sidebar_try_again({}, { locale })}
                </Button>
              </>
            }
            description={m.session_sidebar_nothing_was_deleted_reason(
              { reason: phase.reason },
              { locale }
            )}
            title={m.session_sidebar_couldnt_clean_up_history({}, { locale })}
          />
        );
      default:
        return (
          <CleanupForm {...form} acrossProjects={acrossProjects} onCancel={close} phase={phase} />
        );
    }
  })();
  // A running cleanup belongs to the daemon, so closing the dialog never stops it.
  return (
    <Dialog onOpenChange={onOpenChange} open={open}>
      <DialogContent className="max-w-lg" data-testid="archived-cleanup-dialog">
        {body}
      </DialogContent>
    </Dialog>
  );
}
