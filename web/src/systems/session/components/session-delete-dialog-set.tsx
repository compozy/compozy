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
  const note = sessionDeleteNote(isDeleting, partial, active);
  const resultsById = new Map(results.map(result => [result.id, result]));
  const targetProcessCount = processCount ?? sessionsRunningProcesses(sessions);
  const runningProcessCount = targetProcessCount + (childSessions?.includedProcessCount ?? 0);
  const processChoice =
    runningProcessCount > 0 ? sessionProcessChoiceCopy("delete", count, runningProcessCount) : null;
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
        className="flex max-h-[calc(100dvh-2rem)] max-w-md flex-col overflow-hidden"
        data-testid="delete-dialog"
        aria-busy={isDeleting}
      >
        <DialogHeader className="shrink-0">
          <DialogTitle>Delete {count} sessions</DialogTitle>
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
  return partial ? (
    <>
      <strong>
        {deleted} deleted · {failed} couldn't be deleted.
      </strong>{" "}
      {failed === 1
        ? "The one that failed is still in the list and still selected."
        : "The ones that failed are still in the list and still selected."}
    </>
  ) : (
    <>
      This permanently removes <strong>{count} sessions</strong>
      {subagentCount > 0
        ? ` (${subagentCount} of them ${subagentCount === 1 ? "a subagent" : "subagents"})`
        : null}
      , including their transcripts and history, and removes them from the session list.
      {processDescription ? ` ${processDescription}` : null}
    </>
  );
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
  const subagentResults = new Map((subagents?.results ?? []).map(result => [result.id, result]));
  const subagentRows = (subagents?.entries ?? []).slice(0, Math.max(0, 5 - sessions.length));
  return (
    <div
      role="region"
      aria-label="Deletion results"
      tabIndex={0}
      className="min-h-0 space-y-4 overflow-y-auto rounded-lg focus-visible:shadow-focus-inset focus-visible:outline-none"
    >
      <ul className="overflow-hidden rounded-lg bg-sunken py-1">
        {sessions.slice(0, 5).map(session => {
          const key = sessionRowKeyFor(session);
          return (
            <SessionDeleteResultRow key={key} session={session} result={resultsById.get(key)} />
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
        {count > 5 ? (
          <li className="px-3 py-1.5 text-micro text-subtle">and {count - 5} more</li>
        ) : null}
      </ul>
      <SessionDeleteOverflowErrors sessions={sessions.slice(5)} resultsById={resultsById} />
      {(subagents?.entries ?? []).map(entry => {
        const result = subagentResults.get(entry.key);
        return result?.status === "failed" ? (
          <p
            key={entry.key}
            role="alert"
            className="text-small-body wrap-anywhere text-destructive"
          >
            {entry.subagent.title}: Couldn't delete: {result.error}
          </p>
        ) : null;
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
  return (
    <DialogFooter className="shrink-0 flex-wrap gap-2">
      {note ? (
        <span
          className="mr-auto flex items-center gap-1.5 text-micro text-muted-foreground"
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
        deleteLabel={`Delete ${count} sessions`}
        deletingLabel={`Deleting ${Math.max(1, progressIndex + 1)} of ${count}`}
        retryLabel={`Retry ${failed}`}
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
  className,
  ...props
}: {
  session: SessionPayload;
  result?: SessionBatchResult;
} & React.ComponentProps<"li">) {
  const title = useSessionDisplayTitle(session);
  return (
    <li
      data-testid={`delete-dialog-row-${session.id}`}
      className={cn(
        "grid grid-cols-[12px_minmax(0,1fr)_auto_14px] items-center gap-x-2.5 px-3 py-1.5 text-form",
        className
      )}
      {...props}
    >
      <SessionBadgeMark badge={session.badge} waitingOn={sessionWaitingOn(session)} />
      <span className="min-w-0 wrap-anywhere">{title}</span>
      <span
        className={`text-micro ${sessionBadgeWordClass(session.badge, sessionWaitingOn(session))}`}
      >
        {sessionBadgeSignal(session.badge, sessionWaitingOn(session)).displayLabel}
      </span>
      <span className="grid size-3.5 place-items-center">
        {result?.status === "done" ? (
          <StateGlyph label="Deleted" size="sm" state="done" />
        ) : result?.status === "running" ? (
          <StateGlyph label="Deleting" size="sm" state="running" />
        ) : result?.status === "failed" ? (
          <StateGlyph label="Failed" size="sm" state="failed" />
        ) : null}
      </span>
      {result?.status === "failed" ? (
        <span className="col-start-2 col-end-5 text-micro wrap-anywhere text-destructive">
          Couldn't delete: {result.error}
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
  return (
    <li
      data-testid={`delete-dialog-subagent-${subagentId}`}
      className="grid grid-cols-[12px_minmax(0,1fr)_auto_14px] items-center gap-x-2.5 px-3 py-1.5 text-form"
    >
      <span aria-hidden="true" />
      <span className="min-w-0 wrap-anywhere">{title}</span>
      <span className="text-micro text-subtle">Subagent</span>
      <span className="grid size-3.5 place-items-center">
        {result?.status === "done" ? (
          <StateGlyph label="Deleted" size="sm" state="done" />
        ) : result?.status === "running" ? (
          <StateGlyph label="Deleting" size="sm" state="running" />
        ) : result?.status === "failed" ? (
          <StateGlyph label="Failed" size="sm" state="failed" />
        ) : null}
      </span>
    </li>
  );
}

/** Prioritize in-flight guidance; otherwise disclose active targets only before a partial result. */
function sessionDeleteNote(isDeleting: boolean, partial: boolean, active: number): string | null {
  if (isDeleting) return "Don't close the window while this runs.";
  if (partial || active === 0) return null;
  return active === 1 ? "1 of them is active." : `${active} of them are active.`;
}

/** Disclose every failed target beyond the capped preview without expanding the confirmation list. */
function SessionDeleteOverflowErrors({
  sessions,
  resultsById,
}: {
  sessions: readonly SessionPayload[];
  resultsById: ReadonlyMap<string, SessionBatchResult>;
}) {
  const titleOf = useSessionTitleOf();
  return sessions.map(session => {
    const key = sessionRowKeyFor(session);
    const result = resultsById.get(key);
    if (result?.status !== "failed") return null;
    return (
      <p key={key} role="alert" className="text-small-body wrap-anywhere text-destructive">
        {titleOf(session)}: Couldn't delete: {result.error}
      </p>
    );
  });
}
