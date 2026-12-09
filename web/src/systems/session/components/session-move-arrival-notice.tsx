/**
 * The arrival on the target, as the operator reads it: the facts the agent's arrival notice
 * carries (ADR-005 §6), one transcript marker each, and the divider's detail card with what came
 * along and what stopped on the source.
 */
import {
  FolderGit2,
  GitBranch,
  GitPullRequest,
  Info,
  TriangleAlert,
} from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Eyebrow, Marker } from "@compozy/ui";

import type { SessionMoveCapture, SessionMoveWriter } from "../lib/session-move-view";
import { SessionMoveLedger, SessionMoveWriterList } from "./session-move-dialog-parts";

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
    case "monitors-cancelled":
      return (
        <Marker data-line={line.kind} icon={<Info />}>
          Cancelled: {line.names.join(", ")}. The agent can create them again.
        </Marker>
      );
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
  /** A quiet closing line, for example when the move finished. */
  footnote?: ReactNode;
}

/**
 * What a move carried, for the divider's hover card: the branch ledger, what stopped on the
 * source, and what stayed behind. Flat sections on the card surface, no nested cards.
 */
export function SessionMoveArrivalDetail({
  source,
  capture,
  stopped,
  footnote,
}: SessionMoveArrivalDetailProps) {
  return (
    <div className="flex flex-col gap-4" data-testid="session-move-arrival-detail">
      <section className="flex flex-col gap-2">
        <Eyebrow className="text-subtle">Came along from {source}</Eyebrow>
        <SessionMoveLedger capture={capture} />
      </section>
      {stopped.length > 0 ? (
        <section className="flex flex-col gap-2">
          <Eyebrow className="text-subtle">Stopped on {source}</Eyebrow>
          <SessionMoveWriterList writers={stopped} />
          <p className="text-small-body text-muted-foreground">
            {stopped.length === 1 ? "It does" : "They do"} not start here by itself. Run{" "}
            {stopped.length === 1 ? "it" : "them"} again when you need{" "}
            {stopped.length === 1 ? "it" : "them"}.
          </p>
        </section>
      ) : null}
      <p className="text-small-body text-muted-foreground">
        Ignored files such as .env were not copied.
      </p>
      {footnote ? <p className="text-meta text-subtle">{footnote}</p> : null}
    </div>
  );
}
