import type { SessionMoveCapture } from "@compozy/client-core/transcript";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
/**
 * Shared blocks for the move dialog and agent card: section header with optional (?) HelpTip,
 * from → to route bar, single-line ledger, writer rows, writers-changed alert, split priority
 * notes, and collapsed message disclosure.
 */
import {
  ArrowRight,
  ChevronRight,
  Clock,
  Cpu,
  FolderGit2,
  GitBranch,
  GitPullRequest,
  Info,
  SquareTerminal,
  TriangleAlert,
} from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Eyebrow,
  HelpTip,
  Pill,
  Textarea,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import {
  sessionMoveNoteText,
  type SessionMoveComputer,
  type SessionMoveNote,
  type SessionMoveWriter,
  type SessionMoveWritersNotice,
} from "../lib/session-move-view";

/** A titled flat section inside the dialog or card, with optional (?) explanatory tooltip. */
export function SessionMoveSection({
  label,
  helpLabel,
  helpContent,
  trailing,
  children,
  className,
  "data-testid": testId,
}: {
  label: ReactNode;
  helpLabel?: string;
  helpContent?: ReactNode;
  trailing?: ReactNode;
  children: ReactNode;
  className?: string;
  "data-testid"?: string;
}) {
  return (
    <section className={cn("flex flex-col gap-2", className)} data-testid={testId}>
      <div className="flex items-center gap-1.5">
        <Eyebrow className="text-subtle">{label}</Eyebrow>
        {helpContent && helpLabel ? (
          <HelpTip label={helpLabel} side="top">
            {helpContent}
          </HelpTip>
        ) : null}
        {trailing ? <span className="ms-auto flex items-center">{trailing}</span> : null}
      </div>
      {children}
    </section>
  );
}

function ComputerName({ computer, muted }: { computer: SessionMoveComputer; muted?: boolean }) {
  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center gap-1.5",
        muted ? "text-muted-foreground" : "font-medium text-fg"
      )}
    >
      <ComputerPlatformIcon
        className="size-3.5 shrink-0"
        iconKind={computer.iconKind}
        platform={computer.platform}
        size="sm"
        tone="muted"
      />
      <span className="truncate">{computer.name}</span>
    </span>
  );
}

/** Read-only "MacBook → devbox" route bar for progress, failed, and review phases. */
export function SessionMoveRoute({
  source,
  target,
}: {
  source: SessionMoveComputer;
  target: SessionMoveComputer | null;
}) {
  const locale = useLocale();

  if (!target) return null;
  return (
    <p
      className="flex min-w-0 items-center gap-2.5 rounded-md border border-line-soft bg-sunken px-3 py-2 text-small-body"
      data-testid="session-move-route"
    >
      <ComputerName computer={source} muted />
      <ArrowRight
        aria-label={m.session_moves_to({}, { locale })}
        className="size-3.5 shrink-0 text-faint"
      />
      <ComputerName computer={target} />
    </p>
  );
}

/** One compact ledger line: branch, unpushed commits, uncommitted files with diff stat, and size. */
export function SessionMoveLedger({ capture }: { capture: SessionMoveCapture }) {
  const locale = useLocale();

  const dot = (
    <span aria-hidden="true" className="text-faint">
      ·
    </span>
  );
  return (
    <p
      className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-small-body text-fg-2"
      data-testid="session-move-ledger"
    >
      <span className="inline-flex min-w-0 items-center gap-1.5">
        <GitBranch aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <code className="wrap-anywhere rounded-sm bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-fg">
          {capture.branch}
        </code>
      </span>
      {dot}
      <span>
        {capture.unpushedCommits}{" "}
        {capture.unpushedCommits === 1
          ? m.session_moves_commit({}, { locale })
          : m.session_moves_commits({}, { locale })}
      </span>
      {dot}
      <span className="inline-flex items-center gap-1.5">
        {capture.changedFiles}{" "}
        {capture.changedFiles === 1
          ? m.session_moves_file({}, { locale })
          : m.session_moves_files({}, { locale })}
        {capture.additions !== undefined && capture.deletions !== undefined ? (
          <span className="font-mono text-mono-id tabular-nums">
            <span className="text-success">+{capture.additions}</span>{" "}
            <span className="text-destructive">−{capture.deletions}</span>
          </span>
        ) : null}
      </span>
      {dot}
      <span className="font-mono text-mono-id text-muted-foreground tabular-nums">
        {capture.sizeLabel}
      </span>
    </p>
  );
}

