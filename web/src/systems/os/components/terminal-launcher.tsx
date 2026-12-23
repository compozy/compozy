import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useId, useRef } from "react";
import { ChevronRight, GitBranch, Plus } from "@compozy/ui/icons";

import {
  cn,
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Kbd,
  TreeBranch,
  TreeBranchNode,
} from "@compozy/ui";
import {
  projectTerminals,
  type SessionTerminal,
  type TerminalInfo,
  type TerminalInputRequest,
} from "@/systems/terminal";
import { workspaceBadgeIdentity } from "@/systems/workspace";

import { useTerminalLauncherTree } from "../hooks/use-terminal-launcher-tree";
import {
  terminalLauncherMatches,
  terminalLauncherNewValue,
  type TerminalLauncherDestination,
  type TerminalLauncherProjectView,
} from "../lib/terminal-launcher-model";
import { terminalLauncherSearchNames } from "../lib/terminal-launcher-terminals";
import { TerminalLauncherTerminals } from "./terminal-launcher-terminals";

const NO_REQUESTS: readonly TerminalInputRequest[] = [];
const NO_TITLES: ReadonlyMap<string, string> = new Map();

export interface TerminalLauncherProps {
  destinations: readonly TerminalLauncherDestination[];
  /** The destination selected on open; Enter opens a terminal there. */
  defaultDestination: string;
  /** Live terminals to re-attach. Exited ones never reach the launcher. */
  running: readonly TerminalInfo[];
  /** The open questions of those terminals. */
  requests?: readonly TerminalInputRequest[];
  /** Session id → title. A session that is not here shows its project. */
  sessionTitles?: ReadonlyMap<string, string>;
  /** Project id → name, for the place of each terminal. */
  projectNames: ReadonlyMap<string, string>;
  /** All profiles is read-only: nothing new starts, running ones still open. */
  readOnly?: boolean;
  /** A new terminal is starting; rows wait for it instead of starting a second one. */
  busy?: boolean;
  /** The running list could not load; new terminals still open. */
  runningError?: string | null;
  onOpenNew: (destination: TerminalLauncherDestination) => void;
  onAttach: (terminal: TerminalInfo) => void;
  className?: string;
}

/**
 * The Terminal entry point: answer or go back to a live terminal, or pick where a new one opens.
 * Keyboard-first: the terminal that waits for input is selected, else the default destination, so
 * one Enter opens it. Typing filters each part. A project's worktrees and the idle terminals fold
 * under one row on the branched tree connector: → and ← unfold and fold the selected row, and a
 * search shows every match.
 */
