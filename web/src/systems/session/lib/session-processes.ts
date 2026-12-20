import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
import type {
  SessionProcessKind,
  SessionProcessPayload,
  SessionProcessResult,
  SessionProcessTreePayload,
} from "../adapters/session-processes-api";
import type { SessionPayload } from "../types";

type SessionProcessSummarySource = Pick<SessionPayload, "process_summary">;

/**
 * What the session left running: its Background and Terminal process trees, a browser and its
 * helpers counting once. Foreground tool calls are not counted; they end with their turn. A
 * daemon that predates trees reports per-process counts only.
 */
export function sessionRunningProcesses(session: SessionProcessSummarySource): number {
  const summary = session.process_summary;
  if (!summary?.supported) return 0;
  return Math.max(0, summary.trees ?? summary.background + summary.terminals);
}

/** The listening ports the session's processes hold, in the daemon's order. */
export function sessionProcessPorts(session: SessionProcessSummarySource): readonly number[] {
  return session.process_summary?.supported ? (session.process_summary.ports ?? []) : [];
}

/** Running processes across a selection, for one batch choice. */
export function sessionsRunningProcesses(sessions: readonly SessionProcessSummarySource[]): number {
  return sessions.reduce((total, session) => total + sessionRunningProcesses(session), 0);
}

export function processCountLabel(count: number, locale: Locale): string {
  return `${count} ${count === 1 ? m.session_management_process({}, { locale }) : m.session_management_processes({}, { locale })}`;
}

/** Composer trigger aria: "Processes, {N} running". */
export function processControlLabel(count: number, locale: Locale): string {
  return m.session_management_processes_count_running({ count }, { locale });
}

const KIND_LABELS = (locale: Locale): Record<SessionProcessKind, string> => ({
  get background() {
    return m.session_management_background({}, { locale });
  },
  get terminal() {
    return m.session_management_terminal({}, { locale });
  },
  get tool() {
    return m.session_management_tool_call({}, { locale });
  },
});

export function processKindLabel(kind: SessionProcessKind, locale: Locale): string {
  return KIND_LABELS(locale)[kind] ?? kind;
}

/** The command line as one row: newlines folded so a heredoc cannot push the row open. */
export function processCommandLabel(
  process: Pick<SessionProcessPayload, "command" | "argv0" | "cwd">
) {
  const command = process.command.trim() || process.argv0.trim();
  return shortenCommandPaths(command, process.cwd).replace(/\s*\n\s*/g, " ↵ ");
}

/**
 * Reads like what was typed: the program by name (`node`, not the interpreter's
 * install path) and paths inside the working directory relative to it, so the
 * part that tells two rows apart (`server.js`) survives the row's two lines.
 * The full command stays in the row's title.
 */
function shortenCommandPaths(command: string, cwd: string): string {
  const base = cwd.trim().replace(/\/+$/, "");
  const prefix = base === "" ? null : `${base}/`;
  let first = true;
  return command.replace(/[^\s]+/g, token => {
    const program = first;
    first = false;
    if (program && token.startsWith("/")) return token.slice(token.lastIndexOf("/") + 1) || token;
    // Exact case only: Linux and case-sensitive APFS treat /work/Foo and /work/foo as
    // different directories, so a case-differing path keeps its full form.
    if (prefix && token.startsWith(prefix) && token.length > prefix.length) {
      return token.slice(prefix.length);
    }
    return token;
  });
}

/**
 * COPY.md: a process whose environment can't be read (a protected system binary)
 * is linked to its session by ancestry, from the first scan that saw it under the
 * live agent. The row says so quietly; the title carries the reason.
 */
export const getProcessLineageLabel = m.session_management_linked_at_launch;
export const getProcessLineageHint =
  m.session_management_this_process_hides_its_environment_so_compozy_os;

/** Only an explicit `lineage` reads as linked by ancestry; an absent field is the env marker. */
export function processLinkedByLineage(process: Pick<SessionProcessPayload, "attribution">) {
  return process.attribution === "lineage";
}