/** The processes and terminals that stop before the copy. New ones carry a "New" Pill next to the name (Q21). */
export function SessionMoveWriterList({ writers }: { writers: readonly SessionMoveWriter[] }) {
  const locale = useLocale();

  return (
    <ul
      className="divide-y divide-line-soft overflow-hidden rounded-md border border-line-soft bg-sunken/50"
      data-testid="session-move-writers"
    >
      {writers.map(writer => {
        const Icon = writer.kind === "terminal" ? SquareTerminal : Cpu;
        return (
          <li
            className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-1 px-3 py-2 text-small-body"
            key={writer.id}
          >
            <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span className="min-w-0 wrap-anywhere font-medium text-fg">{writer.name}</span>
            {writer.isNew ? (
              <Pill className="shrink-0" form="tint" size="sm" tone="warning">
                {m.session_moves_new({}, { locale })}
              </Pill>
            ) : null}
            <code className="ms-auto min-w-0 wrap-anywhere font-mono text-mono-id text-muted-foreground">
              {writer.command}
            </code>
          </li>
        );
      })}
    </ul>
  );
}

/**
 * Shared Q21 writers-changed review block used identically by the dialog and agent card. New
 * writers carry a "New" pill. Nothing stops until the operator confirms the list again.
 */
export function SessionMoveWritersReview({
  writers,
  notice = "changed",
}: {
  writers: readonly SessionMoveWriter[];
  notice?: SessionMoveWritersNotice;
}) {
  const locale = useLocale();

  const again = notice === "changed-again";
  return (
    <div
      className="flex flex-col gap-3"
      data-notice={notice}
      data-testid="session-move-writers-review"
    >
      <Alert role="status" variant="warning">
        <TriangleAlert aria-hidden="true" />
        <AlertTitle>
          {again
            ? m.session_moves_the_running_processes_changed_again_review_them_again({}, { locale })
            : m.session_moves_the_running_processes_changed({}, { locale })}
        </AlertTitle>
        <AlertDescription>
          {m.session_moves_nothing_has_stopped_yet_these_stop_before_the({}, { locale })}
        </AlertDescription>
      </Alert>
      <SessionMoveWriterList writers={writers} />
    </div>
  );
}

const HEADSUP_KINDS = new Set<SessionMoveNote["kind"]>([
  "ignored-deleted",
  "derived-branch",
  "clone",
  "runtime-fallback",
  "after-turn",
  "checkout-keeps-changes",
]);

