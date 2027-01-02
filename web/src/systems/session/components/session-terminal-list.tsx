import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";
import { useEffect, useRef, useState } from "react";

import { TerminalListRow, type SessionTerminal } from "@/systems/terminal/parts";

import { ComposerPopoverRowsSkeleton } from "./composer-popover-rows-skeleton";

export interface SessionTerminalListRow {
  row: SessionTerminal;
  /** The agent that opened the terminal, when it is not the session's own. */
  detail?: string;
  /** The terminal is on screen. */
  current: boolean;
  /** Its command starts again. */
  starting?: boolean;
}

/** Ended terminals that show before the rest folds. One more row is not worth a fold. */
const VISIBLE_ENDED = 3;

export interface SessionTerminalListProps {
  rows: readonly SessionTerminalListRow[];
  status: "ready" | "loading" | "failed";
  /** Terminals whose stop is in flight. */
  stopping: ReadonlySet<string>;
  creating: boolean;
  closingIdle: boolean;
  onRetry: () => void;
  onOpen: (terminalId: string) => void;
  /** Absent in a view that can only read. */
  onStop?: (row: SessionTerminal) => void;
  onRunAgain?: (row: SessionTerminal) => void;
  onRemove?: (row: SessionTerminal) => void;
  /** Sets whether a marked command starts again after a restart. */
  onRestartableChange?: (row: SessionTerminal, restartable: boolean) => void;
  onCreate?: () => void;
  /** Offered when two or more shells sit idle. */
  onCloseIdle?: () => void;
  /** Offered while a terminal of the session is on screen. */
  onHide?: () => void;
}

type RowActions = Pick<
  SessionTerminalListProps,
  "stopping" | "onOpen" | "onStop" | "onRunAgain" | "onRemove" | "onRestartableChange"
>;

function SessionTerminalRow({
  item: { row, detail, current, starting },
  stopping,
  onOpen,
  onStop,
  onRunAgain,
  onRemove,
  onRestartableChange,
}: RowActions & { item: SessionTerminalListRow }) {
  const { terminal } = row;
  const live = row.state !== "exited";
  return (
    <TerminalListRow
      current={current}
      detail={detail}
      onOpen={() => onOpen(terminal.id)}
      onRemove={onRemove && terminal.ended ? () => onRemove(row) : undefined}
      onRestartableChange={
        onRestartableChange ? restartable => onRestartableChange(row, restartable) : undefined
      }
      onRunAgain={onRunAgain && terminal.ended?.can_run_again ? () => onRunAgain(row) : undefined}
      onStop={onStop && live ? () => onStop(row) : undefined}
      row={row}
      starting={starting}
      stopping={stopping.has(terminal.id)}
    />
  );
}

/** The live terminals, then the ended ones behind a fold when there are many. */
function SessionTerminalSections({
  rows,
  ...actions
}: RowActions & { rows: readonly SessionTerminalListRow[] }) {
  const locale = useLocale();
  const [allEnded, setAllEnded] = useState(false);
  const scrollerRef = useRef<HTMLDivElement>(null);
  const live = rows.filter(({ row }) => row.state !== "exited");
  const ended = rows.filter(({ row }) => row.state === "exited");
  const folds = ended.length > VISIBLE_ENDED + 1;
  const shownEnded = folds && !allEnded ? ended.slice(0, VISIBLE_ENDED) : ended;
  const hidden = (ended.length - VISIBLE_ENDED).toLocaleString(locale);
  const endedIds = ended.map(({ row }) => row.terminal.id).join("\n");

  // A row that leaves takes the focus with it, so the list keeps the keyboard.
  useEffect(() => {
    if (document.activeElement === document.body) scrollerRef.current?.focus();
  }, [endedIds]);

  return (
    <div
      className="flex max-h-96 flex-col overflow-y-auto outline-none"
      ref={scrollerRef}
      tabIndex={-1}
    >
      {live.length > 0 ? (
        <ul
          aria-label={m.session_work_terminal_running_list({}, { locale })}
          className="flex flex-col"
        >
          {live.map(item => (
            <SessionTerminalRow item={item} key={item.row.terminal.id} {...actions} />
          ))}
        </ul>
      ) : null}
      {ended.length > 0 ? (
        <>
          <h3 className="px-2 pt-2.5 pb-1 text-meta font-medium text-muted-foreground">
            {m.session_work_terminal_ended({}, { locale })}
          </h3>
          <ul
            aria-label={m.session_work_terminal_ended_list({}, { locale })}
            className="flex flex-col"
          >
            {shownEnded.map(item => (
              <SessionTerminalRow item={item} key={item.row.terminal.id} {...actions} />
            ))}
          </ul>
          {folds ? (
            <Button
              aria-expanded={allEnded}
              className="mx-1 self-start"
              onClick={() => setAllEnded(value => !value)}
              size="sm"
              type="button"
              variant="ghost"
            >
              {allEnded
                ? m.session_work_terminal_show_fewer({}, { locale })
                : m.session_work_terminal_show_more({ count: hidden }, { locale })}
            </Button>
          ) : null}
        </>
      ) : null}
    </div>
  );
}

