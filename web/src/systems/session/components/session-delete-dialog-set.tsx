import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { Info } from "@compozy/ui/icons";

import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  StateGlyph,
} from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { SessionPayload } from "../types";
import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { sessionProcessChoiceCopy } from "../lib/session-process-choice";
import { sessionsRunningProcesses } from "../lib/session-processes";
import type { SessionBatchResult } from "../lib/session-batch";
import type { SessionChildrenChoice } from "../lib/session-tree";
import { sessionSelectionCounts } from "../hooks/use-session-selection";
import { useSessionDisplayTitle, useSessionTitleOf } from "../hooks/use-session-display-title";
import { sessionBadgeSignal } from "../lib/session-badge";
import { sessionBadgeWordClass } from "../lib/session-badge-classes";
import { SessionBadgeMark } from "./session-badge-mark";
import { SessionChildrenCheckbox } from "./session-children-checkbox";
import { SessionDeleteActions } from "./session-delete-actions";
import { sessionWaitingOn } from "../lib/session-pull-request";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionDeleteSubagentRows } from "../hooks/session-lifecycle-types";

export interface SessionDeleteDialogSetProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  sessions: readonly SessionPayload[];
  results?: readonly SessionBatchResult[];
  isDeleting: boolean;
  childSessions?: SessionChildrenChoice;
  processCount?: number;
  /** `processes` answers what happens to running processes; absent when none run. */
  onConfirm: (processes?: SessionProcessPolicy) => void;
  onRetry?: () => void;
  /** A mixed selection's subagents: counted, listed, and given their own receipts. */
  subagents?: SessionDeleteSubagentRows;
}

/** Plural confirmation preserves the original set while individual mutations settle. */
export function SessionDeleteDialogSet({
  open,
  onOpenChange,
  sessions,
  results = [],
  isDeleting,
  childSessions,
  processCount,
  onConfirm,
  onRetry,
  subagents,
}: SessionDeleteDialogSetProps) {
  const locale = useLocale();

  const treeReadPending = childSessions?.pending === true;
  const subagentCount = subagents?.entries.length ?? 0;
  const count = sessions.length + subagentCount;
  const settled = [...results, ...(subagents?.results ?? [])];
  const failed = settled.filter(result => result.status === "failed").length;
  const deleted = settled.filter(result => result.status === "done").length;
  const partial = !isDeleting && failed > 0;
  const active = sessionSelectionCounts(sessions, []).stoppable;
  // Subagents delete before their parents, so the ordinal counts both kinds of receipt.
  const progressIndex = settled.some(result => result.status === "running") ? failed + deleted : -1;
  const note = sessionDeleteNote(isDeleting, partial, active, locale);
  const resultsById = new Map(results.map(result => [result.id, result]));
  const targetProcessCount = processCount ?? sessionsRunningProcesses(sessions);
  const runningProcessCount = targetProcessCount + (childSessions?.includedProcessCount ?? 0);
  const processChoice =
    runningProcessCount > 0
      ? sessionProcessChoiceCopy("delete", count, runningProcessCount, locale)
      : null;
  return (
    <Dialog
      open={open}
      disablePointerDismissal={isDeleting ? true : undefined}
      onOpenChange={(next, details) => {
        // An in-flight batch owns the dialog: refuse Escape/outside dismissal so the progress
        // it reports is never replayed by an open/close transition.
        if (isDeleting && !next) {
          details.cancel();
          return;
        }
        onOpenChange(next);
      }}
    >
      <DialogContent
        showCloseButton={!isDeleting}
        className="flex max-h-[calc(100dvh-2rem)] flex-col overflow-hidden sm:max-w-xl"
        data-testid="delete-dialog"
        aria-busy={isDeleting}
      >
        <DialogHeader className="shrink-0">
          <DialogTitle>
            {m.session_dialogs_delete({}, { locale })} {count}{" "}
            {m.session_dialogs_sessions({}, { locale })}
          </DialogTitle>
          <DialogDescription aria-live="polite">
            <SessionDeleteSetDescription
              partial={partial}
              deleted={deleted}
              failed={failed}
              count={count}
              processDescription={processChoice?.description}
              subagentCount={subagentCount}
            />
          </DialogDescription>
        </DialogHeader>
        <SessionDeleteSetResults
          sessions={sessions}
          count={count}
          resultsById={resultsById}
          subagents={subagents}
        />
        <SessionDeleteSetChildChoice
          childSessions={childSessions}
          childrenPending={treeReadPending}
          isDeleting={isDeleting}
        />
        <SessionDeleteSetFooter
          childrenPending={treeReadPending}
          isDeleting={isDeleting}
          note={note}
          partial={partial}
          processChoice={processChoice}
          progressIndex={progressIndex}
          count={count}
          failed={failed}
          onOpenChange={onOpenChange}
          onConfirm={onConfirm}
          onRetry={onRetry}
          childSessions={childSessions}
        />
      </DialogContent>
    </Dialog>
  );
}

