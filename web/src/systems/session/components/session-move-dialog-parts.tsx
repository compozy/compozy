/**
 * The move dialog's quiet blocks: the two-end route, the receipt of what moves, the writers that
 * stop, the notes and the optional message. Each block is a flat section with an eyebrow, so the
 * dialog never nests a card in a card.
 */
import {
  ArrowRight,
  ChevronRight,
  Cpu,
  GitBranch,
  GitPullRequest,
  Info,
  SquareTerminal,
  TriangleAlert,
} from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Button,
  cn,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Eyebrow,
  Pill,
  Textarea,
} from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import {
  sessionMoveNoteText,
  sessionMoveNoteTone,
  type SessionMoveCapture,
  type SessionMoveComputer,
  type SessionMoveNote,
  type SessionMoveWriter,
} from "../lib/session-move-view";

/** A titled flat block inside the dialog body. */
export function SessionMoveSection({
  label,
  children,
  className,
  "data-testid": testId,
}: {
  label: ReactNode;
  children: ReactNode;
  className?: string;
  "data-testid"?: string;
}) {
  return (
    <section className={cn("flex flex-col gap-2.5", className)} data-testid={testId}>
      <Eyebrow className="text-subtle">{label}</Eyebrow>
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

/** "MacBook → devbox": where the session is and where it goes. The target reads "—" until chosen. */
export function SessionMoveRoute({
  source,
  target,
}: {
  source: SessionMoveComputer;
  target: SessionMoveComputer | null;
}) {
  return (
    <p
      className="flex min-w-0 items-center gap-2.5 text-small-body"
      data-testid="session-move-route"
    >
      <ComputerName computer={source} muted />
      <ArrowRight aria-label="to" className="size-3.5 shrink-0 text-faint" />
      {target ? <ComputerName computer={target} /> : <span className="text-faint">—</span>}
    </p>
  );
}

/** One ledger line: branch, unpushed commits, changed files with the diff stat, and size. */
export function SessionMoveLedger({ capture }: { capture: SessionMoveCapture }) {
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
        <code className="truncate rounded-sm bg-surface-2 px-1.5 py-0.5 font-mono text-mono-id text-fg">
          {capture.branch}
        </code>
      </span>
      {dot}
      <span>
        {capture.unpushedCommits} unpushed {capture.unpushedCommits === 1 ? "commit" : "commits"}
      </span>
      {dot}
      <span className="inline-flex items-center gap-1.5">
        {capture.changedFiles} uncommitted {capture.changedFiles === 1 ? "file" : "files"}
        <span className="font-mono text-mono-id tabular-nums">
          <span className="text-success">+{capture.additions}</span>{" "}
          <span className="text-destructive">−{capture.deletions}</span>
        </span>
      </span>
      {dot}
      <span className="tabular-nums text-muted-foreground">{capture.sizeLabel}</span>
    </p>
  );
}

/** The processes and terminals that stop before the copy. New ones carry a "New" mark (Q21). */
export function SessionMoveWriterList({ writers }: { writers: readonly SessionMoveWriter[] }) {
  return (
    <ul className="flex flex-col gap-2" data-testid="session-move-writers">
      {writers.map(writer => {
        const Icon = writer.name.startsWith("Terminal") ? SquareTerminal : Cpu;
        return (
          <li className="flex min-w-0 items-center gap-2.5 text-small-body" key={writer.id}>
            <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span className="shrink-0 text-fg">{writer.name}</span>
            <code className="min-w-0 truncate font-mono text-mono-id text-muted-foreground">
              {writer.command}
            </code>
            {writer.isNew ? (
              <Pill className="ml-auto shrink-0" form="plain" tone="warning">
                New
              </Pill>
            ) : null}
          </li>
        );
      })}
    </ul>
  );
}

function noteIcon(note: SessionMoveNote) {
  if (note.kind === "pull-request") return GitPullRequest;
  if (note.kind === "derived-branch") return GitBranch;
  if (sessionMoveNoteTone(note) === "warning") return TriangleAlert;
  return Info;
}

/** The notes that apply to this move, one icon and one sentence each. */
export function SessionMoveNotes({
  notes,
  sourceName,
  targetName,
}: {
  notes: readonly SessionMoveNote[];
  sourceName: string;
  targetName: string;
}) {
  if (notes.length === 0) return null;
  return (
    <ul className="flex flex-col gap-2.5" data-testid="session-move-notes">
      {notes.map(note => {
        const warning = sessionMoveNoteTone(note) === "warning";
        const Icon = noteIcon(note);
        return (
          <li
            className={cn(
              "flex items-start gap-2.5 text-small-body",
              warning
                ? "rounded-md bg-warning-tint px-3 py-2.5 text-fg"
                : "text-muted-foreground"
            )}
            data-note={note.kind}
            key={note.kind}
          >
            <Icon
              aria-hidden="true"
              className={cn("mt-0.5 size-3.5 shrink-0", warning ? "text-warning" : "text-subtle")}
            />
            <span className="min-w-0">{sessionMoveNoteText(note, sourceName, targetName)}</span>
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
  const [open, setOpen] = useState(defaultOpen || value !== "");
  return (
    <Collapsible className="flex flex-col gap-2" onOpenChange={setOpen} open={open}>
      <CollapsibleTrigger
        render={
          <Button
            className="w-fit gap-1.5 px-1 text-muted-foreground"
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
        Add a message for the agent
      </CollapsibleTrigger>
      <CollapsibleContent>
        <Textarea
          aria-label="Message for the agent"
          className="min-h-20"
          disabled={disabled}
          onChange={event => onChange(event.target.value)}
          placeholder="Run the full e2e suite and report failures."
          value={value}
        />
      </CollapsibleContent>
    </Collapsible>
  );
}