export function processPortHref(port: number): string {
  return `http://localhost:${port}`;
}

/** Stable identity for a row: a pid alone is reused by the OS. */
export function processIdentity(process: Pick<SessionProcessPayload, "pid" | "started_at">) {
  return `${process.pid}@${process.started_at}`;
}

/**
 * One logical thing a session started: a dev server behind `bun run`, a headless browser with
 * its helpers, a Terminal. The row names `lead`; a Stop signals every member.
 */
export interface SessionProcessTree {
  /** Stable row identity: the identity of the tree's root process. */
  id: string;
  kind: SessionProcessKind;
  /** The process the row names: the leaf of a wrapper chain, else the tree's root. */
  lead: SessionProcessPayload;
  /** Wrapper commands above `lead` (`bun run dev` → `node …`), outermost first. */
  wrappers: readonly SessionProcessPayload[];
  /** Every other member below or beside `lead`: browser helpers, detached crash handlers. */
  helpers: readonly SessionProcessPayload[];
  /** The union of every member's listening ports, in first-seen order. */
  ports: readonly number[];
}

/**
 * The process a stop names for its whole tree: its lead, the live process the row shows. A wrapper
 * may already have exited; the daemon expands the lead to every verified member, wrappers
 * included, so a tree of any size is one target.
 */
export function processTreeTarget(tree: SessionProcessTree): SessionProcessPayload {
  return tree.lead;
}

/** Every process a tree Stop signals: wrappers, the lead, and the helpers. */
export function processTreeMembers(tree: SessionProcessTree): SessionProcessPayload[] {
  return [...tree.wrappers, tree.lead, ...tree.helpers];
}

/** One tree per process: the list as flat rows, before the daemon groups them. */
export function singleProcessTrees(
  processes: readonly SessionProcessPayload[]
): SessionProcessTree[] {
  return processes.map(process => ({
    id: processIdentity(process),
    kind: process.kind,
    lead: process,
    wrappers: [],
    helpers: [],
    ports: process.ports,
  }));
}

/**
 * The daemon's trees joined to their listed processes, in list order: Background and Terminal
 * trees first, then tool calls, newest first. A process no tree names stays its own row, as does
 * every process from a daemon that predates trees.
 */
export function buildProcessTrees(
  processes: readonly SessionProcessPayload[],
  trees: readonly SessionProcessTreePayload[] = []
): SessionProcessTree[] {
  const byIdentity = new Map(processes.map(process => [processIdentity(process), process]));
  const grouped = new Set<string>();
  const out: SessionProcessTree[] = [];
  for (const tree of trees) {
    const members = tree.members.flatMap(member => byIdentity.get(processIdentity(member)) ?? []);
    const root = byIdentity.get(processIdentity(tree.root));
    const lead = byIdentity.get(processIdentity(tree.lead)) ?? root;
    if (!root || !lead) continue;
    const wrapperIds = new Set(tree.wrappers.map(processIdentity));
    const wrappers = members.filter(member => wrapperIds.has(processIdentity(member)));
    const named = new Set([lead, ...wrappers]);
    for (const member of members) grouped.add(processIdentity(member));
    out.push({
      id: processIdentity(root),
      kind: tree.kind,
      lead,
      wrappers,
      helpers: members.filter(member => !named.has(member)),
      ports: tree.ports,
    });
  }
  out.push(...singleProcessTrees(processes.filter(p => !grouped.has(processIdentity(p)))));
  const rank = (kind: SessionProcessKind) => (kind === "tool" ? 1 : 0);
  const started = (tree: SessionProcessTree) =>
    Date.parse((tree.wrappers[0] ?? tree.lead).started_at);
  return out.sort(
    (left, right) => rank(left.kind) - rank(right.kind) || started(right) - started(left)
  );
}

export function processHelperCountLabel(count: number, locale: Locale): string {
  return `+${count} ${count === 1 ? m.session_management_helper({}, { locale }) : m.session_management_helpers({}, { locale })}`;
}