function SessionDeleteSetDescription({
  partial,
  deleted,
  failed,
  count,
  processDescription,
  subagentCount,
}: {
  partial: boolean;
  deleted: number;
  failed: number;
  count: number;
  processDescription?: string;
  subagentCount: number;
}) {
  const locale = useLocale();

  return partial ? (
    <>
      <strong>
        {deleted} {m.session_dialogs_deleted({}, { locale })} {failed}{" "}
        {m.session_dialogs_couldnt_be_deleted({}, { locale })}
      </strong>{" "}
      {failed === 1
        ? m.session_dialogs_the_one_that_failed_is_still_in_the({}, { locale })
        : m.session_dialogs_the_ones_that_failed_are_still_in_the({}, { locale })}
    </>
  ) : (
    <>
      {m.session_dialogs_this_permanently_removes({}, { locale })}{" "}
      <strong>
        {count} {m.session_dialogs_sessions({}, { locale })}
      </strong>
      {subagentCount > 0
        ? m.session_dialogs_subagent_count(
            {
              count: subagentCount,
              noun:
                subagentCount === 1
                  ? m.session_dialogs_a_subagent({}, { locale })
                  : m.session_dialogs_subagents({}, { locale }),
            },
            { locale }
          )
        : null}
      {m.session_dialogs_including_their_transcripts_and_history_and_removes_them({}, { locale })}
      {processDescription ? ` ${processDescription}` : null}
    </>
  );
}

const PREVIEW_LIMIT = 5;

interface FailedTarget {
  key: string;
  title: string;
  inSessionPreview: boolean;
}

