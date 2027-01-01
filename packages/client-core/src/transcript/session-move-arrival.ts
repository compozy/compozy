/**
 * The move's transcript facts, read from what the daemon wrote: the arrival prompt's
 * `<compozy-environment-change>` block on the target, and the `session_moved` and
 * `session_move_failed` markers. The operator reads them as the divider and the arrival notice
 * (`_uiux.md` S4) instead of the raw block.
 */
/** What moves: the same facts the target shows after arrival. */
export interface SessionMoveCapture {
  branch: string;
  unpushedCommits: number;
  changedFiles: number;
  /** Line counts, when the source reported them. The preflight reports files only. */
  additions?: number;
  deletions?: number;
  /** Size of the copy, for example "4.2 MB". */
  sizeLabel: string;
}

/** A notice line that applies only to this arrival (`_uiux.md` S4). */
export type SessionMoveArrivalLine =
  | { kind: "derived-branch"; branch: string; derived: string }
  | { kind: "setup-failed"; error: string }
  | { kind: "runtime-fallback"; model: string; fallback: string }
  | { kind: "pull-request"; label: string; watched: boolean }
  | { kind: "monitors-cancelled"; names: readonly string[] };

const OPEN_TAG = "<compozy-environment-change>";
const CLOSE_TAG = "</compozy-environment-change>";
const HEAD = /^This session moved from (.+?) to (.+)\.$/;
const BRANCH = /^Branch: (.+)\. (\d+) unpushed commits?, (\d+) staged, (\d+) unstaged\.$/;
const DERIVED =
  /^The branch is (.+) on .+, because (.+) is checked out in the project root there\.$/;
const SETUP = /^Setup failed on .+?: (.+)\.$/;
const FALLBACK = /^Model (.+) is not available on .+\. Using (.+)\.$/;
const WATCHED = /^Watching PR #(\d+) \(.*\) again\.$/;
const UNWATCHED = /^Couldn't watch PR #(\d+) on .+\.$/;
const CANCELED = /^Cancell?ed monitor: (.+)$/;

export interface SessionMoveArrival {
  source: string;
  target: string;
  cwd: string;
  capture: SessionMoveCapture;
  lines: SessionMoveArrivalLine[];
  /** The continuation prompt after the block: the bubble shows only this. */
  rest: string;
}

function factLine(line: string): SessionMoveArrivalLine | null {
  let match = DERIVED.exec(line);
  if (match) return { kind: "derived-branch", derived: match[1] ?? "", branch: match[2] ?? "" };
  match = SETUP.exec(line);
  if (match) return { kind: "setup-failed", error: match[1] ?? "" };
  match = FALLBACK.exec(line);
  if (match) return { kind: "runtime-fallback", model: match[1] ?? "", fallback: match[2] ?? "" };
  match = WATCHED.exec(line);
  if (match) return { kind: "pull-request", label: `PR #${match[1]}`, watched: true };
  match = UNWATCHED.exec(line);
  if (match) return { kind: "pull-request", label: `PR #${match[1]}`, watched: false };
  return null;
}

/** Each pull request has its own outcome. The other facts occur once per move. */
export function sessionMoveArrivalKey(fact: SessionMoveArrivalLine) {
  return fact.kind === "pull-request" ? `${fact.kind}:${fact.label}:${fact.watched}` : fact.kind;
}

/** The arrival block at the head of a user message, or null when the message has none. */
export function parseSessionMoveArrival(text: string): SessionMoveArrival | null {
  if (!text.startsWith(OPEN_TAG)) return null;
  const end = text.indexOf(CLOSE_TAG);
  if (end < 0) return null;
  const body = text
    .slice(OPEN_TAG.length, end)
    .split("\n")
    .map(line => line.trim());
  const head = HEAD.exec(body.find(line => line !== "") ?? "");
  if (!head) return null;
  const arrival: SessionMoveArrival = {
    source: head[1] ?? "",
    target: head[2] ?? "",
    cwd: "",
    capture: { branch: "", unpushedCommits: 0, changedFiles: 0, sizeLabel: "" },
    lines: [],
    rest: text.slice(end + CLOSE_TAG.length).trim(),
  };
  const cancelled: string[] = [];
  const seen = new Set<string>();
  for (const line of body) {
    const branch = BRANCH.exec(line);
    const monitor = CANCELED.exec(line);
    if (line.startsWith("Working directory: ")) {
      arrival.cwd = line.slice("Working directory: ".length);
    } else if (branch) {
      arrival.capture = {
        branch: branch[1] ?? "",
        unpushedCommits: Number(branch[2]),
        changedFiles: Number(branch[3]) + Number(branch[4]),
        sizeLabel: "",
      };
    } else if (monitor?.[1]) {
      cancelled.push(monitor[1]);
    } else {
      const fact = factLine(line);
      if (!fact) continue;
      const key = sessionMoveArrivalKey(fact);
      if (seen.has(key)) continue;
      seen.add(key);
      arrival.lines.push(fact);
    }
  }
  if (cancelled.length > 0) arrival.lines.push({ kind: "monitors-cancelled", names: cancelled });
  return arrival;
}

/** The text a user message bubble shows: the arrival block gives way to the notice. */
export function sessionMoveArrivalBubbleText(text: string): string {
  return parseSessionMoveArrival(text)?.rest ?? text;
}

export const SESSION_MOVED_MARKER = "transcript_marker.session_moved";
export const SESSION_MOVE_FAILED_MARKER = "transcript_marker.session_move_failed";

const MOVED_SUMMARY = /^Session moved · (.+?) → (.+)$/;
const FAILED_SUMMARY = /^Move to (.+?) failed: /;

/** The divider of a move marker: the two computer names and how the move ended. */
export function sessionMoveMarkerView(
  kind: string,
  summary: string
): { state: "moved" | "failed"; from: string; to: string; summary: string } | null {
  if (kind === SESSION_MOVED_MARKER) {
    const match = MOVED_SUMMARY.exec(summary.trim());
    return match ? { state: "moved", from: match[1] ?? "", to: match[2] ?? "", summary } : null;
  }
  if (kind === SESSION_MOVE_FAILED_MARKER) {
    const match = FAILED_SUMMARY.exec(summary.trim());
    return match ? { state: "failed", from: "", to: match[1] ?? "", summary } : null;
  }
  return null;
}

/** The move markers render as the divider instead of the generic marker row. */
export function isSessionMoveMarker(
  kind: string | undefined,
  summary: string | undefined
): boolean {
  return sessionMoveMarkerView(kind ?? "", summary ?? "") !== null;
}