/** High-priority decision callouts rendered immediately under the destination, above the fold. */
export function SessionMoveHeadsUp({
  notes,
  sourceName,
  targetName,
}: {
  notes: readonly SessionMoveNote[];
  sourceName: string;
  targetName: string;
}) {
  const locale = useLocale();

  const items = notes.filter(note => HEADSUP_KINDS.has(note.kind));
  if (items.length === 0) return null;
  return (
    <div className="flex flex-col gap-2" data-testid="session-move-headsup">
      {items.map(note => {
        if (note.kind === "ignored-deleted") {
          return (
            <Alert data-note={note.kind} key={note.kind} role="status" variant="warning">
              <TriangleAlert aria-hidden="true" />
              <AlertDescription className="text-fg">
                {sessionMoveNoteText(note, sourceName, targetName, locale)}
              </AlertDescription>
            </Alert>
          );
        }
        if (note.kind === "derived-branch") {
          return (
            <div
              className="flex items-center gap-2 rounded-md border border-line-soft bg-sunken/60 px-3 py-2 text-small-body text-fg-2"
              data-note={note.kind}
              key={note.kind}
            >
              <GitBranch aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
              <span className="min-w-0 flex-1 wrap-anywhere">
                {m.session_moves_continues_on({}, { locale })}{" "}
                <code className="rounded-sm bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-fg">
                  {note.derived}
                </code>
              </span>
              <HelpTip
                label={m.session_moves_why_the_branch_name_changes({}, { locale })}
                side="top"
              >
                {sessionMoveNoteText(note, sourceName, targetName, locale)}
              </HelpTip>
            </div>
          );
        }
        if (note.kind === "clone") {
          return (
            <div
              className="flex items-start gap-2 rounded-md border border-line-soft bg-sunken/60 px-3 py-2 text-small-body text-fg-2"
              data-note={note.kind}
              key={note.kind}
            >
              <FolderGit2 aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
              <span className="min-w-0 flex-1">
                {m.session_moves_clones({}, { locale })}{" "}
                <code className="font-mono text-mono-id text-fg">{note.originUrl}</code>{" "}
                {m.session_moves_into({}, { locale })}{" "}
                <code className="font-mono text-mono-id text-fg">{note.path}</code>
              </span>
            </div>
          );
        }
        if (note.kind === "after-turn") {
          return (
            <div
              className="flex items-center gap-2 rounded-md bg-info-tint px-3 py-2 text-small-body text-fg-2"
              data-note={note.kind}
              key={note.kind}
            >
              <Clock aria-hidden="true" className="size-3.5 shrink-0 text-info" />
              <span>{m.session_moves_moves_after_this_turn_finishes({}, { locale })}</span>
              <HelpTip
                label={m.session_moves_about_moving_during_a_turn({}, { locale })}
                side="top"
              >
                {sessionMoveNoteText(note, sourceName, targetName, locale)}{" "}
                {m.session_moves_sending_another_message_cancels_the_pending_move({}, { locale })}
              </HelpTip>
            </div>
          );
        }
        return (
          <div
            className="flex items-start gap-2 text-small-body text-muted-foreground"
            data-note={note.kind}
            key={note.kind}
          >
            <Info aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-subtle" />
            <span className="min-w-0">
              {sessionMoveNoteText(note, sourceName, targetName, locale)}
            </span>
          </div>
        );
      })}
    </div>
  );
}

/** Quiet secondary notes (PR watch, cancelled monitors) tucked under the transfer summary. */
export function SessionMoveNotes({
  notes,
  sourceName,
  targetName,
}: {
  notes: readonly SessionMoveNote[];
  sourceName: string;
  targetName: string;
}) {
  const locale = useLocale();

  // EC-7: the dialog says before confirm that ignored files are not copied, so this note stays
  // visible instead of inside a help tip.
  const quiet = notes.filter(
    note =>
      note.kind === "ignored-not-copied" ||
      note.kind === "pull-request" ||
      note.kind === "monitors-cancelled"
  );
  if (quiet.length === 0) return null;
  return (
    <ul className="flex flex-col gap-1.5" data-testid="session-move-notes">
      {quiet.map(note => {
        const Icon = note.kind === "pull-request" ? GitPullRequest : Info;
        return (
          <li
            className="flex items-center gap-2 text-meta text-muted-foreground"
            data-note={note.kind}
            key={note.kind}
          >
            <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span className="min-w-0 wrap-anywhere">
              {sessionMoveNoteText(note, sourceName, targetName, locale)}
            </span>
          </li>
        );
      })}
    </ul>
  );
}

/** "Add a message for the agent", collapsed until the operator opens it. */
export function SessionMoveMessageField({
  value,
  onChange,
  defaultOpen = false,
  disabled = false,
}: {
  value: string;
  onChange: (value: string) => void;
  defaultOpen?: boolean;
  disabled?: boolean;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(defaultOpen || value !== "");
  return (
    <Collapsible className="flex flex-col gap-2" onOpenChange={setOpen} open={open}>
      <CollapsibleTrigger
        render={
          <Button
            className="-ms-1.75 w-fit gap-1.5 px-1.5 text-muted-foreground"
            size="sm"
            type="button"
            variant="ghost"
          />
        }
      >
        <ChevronRight
          aria-hidden="true"
          className={cn("size-3.5 transition-transform duration-base", open && "rotate-90")}
        />
        {m.session_moves_add_a_message_for_the_agent({}, { locale })}
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Textarea
          aria-label={m.session_moves_message_for_the_agent({}, { locale })}
          className="min-h-20"
          disabled={disabled}
          onChange={event => onChange(event.target.value)}
          placeholder={m.session_moves_run_the_full_e2e_suite_and_report_failures({}, { locale })}
          value={value}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}