function SessionDeleteSetResults({
  sessions,
  count,
  resultsById,
  subagents,
}: {
  sessions: readonly SessionPayload[];
  count: number;
  resultsById: ReadonlyMap<string, SessionBatchResult>;
  subagents?: SessionDeleteSubagentRows;
}) {
  const locale = useLocale();

  const subagentResults = new Map((subagents?.results ?? []).map(result => [result.id, result]));
  const subagentRows = (subagents?.entries ?? []).slice(
    0,
    Math.max(0, PREVIEW_LIMIT - sessions.length)
  );
  const titleOf = useSessionTitleOf();
  // Group by exact daemon message. Keep every scoped receipt even when titles match.
  const failures = new Map<string | undefined, FailedTarget[]>();
  function record(error: string | undefined, target: FailedTarget) {
    const group = failures.get(error);
    if (group) group.push(target);
    else failures.set(error, [target]);
  }
  sessions.forEach((session, index) => {
    const key = sessionRowKeyFor(session);
    const result = resultsById.get(key);
    if (result?.status === "failed") {
      record(result.error, {
        key,
        title: titleOf(session),
        inSessionPreview: index < PREVIEW_LIMIT,
      });
    }
  });
  for (const entry of subagents?.entries ?? []) {
    const result = subagentResults.get(entry.key);
    if (result?.status === "failed") {
      record(result.error, {
        key: `subagent:${entry.key}`,
        title: entry.subagent.title,
        inSessionPreview: false,
      });
    }
  }
  return (
    <div
      role="region"
      aria-label={m.session_dialogs_deletion_results({}, { locale })}
      tabIndex={0}
      className="min-h-0 space-y-4 overflow-y-auto rounded-lg focus-visible:shadow-focus-inset focus-visible:outline-none"
    >
      <ul className="overflow-hidden rounded-lg bg-sunken py-1">
        {sessions.slice(0, PREVIEW_LIMIT).map(session => {
          const key = sessionRowKeyFor(session);
          const result = resultsById.get(key);
          return (
            <SessionDeleteResultRow
              key={key}
              session={session}
              result={result}
              showError={result?.status === "failed" && failures.get(result.error)?.length === 1}
            />
          );
        })}
        {subagentRows.map(entry => (
          <SubagentDeleteResultRow
            key={entry.key}
            title={entry.subagent.title}
            subagentId={entry.subagent.id}
            result={subagentResults.get(entry.key)}
          />
        ))}
        {count > PREVIEW_LIMIT ? (
          <li className="px-3 py-1.5 text-micro text-subtle">
            {m.session_dialogs_and({}, { locale })} {count - PREVIEW_LIMIT}{" "}
            {m.session_dialogs_more_2({}, { locale })}
          </li>
        ) : null}
      </ul>
      {Array.from(failures, ([error, targets]) => {
        const first = targets[0]!;
        if (targets.length === 1 && first.inSessionPreview) return null;
        return (
          <div key={first.key} className="@container space-y-1.5 text-small-body wrap-anywhere">
            <p role="alert" className="text-destructive">
              {targets.length === 1 ? `${first.title}: ` : null}
              {m.session_dialogs_couldnt_delete({}, { locale })}
              {error ? `: ${error}` : null}
            </p>
            {targets.length > 1 ? (
              <ul className="grid gap-x-4 gap-y-1 text-meta text-fg @xs:grid-cols-2">
                {targets.map(target => (
                  <li key={target.key} className="min-w-0">
                    <bdi>{target.title}</bdi>
                  </li>
                ))}
              </ul>
            ) : null}
          </div>
        );
      })}
    </div>
  );
}

function SessionDeleteSetChildChoice({
  childSessions,
  childrenPending,
  isDeleting,
}: {
  childSessions?: SessionChildrenChoice;
  childrenPending: boolean;
  isDeleting: boolean;
}) {
  return childSessions ? (
    <SessionChildrenCheckbox
      action="delete"
      choice={childSessions}
      disabled={isDeleting || childrenPending}
      showCheckbox={childSessions.count > 0}
    />
  ) : null;
}

function SessionDeleteSetFooter({
  childrenPending,
  isDeleting,
  note,
  partial,
  processChoice,
  progressIndex,
  count,
  failed,
  onOpenChange,
  onConfirm,
  onRetry,
  childSessions,
}: {
  childrenPending: boolean;
  isDeleting: boolean;
  note: string | null;
  partial: boolean;
  processChoice: ReturnType<typeof sessionProcessChoiceCopy> | null;
  progressIndex: number;
  count: number;
  failed: number;
  onOpenChange: (open: boolean) => void;
  onConfirm: (processes?: SessionProcessPolicy) => void;
  onRetry?: () => void;
  childSessions?: SessionChildrenChoice;
}) {
  const locale = useLocale();

  return (
    <DialogFooter className="shrink-0 flex-wrap gap-2">
      {note ? (
        <span
          className={cn(
            "mr-auto flex items-center gap-1.5 text-micro text-muted-foreground",
            // The process choice adds a third button, so the note takes its own line.
            processChoice && "sm:basis-full"
          )}
          data-testid="delete-dialog-note"
        >
          {!isDeleting ? <Info className="size-3 shrink-0" /> : null}
          {note}
        </span>
      ) : null}
      <SessionDeleteActions
        childrenPending={childrenPending}
        askOnRetry={(childSessions?.includedProcessCount ?? 0) > 0}
        isDeleting={isDeleting}
        retrying={partial}
        processChoice={processChoice}
        deleteLabel={m.session_dialogs_delete_count_sessions({ count }, { locale })}
        deletingLabel={m.session_dialogs_deleting_value_of_count(
          { value: Math.max(1, progressIndex + 1), count },
          { locale }
        )}
        retryLabel={m.session_dialogs_retry_failed({ failed }, { locale })}
        onClose={() => onOpenChange(false)}
        onConfirm={onConfirm}
        onRetry={onRetry}
      />
    </DialogFooter>
  );
}

