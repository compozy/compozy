import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { cn, CommandGroup, CommandItem, StateGlyph, TreeBranch, TreeBranchNode } from "@compozy/ui";
import { ChevronRight } from "@compozy/ui/icons";
import { useId, type ComponentProps, type ReactNode } from "react";

import { TerminalListRowLabel, type SessionTerminal, type TerminalInfo } from "@/systems/terminal";

import { terminalLauncherAttachValue } from "../lib/terminal-launcher-model";
import {
  TERMINAL_LAUNCHER_IDLE_VALUE,
  type TerminalLauncherSections,
} from "../lib/terminal-launcher-terminals";

export interface TerminalLauncherTerminalsProps {
  sections: TerminalLauncherSections;
  /** A search lists the idle terminals it finds instead of folding them. */
  searching: boolean;
  idleOpen: boolean;
  onToggleIdle: () => void;
  onAttach: (terminal: TerminalInfo) => void;
  /** The title of a session, or its project while the session is not loaded. */
  sessionTitleOf: (sessionId: string, workspaceId: string) => string;
  /** Where a terminal is, below a heading that already names its session. */
  placeOf: (row: SessionTerminal) => string | undefined;
  /** Where a terminal is, in a part that mixes sessions. */
  detailOf: (row: SessionTerminal) => string | undefined;
  /** The new terminals. They stay above the ones that need nothing, however many run. */
  children?: ReactNode;
}

/**
 * The live terminals of the launcher: the ones with a question, then, below the new terminals, the
 * ones that run a program under their session, and the idle ones behind one row.
 */
export function TerminalLauncherTerminals({
  sections,
  searching,
  idleOpen,
  onToggleIdle,
  onAttach,
  sessionTitleOf,
  placeOf,
  detailOf,
  children,
}: TerminalLauncherTerminalsProps) {
  const locale = useLocale();
  const idPrefix = useId();
  const { input, running, idle } = sections;
  const idleLabel =
    idle.length === 1
      ? m.shell_one_idle_terminal({}, { locale })
      : m.shell_idle_terminals({ count: idle.length.toLocaleString(locale) }, { locale });
  return (
    <>
      {input.length > 0 ? (
        <CommandGroup heading={m.shell_needs_input({}, { locale })}>
          {input.map(row => (
            <TerminalLauncherRow
              detail={detailOf(row)}
              key={row.terminal.id}
              onAttach={onAttach}
              row={row}
            />
          ))}
        </CommandGroup>
      ) : null}
      {children}
      {running.length > 0 ? (
        <CommandGroup heading={m.shell_running_2({}, { locale })}>
          {running.map(group => {
            const rows = group.rows.map(row => (
              <TerminalLauncherRow
                detail={placeOf(row)}
                key={row.terminal.id}
                onAttach={onAttach}
                row={row}
              />
            ));
            // Terminals without a session need no second heading while no session is listed.
            if (group.sessionId === null && running.length === 1) return rows;
            const headingId = `${idPrefix}-${group.sessionId ?? "none"}`;
            return (
              <div aria-labelledby={headingId} key={group.sessionId ?? ""} role="group">
                <p
                  className="truncate px-2.5 pt-1.5 pb-1 text-micro text-muted-foreground"
                  id={headingId}
                >
                  <bdi>
                    {group.sessionId === null
                      ? m.shell_no_session({}, { locale })
                      : sessionTitleOf(group.sessionId, group.workspaceId)}
                  </bdi>
                </p>
                {rows}
              </div>
            );
          })}
        </CommandGroup>
      ) : null}
      {idle.length === 0 ? null : searching ? (
        <CommandGroup heading={idleLabel}>
          {idle.map(row => (
            <TerminalLauncherRow
              detail={detailOf(row)}
              key={row.terminal.id}
              onAttach={onAttach}
              row={row}
            />
          ))}
        </CommandGroup>
      ) : (
        <CommandGroup>
          <TerminalLauncherIdleRow
            branchId={`${idPrefix}-idle`}
            expanded={idleOpen}
            label={idleLabel}
            onToggle={onToggleIdle}
            rows={idle}
          />
          {idleOpen ? (
            <TreeBranch className="ms-1.25" id={`${idPrefix}-idle`}>
              {idle.map(row => (
                <TreeBranchNode
                  key={row.terminal.id}
                  render={
                    <TerminalLauncherRow detail={detailOf(row)} onAttach={onAttach} row={row} />
                  }
                />
              ))}
            </TreeBranch>
          ) : null}
        </CommandGroup>
      )}
    </>
  );
}

/** One terminal as a command row. Extra props reach the item, so a tree branch can draw on it. */
function TerminalLauncherRow({
  row,
  detail,
  onAttach,
  ...props
}: {
  row: SessionTerminal;
  detail: string | undefined;
  onAttach: (terminal: TerminalInfo) => void;
} & Omit<ComponentProps<typeof CommandItem>, "children" | "onSelect" | "value">) {
  return (
    <CommandItem
      {...props}
      data-testid={`terminal-launcher-running-${row.terminal.id}`}
      // Unregistered: cmdk selects the first row of the list when a registered one unmounts, and a
      // row that changes state moves to another part. The launcher owns the selection instead.
      forceMount
      onSelect={() => onAttach(row.terminal)}
      value={terminalLauncherAttachValue(row.terminal.id)}
    >
      {/* The 12 px mark sits on the center line of the 16 px icons of the rows below. */}
      <TerminalListRowLabel className="gap-2.5 ps-0.5" detail={detail} row={row} />
    </CommandItem>
  );
}

/** The row that folds the idle terminals. Its mark tells when a folded one needs attention. */
function TerminalLauncherIdleRow({
  rows,
  label,
  branchId,
  expanded,
  onToggle,
}: {
  rows: readonly SessionTerminal[];
  label: string;
  branchId: string;
  expanded: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  // A held row can ask or run again while it is folded.
  const asks = !expanded && rows.some(row => row.state === "input");
  const runs = !expanded && rows.some(row => row.state === "running");
  return (
    <CommandItem
      aria-controls={expanded ? branchId : undefined}
      aria-expanded={expanded}
      data-testid="terminal-launcher-idle"
      forceMount
      onSelect={onToggle}
      value={TERMINAL_LAUNCHER_IDLE_VALUE}
    >
      <span className="grid size-4 shrink-0 place-items-center">
        {asks ? (
          <StateGlyph label={m.shell_needs_input({}, { locale })} size="sm" state="attention" />
        ) : runs ? (
          <StateGlyph label={m.shell_running_2({}, { locale })} size="sm" state="running" />
        ) : (
          <StateGlyph size="sm" state="idle" />
        )}
      </span>
      <span className="min-w-0 truncate text-muted-foreground tabular-nums">{label}</span>
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "ms-auto size-3.5 text-subtle transition-transform duration-base ease-out motion-reduce:transition-none",
          expanded && "rotate-90"
        )}
      />
    </CommandItem>
  );
}