/** The terminals of one session and its subagents, what needs the operator first. */
export function SessionTerminalList({
  rows,
  status,
  stopping,
  creating,
  closingIdle,
  onRetry,
  onOpen,
  onStop,
  onRunAgain,
  onRemove,
  onRestartableChange,
  onCreate,
  onCloseIdle,
  onHide,
}: SessionTerminalListProps) {
  const locale = useLocale();
  return (
    <>
      {status === "loading" ? (
        <ComposerPopoverRowsSkeleton
          count={2}
          label={m.session_work_terminal_loading({}, { locale })}
          metaWidths={["w-16", "w-20"]}
          rowClassName="flex min-h-11 items-center gap-2.5 px-2 py-1.5"
          textClassName="flex min-w-0 flex-1 items-center gap-2"
          titleWidths={["w-24", "w-32"]}
        />
      ) : null}
      {status === "failed" ? (
        <div className="flex min-h-8 items-center justify-between gap-2 ps-2" role="alert">
          <span className="text-small-body text-muted-foreground">
            {m.session_work_terminal_unavailable({}, { locale })}
          </span>
          <Button onClick={onRetry} size="sm" type="button" variant="ghost">
            {m.session_work_retry({}, { locale })}
          </Button>
        </div>
      ) : null}
      {status === "ready" && rows.length === 0 ? (
        <p className="flex min-h-8 items-center px-2 text-small-body text-muted-foreground">
          {m.session_work_terminal_empty({}, { locale })}
        </p>
      ) : null}
      {rows.length > 0 ? (
        <SessionTerminalSections
          onOpen={onOpen}
          onRemove={onRemove}
          onRestartableChange={onRestartableChange}
          onRunAgain={onRunAgain}
          onStop={onStop}
          rows={rows}
          stopping={stopping}
        />
      ) : null}
      {onCreate || onCloseIdle || onHide ? (
        <div className="flex flex-wrap items-center gap-1 border-t border-line pt-1">
          {onCreate ? (
            <Button
              className="me-auto"
              disabled={creating}
              onClick={onCreate}
              size="sm"
              type="button"
              variant="ghost"
            >
              <Plus aria-hidden="true" />
              {m.session_work_terminal_new({}, { locale })}
            </Button>
          ) : null}
          {onCloseIdle ? (
            <Button
              disabled={closingIdle}
              onClick={onCloseIdle}
              size="sm"
              type="button"
              variant="ghost"
            >
              {m.session_work_terminal_close_idle({}, { locale })}
            </Button>
          ) : null}
          {onHide ? (
            <Button className="ms-auto" onClick={onHide} size="sm" type="button" variant="ghost">
              {m.session_work_terminal_hide({}, { locale })}
            </Button>
          ) : null}
        </div>
      ) : null}
    </>
  );
}
