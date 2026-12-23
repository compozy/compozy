import { useSelector, useStore } from "@xstate/store-react";
import type { KeyboardEvent } from "react";

import type { SessionTerminal } from "@/systems/terminal";

import {
  terminalLauncherAttachValue,
  terminalLauncherNewValue,
  terminalLauncherProjects,
  terminalLauncherProjectViews,
  terminalLauncherSearching,
  type TerminalLauncherDestination,
  type TerminalLauncherProjectView,
} from "../lib/terminal-launcher-model";
import {
  TERMINAL_LAUNCHER_IDLE_VALUE,
  terminalLauncherPlaces,
  terminalLauncherSections,
  type TerminalLauncherSections,
} from "../lib/terminal-launcher-terminals";
import { terminalLauncherLogic } from "../stores/terminal-launcher-store";

const attachValue = (row: SessionTerminal) => terminalLauncherAttachValue(row.terminal.id);

/** The terminal rows on screen. A folded idle terminal is not one of them. */
function shownTerminalValues(sections: TerminalLauncherSections, idleShown: boolean): string[] {
  return [
    ...sections.input,
    ...sections.running.flatMap(group => group.rows),
    ...(idleShown ? sections.idle : []),
  ].map(attachValue);
}

/** A question first, then a new terminal in the default destination, then what can be opened. */
function defaultLauncherValue(
  sections: TerminalLauncherSections,
  destination: string | null
): string | undefined {
  const question = sections.input[0];
  if (question) return attachValue(question);
  if (destination !== null) return terminalLauncherNewValue(destination);
  const running = sections.running[0]?.rows[0];
  if (running) return attachValue(running);
  return sections.idle.length > 0 ? TERMINAL_LAUNCHER_IDLE_VALUE : undefined;
}

/**
 * The terminal launcher's rows for its interaction state: the search, the selected row, and which
 * projects and idle terminals show. The default row is selected until the operator moves.
 * `readOnly` launchers offer no new-terminal rows.
 */
export function useTerminalLauncherTree({
  destinations,
  defaultDestination,
  terminals,
  matches,
  readOnly,
}: {
  destinations: readonly TerminalLauncherDestination[];
  defaultDestination: string;
  terminals: readonly SessionTerminal[];
  /** Whether a search reaches a terminal. An empty one reaches each. */
  matches: (query: string, row: SessionTerminal) => boolean;
  readOnly: boolean;
}) {
  const store = useStore(terminalLauncherLogic);
  const { chosen, query, unfolded, searchFlips, idleOpen, held } = useSelector(
    store,
    state => state.context
  );
  const searching = terminalLauncherSearching(query);
  const projects = terminalLauncherProjectViews(
    terminalLauncherProjects(destinations),
    query,
    searching ? searchFlips : unfolded
  );
  // A search shows the idle terminals it finds, so its first result opens with one Enter.
  const idleShown = searching || idleOpen;
  const places = terminalLauncherPlaces(terminals, held, idleShown ? null : chosen);
  const sections = terminalLauncherSections(terminals, places, row => matches(query, row));
  const shown = shownTerminalValues(sections, idleShown);
  if (sections.idle.length > 0 && !searching) shown.push(TERMINAL_LAUNCHER_IDLE_VALUE);

  const offersDefault =
    !readOnly && destinations.some(destination => destination.value === defaultDestination);
  const defaultValue = defaultLauncherValue(sections, offersDefault ? defaultDestination : null);
  // Terminal rows leave the list on their own when they exit. The selection then has a new home.
  const chosenShown =
    chosen !== null && (chosen.startsWith(terminalLauncherNewValue("")) || shown.includes(chosen));
  const selected = (chosenShown ? chosen : defaultValue) ?? "";
  const select = (value: string) => store.trigger.rowSelected({ value, defaultValue });
  const toggle = (project: TerminalLauncherProjectView) =>
    store.trigger.projectFolded({ project: project.destination.value });
  const toggleIdle = () => store.trigger.idleFolded();

  /** Folds or unfolds the idle terminals, or climbs from one to their row. */
  const onIdleKey = (event: KeyboardEvent<HTMLElement>, opening: boolean): boolean => {
    if (selected === TERMINAL_LAUNCHER_IDLE_VALUE) {
      if (idleOpen !== opening) {
        event.preventDefault();
        toggleIdle();
      }
      return true;
    }
    if (opening || !idleOpen || !sections.idle.some(row => attachValue(row) === selected)) {
      return false;
    }
    event.preventDefault();
    select(TERMINAL_LAUNCHER_IDLE_VALUE);
    return true;
  };

  return {
    query,
    searching,
    projects,
    sections,
    idleOpen,
    /** Terminal rows on screen, with the row that unfolds the idle ones. */
    terminalRowCount: shown.length,
    selected,
    /** Nobody has touched the list, so the selection follows the default row. */
    following: chosen === null && query === "" && held === null,
    select,
    toggle,
    toggleIdle,
    hold: () => {
      if (held === null) store.trigger.pointerEntered({ places });
    },
    release: () => store.trigger.pointerLeft(),
    search: (next: string) => store.trigger.searched({ query: next }),
    // → unfolds the selected row, ← folds it or climbs to the row that folds it.
    // Only on an empty search field, where the arrows move no caret.
    onTreeKey: (event: KeyboardEvent<HTMLElement>) => {
      if (query !== "" || (event.key !== "ArrowRight" && event.key !== "ArrowLeft")) return;
      const opening = event.key === "ArrowRight";
      if (onIdleKey(event, opening) || readOnly) return;
      for (const project of projects) {
        if (terminalLauncherNewValue(project.destination.value) === selected) {
          if (project.worktrees.length === 0 || project.expanded === opening) return;
          event.preventDefault();
          toggle(project);
          return;
        }
        if (
          !opening &&
          project.shown.some(row => terminalLauncherNewValue(row.value) === selected)
        ) {
          event.preventDefault();
          select(terminalLauncherNewValue(project.destination.value));
          return;
        }
      }
    },
  };
}
