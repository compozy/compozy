import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Plus } from "@compozy/ui/icons";

import { TerminalListRow, type SessionTerminal } from "@/systems/terminal/parts";

import { ComposerPopoverRowsSkeleton } from "./composer-popover-rows-skeleton";

export interface SessionTerminalListRow {
  row: SessionTerminal;
  /** The agent that opened the terminal, when it is not the session's own. */
  detail?: string;
  /** The terminal is on screen. */
  current: boolean;
}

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
  onCreate?: () => void;
  /** Offered when two or more shells sit idle. */
  onCloseIdle?: () => void;
  /** Offered while a terminal of the session is on screen. */
  onHide?: () => void;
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
  onCreate,
  onCloseIdle,
  onHide,
}: SessionTerminalListProps) {
  const locale = useLocale();
  const label = m.session_work_terminal_list({}, { locale });
  return (
    <>
      {status === "loading" ? (
        <ComposerPopoverRowsSkeleton
          count={2}
          label={m.session_work_terminal_loading({}, { locale })}
          metaWidths={["w-16", "w-20"]}
          rowClassName="flex min-h-8 items-center gap-2 px-2 py-1"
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
        <ul aria-label={label} className="flex max-h-80 flex-col overflow-y-auto">
          {rows.map(({ row, detail, current }) => (
            <TerminalListRow
              key={row.terminal.id}
              current={current}
              detail={detail}
              onOpen={() => onOpen(row.terminal.id)}
              onStop={onStop && row.state !== "exited" ? () => onStop(row) : undefined}
              row={row}
              stopping={stopping.has(row.terminal.id)}
            />
          ))}
        </ul>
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
