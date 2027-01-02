/** The session's terminals after a restart: running first, then what ended, each with one menu. */
import { Ellipsis, Plus } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  StateGlyph,
  type StateGlyphState,
} from "@compozy/ui";

import { SessionTerminalsButton } from "./session-terminals-button";

export interface SessionTerminalEntry {
  id: string;
  title: string;
  state: "running" | "idle" | "ended" | "problem";
  /** The second line: that it returns, or why it ended. */
  detail: string;
  time: string;
  startsAgain?: boolean;
  /** Absent when the command cannot run again. */
  canRunAgain?: boolean;
}

const GLYPH: Record<SessionTerminalEntry["state"], { state: StateGlyphState; label: string }> = {
  running: { state: "running", label: "Running" },
  idle: { state: "idle", label: "Idle" },
  ended: { state: "stopped", label: "Ended" },
  problem: { state: "attention", label: "Did not start again" },
};

const VISIBLE_ENDED = 3;

export interface SessionTerminalsControlProps {
  entries: readonly SessionTerminalEntry[];
  defaultOpen?: boolean;
  /** Opens one row's menu at first. */
  menuFor?: string;
  onOpen: (id: string) => void;
  onRunAgain: (id: string) => void;
}

export function SessionTerminalsControl({
  entries,
  defaultOpen = false,
  menuFor,
  onOpen,
  onRunAgain,
}: SessionTerminalsControlProps) {
  const [open, setOpen] = useState(defaultOpen);
  const [startsAgain, setStartsAgain] = useState<Record<string, boolean>>({});
  const [allEnded, setAllEnded] = useState(false);
  const live = entries.filter(entry => entry.state === "running" || entry.state === "idle");
  const ended = entries.filter(entry => entry.state === "ended" || entry.state === "problem");
  const folds = ended.length > VISIBLE_ENDED + 1;
  const shownEnded = folds && !allEnded ? ended.slice(0, VISIBLE_ENDED) : ended;
  const problem = ended.find(entry => entry.state === "problem");
  const row = (entry: SessionTerminalEntry) => (
    <TerminalRow
      defaultMenuOpen={menuFor === entry.id}
      entry={entry}
      key={entry.id}
      onOpen={() => onOpen(entry.id)}
      onRunAgain={() => onRunAgain(entry.id)}
      onStartsAgainChange={next => setStartsAgain(all => ({ ...all, [entry.id]: next }))}
      startsAgain={startsAgain[entry.id] ?? entry.startsAgain ?? false}
    />
  );
  return (
    <SessionTerminalsButton
      count={live.length}
      lines={live.flatMap(entry => (entry.state === "running" ? [entry.title] : []))}
      mark={problem ? "input" : live.some(entry => entry.state === "running") ? "running" : null}
      onOpenChange={setOpen}
      open={open}
    >
      {entries.length === 0 ? (
        <p className="flex min-h-10 items-center px-2 text-small-body text-muted-foreground">
          No terminals
        </p>
      ) : (
        <div className="flex max-h-96 flex-col overflow-y-auto">
          <ul aria-label="Running terminals" className="flex flex-col">
            {live.map(row)}
          </ul>
          {ended.length > 0 ? (
            <>
              <h3 className="px-2 pt-2.5 pb-1 text-meta font-medium text-muted-foreground">
                Ended
              </h3>
              <ul aria-label="Ended terminals" className="flex flex-col">
                {shownEnded.map(row)}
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
                  {allEnded ? "Show fewer" : `Show ${ended.length - VISIBLE_ENDED} more`}
                </Button>
              ) : null}
            </>
          ) : null}
        </div>
      )}
      <div className="flex items-center border-t border-line pt-1">
        <Button size="sm" type="button" variant="ghost">
          <Plus aria-hidden="true" />
          New terminal
        </Button>
      </div>
    </SessionTerminalsButton>
  );
}

function TerminalRow({
  entry,
  startsAgain,
  defaultMenuOpen,
  onOpen,
  onRunAgain,
  onStartsAgainChange,
}: {
  entry: SessionTerminalEntry;
  startsAgain: boolean;
  defaultMenuOpen: boolean;
  onOpen: () => void;
  onRunAgain: () => void;
  onStartsAgainChange: (next: boolean) => void;
}) {
  const glyph = GLYPH[entry.state];
  const running = entry.state === "running" || entry.state === "idle";
  const canMark = running && entry.startsAgain !== undefined;
  const detail = canMark && !startsAgain ? "Ends at the next restart" : entry.detail;
  return (
    <li className="group/row flex min-w-0 items-center rounded-md pe-1 hover:bg-surface-2 has-focus-visible:bg-surface-2">
      <button
        className="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 rounded-md px-2 py-1.5 text-start outline-none focus-visible:shadow-focus-inset"
        onClick={onOpen}
        type="button"
      >
        <StateGlyph label={glyph.label} size="sm" state={glyph.state} />
        <span className="flex min-w-0 flex-1 flex-col">
          <bdi className="truncate text-small-body font-medium text-fg-strong">{entry.title}</bdi>
          <span className="truncate text-meta text-muted-foreground">{detail}</span>
        </span>
        <span className="shrink-0 text-micro text-subtle tabular-nums">{entry.time}</span>
      </button>
      <DropdownMenu defaultOpen={defaultMenuOpen}>
        <DropdownMenuTrigger
          render={
            <Button
              aria-label={`Options for ${entry.title}`}
              className="text-muted-foreground"
              size="icon-xs"
              type="button"
              variant="ghost"
            />
          }
        >
          <Ellipsis aria-hidden="true" className="size-3.5" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-60">
          {entry.canRunAgain ? (
            <DropdownMenuItem onClick={onRunAgain}>Run again</DropdownMenuItem>
          ) : null}
          <DropdownMenuItem onClick={onOpen}>
            {running ? "Open terminal" : "Open output"}
          </DropdownMenuItem>
          {canMark ? (
            <DropdownMenuCheckboxItem checked={startsAgain} onCheckedChange={onStartsAgainChange}>
              Start again after a restart
            </DropdownMenuCheckboxItem>
          ) : null}
          <DropdownMenuSeparator />
          <DropdownMenuItem>{running ? "Stop" : "Remove from the list"}</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </li>
  );
}
