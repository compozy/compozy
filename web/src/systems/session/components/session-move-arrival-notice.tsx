/**
 * The arrival on the target, as the operator reads it: the facts the agent's arrival notice
 * carries (ADR-005 §6), one transcript marker each, and the divider's detail card with what came
 * along and what stopped on the source.
 */
import {
  ArrowRight,
  CircleStop,
  FolderGit2,
  GitBranch,
  GitPullRequest,
  Info,
  TriangleAlert,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, HelpTip, Marker } from "@compozy/ui";

import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import type {
  SessionMoveCapture,
  SessionMoveComputer,
  SessionMoveWriter,
} from "../lib/session-move-view";

/** A notice line that applies only to this arrival. */
export type SessionMoveArrivalLine =
  | { kind: "derived-branch"; branch: string; derived: string }
  | { kind: "setup-failed"; error: string }
  | { kind: "runtime-fallback"; model: string; fallback: string }
  | { kind: "pull-request"; label: string; watched: boolean }
  | { kind: "monitors-cancelled"; names: readonly string[] };

export interface SessionMoveArrivalNoticeProps {
  /** The computer the session left, for example "MacBook". */
  source: string;
  /** The computer it runs on now, for example "devbox". */
  target: string;
  /** The project folder on the target. */
  cwd: string;
  capture: SessionMoveCapture;
  lines?: readonly SessionMoveArrivalLine[];
}

function plural(count: number, one: string, many: string): string {
  return `${count} ${count === 1 ? one : many}`;
}

function ArrivalLine({ line, target }: { line: SessionMoveArrivalLine; target: string }) {
  switch (line.kind) {
    case "derived-branch":
      return (
        <Marker data-line={line.kind} icon={<GitBranch />} tone="info">
          The branch is <b>{line.derived}</b> on {target}, because <b>{line.branch}</b> is checked
          out in the project root there.
        </Marker>
      );
    case "setup-failed":
      return (
        <Marker data-line={line.kind} icon={<TriangleAlert />} role="status" tone="warning">
          <b>Setup failed on {target}:</b> {line.error} The session still works, and the agent
          knows.
        </Marker>
      );
    case "runtime-fallback":
      return (
        <Marker data-line={line.kind} icon={<Info />}>
          Model <b>{line.model}</b> is not available on {target}. Using <b>{line.fallback}</b>.
        </Marker>
      );
    case "pull-request":
      return line.watched ? (
        <Marker data-line={line.kind} icon={<GitPullRequest />}>
          <b>{line.label}</b> is watched again on {target}.
        </Marker>
      ) : (
        <Marker data-line={line.kind} icon={<TriangleAlert />} tone="warning">
          Couldn't watch <b>{line.label}</b> on {target}.
        </Marker>
      );
    case "monitors-cancelled": {
      const pronoun = line.names.length === 1 ? "it" : "them";
      return (
        <Marker data-line={line.kind} icon={<Info />}>
          Cancelled: {line.names.join(", ")}. The agent can create {pronoun} again.
        </Marker>
      );
    }
  }
}

/**
 * The facts the agent was told on arrival, under the move divider: where it works now, what
 * came along, and each line that applies (derived branch, setup failure, model fallback, pull
 * request watch). Warnings carry their tone on the glyph only.
 */
export function SessionMoveArrivalNotice({
  source,
  target,
  cwd,
  capture,
  lines = [],
}: SessionMoveArrivalNoticeProps) {
  const derived = lines.find(line => line.kind === "derived-branch");
  const branch = derived?.kind === "derived-branch" ? derived.derived : capture.branch;
  const attention = lines.filter(line => line.kind === "setup-failed");
  const rest = lines.filter(line => line.kind !== "setup-failed");
  return (
    <div
      aria-label={`Arrived on ${target}`}
      className="flex flex-col gap-1"
      data-testid="session-move-arrival-notice"
      role="group"
    >
      {attention.map(line => (
        <ArrivalLine key={line.kind} line={line} target={target} />
      ))}
      <Marker icon={<FolderGit2 />}>
        Working in <b>{cwd}</b> on <b>{branch}</b>.{" "}
        {plural(capture.unpushedCommits, "unpushed commit", "unpushed commits")} and{" "}
        {plural(capture.changedFiles, "uncommitted file", "uncommitted files")} came along from{" "}
        {source}. Ignored files such as .env did not.
      </Marker>
      {rest.map(line => (
        <ArrivalLine key={line.kind} line={line} target={target} />
      ))}
    </div>
  );
}

