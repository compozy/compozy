import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { Copy, FolderOpen, RotateCw, Scaling } from "@compozy/ui/icons";

import { Button, MonoId, Pill, Time, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { TerminalErrorHandoff } from "./terminal-error-handoff";
import { terminalExitCopy } from "../lib/terminal-copy";
import type { TerminalDirectoryActions } from "../lib/terminal-window-actions";
import type { TerminalExitNotice, TerminalInfo } from "../types";

export interface TerminalExitBarProps {
  exit: TerminalExitNotice;
  terminal: TerminalInfo;
  /** How long the screen stays readable, already phrased. */
  retentionNote?: string;
  directory?: TerminalDirectoryActions;
}

/**
 * How the run ended, pinned under the grid.
 *
 * Only zero earns colour: a non-zero code is information, not an emergency, and
 * a cause the daemon could not verify renders as unknown rather than as an
 * invented code.
 */
export function TerminalExitBar({
  exit,
  terminal,
  retentionNote,
  directory,
}: TerminalExitBarProps) {
  const locale = useLocale();

  const copy = terminalExitCopy(exit, locale);
  return (
    <div
      className="flex min-h-8 flex-none flex-wrap items-center gap-x-2.5 gap-y-1 py-1 border-line border-t bg-terminal-bg px-3.5 text-eyebrow text-subtle"
      data-testid="terminal-exit-bar"
      role="status"
    >
      <Pill form="plain" size="xs" tone={copy.tone === "success" ? "success" : "neutral"}>
        <Pill.Dot />
        {copy.label}
      </Pill>
      <MonoId size="sm" value={copy.code} />
      {copy.note ? <span>{copy.note}</span> : null}
      {retentionNote ? <span>{retentionNote}</span> : null}
      {terminal.exit?.at ? (
        <Time className="ml-auto font-mono text-eyebrow text-faint" iso={terminal.exit.at} />
      ) : null}
      <TerminalErrorHandoff
        code={exit.code}
        profile={terminal.profile_name}
        terminalId={terminal.id}
        command={terminal.shell}
      />
      {directory ? <ExitActions directory={directory} /> : null}
    </div>
  );
}

function ExitActions({ directory }: { directory: TerminalDirectoryActions }) {
  const locale = useLocale();
  const copy = m.terminal_copy_directory({}, { locale });
  const open = m.terminal_open_in_files({}, { locale });
  return (
    <div className="flex items-center gap-0.5">
      {directory.cwd ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                type="button"
                aria-label={copy}
                variant="quiet"
                size="icon-sm"
                onClick={directory.onCopy}
              />
            }
          >
            <Copy aria-hidden="true" />
          </TooltipTrigger>
          <TooltipContent>{copy}</TooltipContent>
        </Tooltip>
      ) : null}
      {directory.onOpen ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                type="button"
                aria-label={open}
                variant="quiet"
                size="icon-sm"
                onClick={directory.onOpen}
              />
            }
          >
            <FolderOpen aria-hidden="true" />
          </TooltipTrigger>
          <TooltipContent>{open}</TooltipContent>
        </Tooltip>
      ) : null}
      {directory.onRestart ? (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button type="button" variant="secondary" size="sm" onClick={directory.onRestart} />
            }
          >
            <RotateCw aria-hidden="true" />
            {m.terminal_restart_shell({}, { locale })}
          </TooltipTrigger>
          <TooltipContent>{m.terminal_restart_shell_description({}, { locale })}</TooltipContent>
        </Tooltip>
      ) : null}
    </div>
  );
}

export interface TerminalSizeVoteBarProps {
  cols: number;
  rows: number;
}

/**
 * Why the grid is the size it is, said only while it can surprise.
 *
 * The daemon sizes a shared terminal to the smallest window among people who
 * can type, so with several viewers the number on screen is frequently not the
 * one this window proposed. The bar renders machine truth demoted to micro
 * mono — the daemon never names whose window won, so neither does this line.
 */
export function TerminalSizeVoteBar({ cols, rows }: TerminalSizeVoteBarProps) {
  const locale = useLocale();

  return (
    <div
      className="flex min-h-8 flex-none items-center gap-1.25 border-line border-t bg-terminal-bg px-3.5 font-mono text-micro text-subtle"
      data-testid="terminal-size-vote"
    >
      <Scaling aria-hidden="true" className="size-3 shrink-0" />
      <span>
        {m.terminal_sized_to_the_smallest_window_that_can_type({}, { locale })} {cols}×{rows}
      </span>
    </div>
  );
}