export function TerminalLauncher({
  destinations,
  defaultDestination,
  running,
  requests = NO_REQUESTS,
  sessionTitles = NO_TITLES,
  projectNames,
  readOnly = false,
  busy = false,
  runningError = null,
  onOpenNew,
  onAttach,
  className,
}: TerminalLauncherProps) {
  const locale = useLocale();
  const listRef = useRef<HTMLDivElement>(null);
  const branchIdPrefix = useId();
  const projectName = (workspaceId: string) =>
    workspaceBadgeIdentity(workspaceId, projectNames, locale).name;
  const sessionTitleOf = (sessionId: string, workspaceId: string) =>
    sessionTitles.get(sessionId) ?? projectName(workspaceId);
  const ownerTitleOf = ({ terminal }: SessionTerminal) =>
    terminal.owner && sessionTitleOf(terminal.owner.home_session_id, terminal.workspace_id);
  // One project needs no name on each of its rows: they show their folder.
  const manyProjects = new Set(destinations.map(item => item.workspaceId)).size > 1;
  // All profiles: the owner tells same-titled terminals apart.
  const withProfile = ({ terminal }: SessionTerminal, place: string | undefined) =>
    readOnly ? [terminal.profile_name, place].filter(Boolean).join(" · ") : place;
  const placeOf = (row: SessionTerminal) =>
    withProfile(row, manyProjects ? projectName(row.terminal.workspace_id) : undefined);
  const detailOf = (row: SessionTerminal) => {
    const session = ownerTitleOf(row);
    return session === undefined ? placeOf(row) : withProfile(row, session);
  };
  const tree = useTerminalLauncherTree({
    destinations,
    defaultDestination,
    terminals: projectTerminals(running, requests),
    matches: (search, row) =>
      terminalLauncherMatches(search, [
        ...terminalLauncherSearchNames(row.terminal, locale),
        ownerTitleOf(row) ?? "",
        projectName(row.terminal.workspace_id),
        ...(readOnly ? [row.terminal.profile_name] : []),
      ]),
    readOnly,
  });
  const { following, projects, query, selected, terminalRowCount } = tree;
  // The live terminals arrive above the default row. Keep it on screen until the operator moves.
  useEffect(() => {
    const list = listRef.current;
    if (!following || list === null) return;
    const items = [...list.querySelectorAll<HTMLElement>("[cmdk-item]")];
    const index = items.findIndex(item => item.dataset.value === selected);
    if (index === 0) list.scrollTop = 0;
    else items[index]?.scrollIntoView({ block: "nearest" });
  }, [following, selected, terminalRowCount]);
  const hasWorktrees = !readOnly && projects.some(project => project.worktrees.length > 0);
  return (
    <Command
      className={cn("h-auto", className)}
      data-testid="terminal-launcher"
      onKeyDown={tree.onTreeKey}
      onValueChange={tree.select}
      shouldFilter={false}
      value={selected}
    >
      <CommandInput
        aria-label={m.shell_open_a_terminal_in_a_project_worktree_or({}, { locale })}
        autoFocus
        onValueChange={tree.search}
        placeholder={m.shell_open_a_terminal_in({}, { locale })}
        value={query}
        variant="quiet"
      />
      <CommandList
        className="max-h-[min(24rem,50vh)]"
        onPointerEnter={tree.hold}
        onPointerLeave={tree.release}
        ref={listRef}
      >
        {/* cmdk counts registered rows only, and the terminal rows are not registered. */}
        {terminalRowCount === 0 ? (
          <CommandEmpty>
            {m.shell_no_project_worktree_or_terminal_matches({}, { locale })}
          </CommandEmpty>
        ) : null}
        <TerminalLauncherTerminals
          detailOf={detailOf}
          idleOpen={tree.idleOpen}
          onAttach={onAttach}
          onToggleIdle={tree.toggleIdle}
          placeOf={placeOf}
          searching={tree.searching}
          sections={tree.sections}
          sessionTitleOf={sessionTitleOf}
        />
        {readOnly || projects.length === 0 ? null : (
          <CommandGroup heading={m.shell_new_terminal({}, { locale })}>
            {projects.map(project => (
              <TerminalLauncherProjectRows
                branchId={`${branchIdPrefix}-${project.destination.value}`}
                busy={busy}
                key={project.destination.value}
                onOpenNew={onOpenNew}
                onToggle={() => tree.toggle(project)}
                project={project}
              />
            ))}
          </CommandGroup>
        )}
        {runningError ? (
          <p className="px-3 py-2 text-small-body wrap-anywhere text-muted-foreground" role="alert">
            {runningError}
          </p>
        ) : null}
      </CommandList>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 border-t border-line px-2.5 py-2 text-micro text-subtle">
        <span className="flex items-center gap-1.5">
          <Kbd>↑↓</Kbd>
          {m.shell_move({}, { locale })}
        </span>
        {hasWorktrees ? (
          <span className="flex items-center gap-1.5">
            <Kbd>←→</Kbd>
            {m.shell_worktrees_2({}, { locale })}
          </span>
        ) : null}
        <span className="flex items-center gap-1.5">
          <Kbd>⏎</Kbd>
          {m.shell_open({}, { locale })}
        </span>
      </div>
    </Command>
  );
}

