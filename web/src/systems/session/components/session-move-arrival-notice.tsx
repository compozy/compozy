import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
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

import { sessionMoveArrivalKey } from "../lib/session-move-arrival";
import { ComputerPlatformIcon } from "@/systems/computers/components/computer-platform-icon";

import type {
  SessionMoveArrivalLine,
  SessionMoveCapture,
  SessionMoveComputer,
  SessionMoveWriter,
} from "../lib/session-move-view";

export type { SessionMoveArrivalLine } from "../lib/session-move-view";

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
  const locale = useLocale();

  switch (line.kind) {
    case "derived-branch":
      return (
        <Marker data-line={line.kind} icon={<GitBranch />} tone="info">
          {m.session_moves_the_branch_is({}, { locale })} <b>{line.derived}</b>{" "}
          {m.session_moves_on({}, { locale })} {target}
          {m.session_moves_because({}, { locale })} <b>{line.branch}</b>{" "}
          {m.session_moves_is_checked_out_in_the_project_root_there({}, { locale })}
        </Marker>
      );
    case "setup-failed":
      return (
        <Marker data-line={line.kind} icon={<TriangleAlert />} role="status" tone="warning">
          <b>
            {m.session_moves_setup_failed_on({}, { locale })} {target}:
          </b>{" "}
          {line.error} {m.session_moves_the_session_still_works_and_the_agent_knows({}, { locale })}
        </Marker>
      );
    case "runtime-fallback":
      return (
        <Marker data-line={line.kind} icon={<Info />}>
          {m.session_moves_model({}, { locale })} <b>{line.model}</b>{" "}
          {m.session_moves_is_not_available_on({}, { locale })} {target}
          {m.session_moves_using({}, { locale })} <b>{line.fallback}</b>.
        </Marker>
      );
    case "pull-request":
      return line.watched ? (
        <Marker data-line={line.kind} icon={<GitPullRequest />}>
          <b>{line.label}</b> {m.session_moves_is_watched_again_on({}, { locale })} {target}.
        </Marker>
      ) : (
        <Marker data-line={line.kind} icon={<TriangleAlert />} tone="warning">
          {m.session_moves_couldnt_watch({}, { locale })} <b>{line.label}</b>{" "}
          {m.session_moves_on({}, { locale })} {target}.
        </Marker>
      );
    case "monitors-cancelled": {
      const pronoun =
        line.names.length === 1
          ? m.session_moves_it({}, { locale })
          : m.session_moves_them({}, { locale });
      return (
        <Marker data-line={line.kind} icon={<Info />}>
          {m.session_moves_cancelled({}, { locale })} {line.names.join(", ")}
          {m.session_moves_the_agent_can_create({}, { locale })} {pronoun}{" "}
          {m.session_moves_again({}, { locale })}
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
  const locale = useLocale();

  const derived = lines.find(line => line.kind === "derived-branch");
  const branch = derived?.kind === "derived-branch" ? derived.derived : capture.branch;
  const attention = lines.filter(line => line.kind === "setup-failed");
  const rest = lines.filter(line => line.kind !== "setup-failed");
  return (
    <div
      aria-label={m.session_moves_arrived_on_target({ target }, { locale })}
      className="flex flex-col gap-1"
      data-testid="session-move-arrival-notice"
      role="group"
    >
      {attention.map(line => (
        <ArrivalLine key={sessionMoveArrivalKey(line)} line={line} target={target} />
      ))}
      <Marker icon={<FolderGit2 />}>
        {m.session_moves_working_in({}, { locale })} <b>{cwd}</b>{" "}
        {m.session_moves_on({}, { locale })} <b>{branch}</b>.{" "}
        {plural(
          capture.unpushedCommits,
          m.session_moves_unpushed_commit({}, { locale }),
          m.session_moves_unpushed_commits({}, { locale })
        )}{" "}
        {m.session_moves_and({}, { locale })}{" "}
        {plural(
          capture.changedFiles,
          m.session_moves_uncommitted_file({}, { locale }),
          m.session_moves_uncommitted_files({}, { locale })
        )}{" "}
        {m.session_moves_came_along_from({}, { locale })} {source}
        {m.session_moves_ignored_files_such_as_env_did_not({}, { locale })}
      </Marker>
      {rest.map(line => (
        <ArrivalLine key={sessionMoveArrivalKey(line)} line={line} target={target} />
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
  const locale = useLocale();

  const timing = [whenLabel, durationLabel].filter(Boolean).join(" · ");
  const hasCommits = capture.unpushedCommits > 0;
  const hasFiles = capture.changedFiles > 0;
  const changeParts = [
    hasCommits
      ? plural(
          capture.unpushedCommits,
          m.session_moves_commit({}, { locale }),
          m.session_moves_commits({}, { locale })
        )
      : null,
    hasFiles
      ? plural(
          capture.changedFiles,
          m.session_moves_file({}, { locale }),
          m.session_moves_files({}, { locale })
        )
      : null,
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
          <span className="truncate font-medium text-fg">
            {m.session_moves_moved_from({}, { locale })} {source}
          </span>
        )}
        {timing ? (
          <span className="shrink-0 font-mono text-meta text-subtle tabular-nums">{timing}</span>
        ) : null}
      </div>

      <dl className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-2 px-3.5 py-3">
        <dt className="text-meta text-subtle">{m.session_moves_branch({}, { locale })}</dt>
        <dd className="flex min-w-0 items-center gap-1.5 font-mono text-mono-id text-fg">
          <GitBranch aria-hidden="true" className="size-3 shrink-0 text-subtle" />
          <span className="truncate">{capture.branch}</span>
        </dd>

        <dt className="text-meta text-subtle">{m.session_moves_changes({}, { locale })}</dt>
        <dd className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 text-fg-2 tabular-nums">
          <span>
            {changeParts.length > 0
              ? changeParts.join(" · ")
              : m.session_moves_clean_tree({}, { locale })}
          </span>
          {hasFiles && capture.additions !== undefined && capture.deletions !== undefined ? (
            <span className="font-mono text-mono-id">
              <span className="text-success">+{capture.additions}</span>{" "}
              <span className="text-destructive">−{capture.deletions}</span>
            </span>
          ) : null}
        </dd>

        <dt className="text-meta text-subtle">{m.session_moves_copied({}, { locale })}</dt>
        <dd className="flex items-center gap-1.5 text-fg-2 tabular-nums">
          <span>{capture.sizeLabel}</span>
          <HelpTip label={m.session_moves_what_was_excluded({}, { locale })}>
            {m.session_moves_ignored_files_such_as({}, { locale })}{" "}
            <code className="font-mono text-mono-id">.env</code>{" "}
            {m.session_moves_were_not_copied({}, { locale })}
          </HelpTip>
        </dd>
      </dl>

      {stopped.length > 0 ? (
        <div className="flex flex-col gap-2 border-t border-line-soft px-3.5 py-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="text-meta font-medium text-subtle">
              {m.session_moves_stopped_on({}, { locale })} {source}
            </span>
            <HelpTip label={m.session_moves_about_stopped_processes({}, { locale })}>
              {stopped.length === 1
                ? m.session_moves_it_does_not_start_here_automatically_run_it({}, { locale })
                : m.session_moves_they_do_not_start_here_automatically_run_them({}, { locale })}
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
            {m.session_moves_open_copy_on({}, { locale })} {source}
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
