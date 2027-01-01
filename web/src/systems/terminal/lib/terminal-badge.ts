/**
 * The dock's terminal badge.
 *
 * Counts what is waiting on this person in this project, under the profile they
 * are working as. The projection is built here and registered by the activation
 * tranche; it carries its scope key so a switch cannot leave the previous
 * profile's count on screen while the new scope loads.
 */

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/terminal";
import type { StateGlyphState } from "@compozy/ui";
import type { TerminalExit, TerminalInfo, TerminalInputRequest } from "../types";
import type { TerminalActivity } from "./terminal-contract-schema";
import { terminalDisplayTitle, terminalExitCopy } from "./terminal-copy";
import { terminalEndedGlyph, terminalEndedLabel } from "./terminal-ended";

export interface TerminalBadgeInput {
  /** `(workspace, profile)` identity these rows were read under. */
  scopeKey: string;
  profileId: string;
  /** Only the owning profile is read, so any row carrying one qualifies. */
  inputRequests: readonly Pick<TerminalInputRequest, "profile_id">[];
  /** Exact server count read for this workspace and destination profile. */
  pendingApprovalCount: number;
}

export interface TerminalBadgeProjection {
  scopeKey: string;
  /** Undefined when nothing is waiting: zero renders nothing at all. */
  count: number | undefined;
}

/**
 * Questions and approvals waiting on you, for this profile in this project.
 *
 * Rows are filtered by owning profile even though the server already scoped
 * them: a live merge that arrived a moment before a switch must not survive it.
 */
export function projectTerminalBadge(input: TerminalBadgeInput): TerminalBadgeProjection {
  const requests = input.inputRequests.filter(
    request => request.profile_id === input.profileId
  ).length;
  const total = requests + input.pendingApprovalCount;
  return { scopeKey: input.scopeKey, count: total === 0 ? undefined : total };
}

export interface TerminalIndicator {
  kind: "input" | "bell" | "running" | "exit";
  state: StateGlyphState;
  label: string;
  command?: string;
}

/** Display a single executable name, even if a remote daemon supplies a command line. */
function executableName(name: string | undefined): string | undefined {
  return name && /^[a-zA-Z0-9._+-]{1,48}$/.test(name) ? name : undefined;
}

export function activeTerminalCommand(activity: TerminalActivity | undefined) {
  return activity?.state === "busy" ? executableName(activity.command) : undefined;
}

/**
 * The program on screen. The catalog row carries it. A daemon that omits it answers through the
 * activity read.
 */
export function terminalProgram(
  terminal: TerminalInfo,
  activity: TerminalActivity | undefined
): string | undefined {
  if (terminal.state !== "running") return undefined;
  return executableName(terminal.foreground?.command) ?? activeTerminalCommand(activity);
}

/** The name in the head: the given title, else the program, else the shell. */
export function terminalHeadTitle(
  terminal: TerminalInfo,
  program: string | undefined,
  locale: Locale
): string {
  return terminal.title.trim() || program || terminalDisplayTitle(terminal, locale);
}

export function terminalTabLabel(
  terminal: TerminalInfo,
  indicator: TerminalIndicator | undefined,
  directory: string | undefined,
  locale: Locale
) {
  const label = terminalHeadTitle(terminal, indicator?.command, locale);
  return directory && !terminal.title.trim() ? `${label} · ${directory}` : label;
}

/** The mark of an ended run, the same in the head, on the tab and in the exit bar. */
export function terminalExitState(
  exit: { cause: TerminalExit["cause"]; code?: number | null } | null | undefined
): StateGlyphState {
  if (exit?.cause === "signaled") return "stopped";
  return exit?.cause === "exited" && exit.code === 0 ? "done" : "idle";
}

/** Input outranks the bell. Recording alone does not mean a command is running. */
export function terminalIndicator(
  terminal: TerminalInfo,
  activity: TerminalActivity | undefined,
  needsInput: boolean,
  bell: boolean,
  locale: Locale
): TerminalIndicator | undefined {
  if (terminal.ended) {
    return {
      kind: "exit",
      state: terminalEndedGlyph(terminal.ended),
      label: terminalEndedLabel(terminal.ended, locale),
    };
  }
  if (terminal.state === "exited") {
    const exit = terminal.exit;
    return {
      kind: "exit",
      state: terminalExitState(exit),
      label: exit ? terminalExitCopy(exit, locale).label : m.terminal_unknown({}, { locale }),
    };
  }
  if (needsInput || activity?.reasons.includes("pending_input")) {
    return { kind: "input", state: "attention", label: m.terminal_activity_input({}, { locale }) };
  }
  if (bell)
    return { kind: "bell", state: "attention", label: m.terminal_activity_bell({}, { locale }) };
  const foreground =
    Boolean(terminal.foreground) ||
    activity?.reasons.some(reason => reason === "foreground_process" || reason === "shell_command");
  if (!foreground && !activity?.reasons.includes("subprocess")) return undefined;
  const command = terminalProgram(terminal, activity);
  const label = command
    ? m.terminal_activity_command({ command }, { locale })
    : foreground
      ? m.terminal_activity_running({}, { locale })
      : m.terminal_activity_background({}, { locale });
  return { kind: "running", state: "running", command, label };
}