function worktreeToggleLabel(expanded: boolean, count: number, label: string, locale: Locale) {
  if (count === 1) {
    const message = expanded ? m.shell_hide_1_worktree_of : m.shell_show_1_worktree_of;
    return message({ label }, { locale });
  }
  const message = expanded ? m.shell_hide_worktrees_of : m.shell_show_worktrees_of;
  return message({ count: count.toLocaleString(locale), label }, { locale });
}

/** A project row and, unfolded, its worktrees hanging from the project's rail. */
function TerminalLauncherProjectRows({
  project,
  branchId,
  busy,
  onOpenNew,
  onToggle,
}: {
  project: TerminalLauncherProjectView;
  branchId: string;
  busy: boolean;
  onOpenNew: (destination: TerminalLauncherDestination) => void;
  onToggle: () => void;
}) {
  const locale = useLocale();
  const { destination, expanded, shown, worktrees } = project;
  const count = worktrees.length;
  return (
    <>
      <CommandItem
        aria-controls={expanded ? branchId : undefined}
        aria-expanded={count > 0 ? expanded : undefined}
        data-testid={`terminal-launcher-new-${destination.value}`}
        disabled={busy || destination.unavailableReason !== null || !project.matches}
        onSelect={() => onOpenNew(destination)}
        value={terminalLauncherNewValue(destination.value)}
      >
        <Plus aria-hidden="true" className="text-subtle" />
        <span className="min-w-0 whitespace-normal wrap-anywhere">{destination.label}</span>
        {destination.unavailableReason ? (
          <span className="ms-auto ps-3 text-micro text-subtle">
            {destination.unavailableReason}
          </span>
        ) : null}
        {count > 0 ? (
          // The fold control: a pointer click, or Tab then Enter/Space (a search keeps ←/→ for
          // the caret). Its Enter folds here and never reaches the list, which would open a terminal.
          // It takes pointer events even when a search leaves its project row as disabled context.
          <button
            aria-expanded={expanded}
            aria-controls={expanded ? branchId : undefined}
            aria-label={worktreeToggleLabel(expanded, count, destination.label, locale)}
            className="pointer-events-auto ms-auto inline-flex min-h-6 pointer-coarse:min-h-9 shrink-0 items-center gap-1 rounded-pill px-1.5 font-mono text-micro text-subtle tabular-nums transition-colors duration-fast ease-out outline-none hover:bg-line-strong hover:text-fg focus-visible:shadow-focus-ring motion-reduce:transition-none"
            data-testid={`terminal-launcher-fold-${destination.value}`}
            onClick={event => {
              event.stopPropagation();
              onToggle();
            }}
            onKeyDown={event => {
              if (event.key === "Enter") event.stopPropagation();
            }}
            onPointerDown={event => event.preventDefault()}
            type="button"
          >
            <GitBranch aria-hidden="true" className="size-3" />
            {count.toLocaleString(locale)}
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "size-3.5 transition-transform duration-base ease-out motion-reduce:transition-none",
                expanded && "rotate-90"
              )}
            />
          </button>
        ) : null}
      </CommandItem>
      {expanded ? (
        // The rail continues under the project's leading mark.
        <TreeBranch className="ms-1.25" id={branchId}>
          {shown.map(worktree => (
            <TreeBranchNode
              key={worktree.value}
              render={
                <CommandItem
                  data-testid={`terminal-launcher-new-${worktree.value}`}
                  disabled={busy}
                  onSelect={() => onOpenNew(worktree)}
                  value={terminalLauncherNewValue(worktree.value)}
                />
              }
            >
              <GitBranch aria-hidden="true" className="text-subtle" />
              <span className="min-w-0 whitespace-normal wrap-anywhere">{worktree.label}</span>
            </TreeBranchNode>
          ))}
        </TreeBranch>
      ) : null}
    </>
  );
}