/** The program a helper runs, by name: `Google Chrome Helper (Renderer)`, not its bundle path. */
function processProgramName(process: Pick<SessionProcessPayload, "argv0" | "command">): string {
  const program = process.argv0.trim() || process.command.trim().split(/\s+/)[0] || "";
  return program.slice(program.lastIndexOf("/") + 1) || program;
}

/** A tree's helpers folded by program: eight Chrome helpers read as three lines. */
export function processHelperGroups(
  helpers: readonly SessionProcessPayload[],
  locale: Locale
): { program: string; count: number; title: string }[] {
  const groups = new Map<string, { program: string; count: number; title: string }>();
  for (const helper of helpers) {
    const program = processProgramName(helper);
    const group = groups.get(program);
    const line = m.session_management_pid_pid_command(
      { pid: helper.pid, command: helper.command },
      { locale }
    );
    if (group) {
      group.count += 1;
      group.title = `${group.title}\n${line}`;
    } else {
      groups.set(program, { program, count: 1, title: line });
    }
  }
  return [...groups.values()];
}

/** Background and Terminal rows first (they outlive the turn), then tool calls; newest first. */
export function sortSessionProcesses(
  items: readonly SessionProcessPayload[]
): SessionProcessPayload[] {
  const rank = (kind: SessionProcessKind) => (kind === "tool" ? 1 : 0);
  return [...items].sort(
    (left, right) =>
      rank(left.kind) - rank(right.kind) ||
      Date.parse(right.started_at) - Date.parse(left.started_at)
  );
}

/** What the person reads after a stop, from the daemon's per-target results. */
export interface ProcessStopReport {
  tone: "success" | "info" | "error";
  title: string;
  description?: string;
}

const OUTCOME_COPY = (
  locale: Locale
): Record<Exclude<SessionProcessResult["outcome"], "terminated">, string> => ({
  get already_exited() {
    return m.session_management_it_had_already_exited({}, { locale });
  },
  get identity_mismatch() {
    return m.session_management_it_changed_since_the_list_was_read_refresh({}, { locale });
  },
  get unproven() {
    return m.session_management_stop_was_sent_but_its_exit_couldnt_be({}, { locale });
  },
  get failed() {
    return m.session_management_couldnt_stop_it({}, { locale });
  },
});

/**
 * One toast for a stop: "2 processes stopped", or the partial outcome with each
 * refused process by command. `already_exited` counts as done: nothing runs.
 */
export function processStopReport(
  results: readonly SessionProcessResult[],
  commandFor: (result: SessionProcessResult) => string,
  locale: Locale = getLocale()
): ProcessStopReport {
  const isDone = (result: SessionProcessResult) =>
    result.outcome === "terminated" || result.outcome === "already_exited";
  const done = results.filter(isDone);
  const refused = results.filter(result => !isDone(result));
  if (results.length === 0)
    return { tone: "info", title: m.session_management_nothing_was_running({}, { locale }) };
  if (refused.length === 0) {
    if (done.every(result => result.outcome === "already_exited")) {
      return {
        tone: "info",
        title:
          done.length === 1
            ? m.session_management_process_already_exited({}, { locale })
            : m.session_management_processes_already_exited({}, { locale }),
      };
    }
    return {
      tone: "success",
      title: m.session_management_value_stopped(
        { value: processCountLabel(done.length, locale) },
        { locale }
      ),
    };
  }
  const description = refused
    .map(result => {
      const reason =
        result.outcome === "failed" && result.error
          ? result.error
          : OUTCOME_COPY(locale)[result.outcome as keyof ReturnType<typeof OUTCOME_COPY>];
      return `${commandFor(result)}: ${reason}`;
    })
    .join(" · ");
  return {
    tone: "error",
    title:
      done.length > 0
        ? m.session_management_value_stopped_length_not_stopped(
            {
              value: processCountLabel(done.length, locale),
              length: refused.length,
            },
            { locale }
          )
        : m.session_management_couldnt_stop_value(
            { value: processCountLabel(refused.length, locale) },
            { locale }
          ),
    description,
  };
}