export interface SessionMoveArrivalDetailProps {
  source: string;
  capture: SessionMoveCapture;
  /** Processes and terminals that stopped on the source before the copy. */
  stopped: readonly SessionMoveWriter[];
  /** Optional structured endpoints for the header route strip. */
  from?: SessionMoveComputer;
  to?: SessionMoveComputer;
  /** Compact completion time, for example "22:41". */
  whenLabel?: string;
  /** Compact move duration, for example "4.7 s". */
  durationLabel?: string;
  /** Optional jump back to the archived source copy. */
  onOpenSource?: () => void;
  /** Fallback quiet closing line when `whenLabel` and `durationLabel` are omitted. */
  footnote?: ReactNode;
}

function DetailComputer({ computer }: { computer: SessionMoveComputer }) {
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5 text-small-body font-medium text-fg">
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

/**
 * Structured hover card for the move divider: a compact route header with timestamp, a two-column
 * ledger of what moved, an optional stopped-processes band with contextual HelpTip, and a quiet
 * footer link back to the source copy.
 */
export function SessionMoveArrivalDetail({
  source,
  capture,
  stopped,
  from,
  to,
  whenLabel,
  durationLabel,
  onOpenSource,
  footnote,
}: SessionMoveArrivalDetailProps) {
  const timing = [whenLabel, durationLabel].filter(Boolean).join(" · ");
  const hasCommits = capture.unpushedCommits > 0;
  const hasFiles = capture.changedFiles > 0;
  const changeParts = [
    hasCommits ? plural(capture.unpushedCommits, "commit", "commits") : null,
    hasFiles ? plural(capture.changedFiles, "file", "files") : null,
  ].filter(Boolean);

  return (
    <div className="flex flex-col text-small-body" data-testid="session-move-arrival-detail">
      <div className="flex items-center justify-between gap-3 border-b border-line-soft bg-sunken/40 px-3.5 py-2.5">
        {from && to ? (
          <div className="flex min-w-0 items-center gap-1.5">
            <DetailComputer computer={from} />
            <ArrowRight aria-hidden="true" className="size-3 shrink-0 text-faint" />
            <DetailComputer computer={to} />
          </div>
        ) : (
          <span className="truncate font-medium text-fg">Moved from {source}</span>
        )}
        {timing ? (
          <span className="shrink-0 font-mono text-meta text-subtle tabular-nums">{timing}</span>
        ) : null}
      </div>

      <dl className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-2 px-3.5 py-3">
        <dt className="text-meta text-subtle">Branch</dt>
        <dd className="flex min-w-0 items-center gap-1.5 font-mono text-mono-id text-fg">
          <GitBranch aria-hidden="true" className="size-3 shrink-0 text-subtle" />
          <span className="truncate">{capture.branch}</span>
        </dd>

        <dt className="text-meta text-subtle">Changes</dt>
        <dd className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 text-fg-2 tabular-nums">
          <span>{changeParts.length > 0 ? changeParts.join(" · ") : "Clean tree"}</span>
          {hasFiles ? (
            <span className="font-mono text-mono-id">
              <span className="text-success">+{capture.additions}</span>{" "}
              <span className="text-destructive">−{capture.deletions}</span>
            </span>
          ) : null}
        </dd>

        <dt className="text-meta text-subtle">Copied</dt>
        <dd className="flex items-center gap-1.5 text-fg-2 tabular-nums">
          <span>{capture.sizeLabel}</span>
          <HelpTip label="What was excluded">
            Ignored files such as <code className="font-mono text-mono-id">.env</code> were not
            copied.
          </HelpTip>
        </dd>
      </dl>

      {stopped.length > 0 ? (
        <div className="flex flex-col gap-2 border-t border-line-soft px-3.5 py-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="text-meta font-medium text-subtle">Stopped on {source}</span>
            <HelpTip label="About stopped processes">
              {stopped.length === 1
                ? "It does not start here automatically. Run it again when you need it."
                : "They do not start here automatically. Run them again when you need them."}
            </HelpTip>
          </div>
          <ul className="flex flex-col gap-1.5">
            {stopped.map(writer => (
              <li className="flex min-w-0 items-center gap-2 text-meta" key={writer.id}>
                <CircleStop aria-hidden="true" className="size-3 shrink-0 text-subtle" />
                <span className="truncate font-medium text-fg-2">{writer.name}</span>
                {writer.command ? (
                  <code className="ml-auto max-w-[14ch] truncate font-mono text-mono-id text-subtle">
                    {writer.command}
                  </code>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {onOpenSource ? (
        <div className="flex items-center justify-between border-t border-line-soft bg-sunken/30 px-3.5 py-2">
          <Button
            className="h-auto gap-1 px-0 text-meta text-muted-foreground hover:text-fg"
            onClick={onOpenSource}
            size="xs"
            type="button"
            variant="link"
          >
            Open copy on {source}
            <ArrowRight aria-hidden="true" className="size-3" />
          </Button>
        </div>
      ) : !timing && footnote ? (
        <div className="border-t border-line-soft bg-sunken/30 px-3.5 py-2 text-meta text-subtle">
          {footnote}
        </div>
      ) : null}
    </div>
  );
}