/** Present a target and its latest deletion result without changing original set order. */
function SessionDeleteResultRow({
  session,
  result,
  showError,
  className,
  ...props
}: {
  session: SessionPayload;
  result?: SessionBatchResult;
  showError: boolean;
} & React.ComponentProps<"li">) {
  const locale = useLocale();

  const title = useSessionDisplayTitle(session);
  return (
    <li
      data-testid={`delete-dialog-row-${session.id}`}
      className={cn(
        "grid grid-cols-[12px_minmax(0,1fr)_auto_14px] items-center gap-x-2.5 px-3 py-1.5 text-small-body",
        className
      )}
      {...props}
    >
      <SessionBadgeMark badge={session.badge} waitingOn={sessionWaitingOn(session)} />
      <span className="min-w-0 wrap-anywhere">{title}</span>
      <span
        className={`text-micro ${sessionBadgeWordClass(session.badge, sessionWaitingOn(session), locale)}`}
      >
        {sessionBadgeSignal(session.badge, sessionWaitingOn(session), locale).displayLabel}
      </span>
      <span className="grid size-3.5 place-items-center">
        {result?.status === "done" ? (
          <StateGlyph label={m.session_dialogs_deleted_2({}, { locale })} size="sm" state="done" />
        ) : result?.status === "running" ? (
          <StateGlyph
            label={m.session_dialogs_deleting({}, { locale })}
            size="sm"
            state="running"
          />
        ) : result?.status === "failed" ? (
          <StateGlyph label={m.session_dialogs_failed({}, { locale })} size="sm" state="failed" />
        ) : null}
      </span>
      {showError ? (
        <span className="col-start-2 col-end-5 text-micro wrap-anywhere text-destructive">
          {m.session_dialogs_couldnt_delete({}, { locale })}
          {result?.error ? `: ${result.error}` : null}
        </span>
      ) : null}
    </li>
  );
}

/** A subagent in the set: its title and receipt; the subagent's state lives on its own row. */
function SubagentDeleteResultRow({
  title,
  subagentId,
  result,
}: {
  title: string;
  subagentId: string;
  result?: SessionBatchResult;
}) {
  const locale = useLocale();

  return (
    <li
      data-testid={`delete-dialog-subagent-${subagentId}`}
      className="grid grid-cols-[12px_minmax(0,1fr)_auto_14px] items-center gap-x-2.5 px-3 py-1.5 text-small-body"
    >
      <span aria-hidden="true" />
      <span className="min-w-0 wrap-anywhere">{title}</span>
      <span className="text-micro text-subtle">{m.session_dialogs_subagent({}, { locale })}</span>
      <span className="grid size-3.5 place-items-center">
        {result?.status === "done" ? (
          <StateGlyph label={m.session_dialogs_deleted_2({}, { locale })} size="sm" state="done" />
        ) : result?.status === "running" ? (
          <StateGlyph
            label={m.session_dialogs_deleting({}, { locale })}
            size="sm"
            state="running"
          />
        ) : result?.status === "failed" ? (
          <StateGlyph label={m.session_dialogs_failed({}, { locale })} size="sm" state="failed" />
        ) : null}
      </span>
    </li>
  );
}

/** Prioritize in-flight guidance; otherwise disclose active targets only before a partial result. */
function sessionDeleteNote(
  isDeleting: boolean,
  partial: boolean,
  active: number,
  locale: Locale
): string | null {
  if (isDeleting) return m.session_dialogs_dont_close_the_window_while_this_runs({}, { locale });
  if (partial || active === 0) return null;
  return active === 1
    ? m.session_dialogs_1_of_them_is_active({}, { locale })
    : m.session_dialogs_active_of_them_are_active({ active }, { locale });
}
