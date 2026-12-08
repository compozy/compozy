/**
 * View models for "Continue on another computer": the shapes the move dialog, the agent's move
 * card, the moved banner and the release dialog render. Containers build them from the preflight,
 * move and release-preview reads; prototypes and stories build them from fixtures.
 */
import type {
  ComputerIconKind,
  ComputerPlatform,
  ComputerStatus,
} from "@/systems/computers/mocks/remote-computers-types";

/** A computer as the move surfaces name it: mark plus name, never a bare id. */
export interface SessionMoveComputer {
  name: string;
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
}

/** One linked computer the session can move to, or a visible row that says why it cannot. */
export interface SessionMoveTargetRow extends SessionMoveComputer {
  computerId: string;
  status: ComputerStatus;
  /** The project folder on this computer; `null` when it has no copy of the project yet. */
  projectPath: string | null;
  /** Why the row cannot be chosen. The row stays visible with this sentence. */
  refusal: string | null;
  /** The computer this client runs on (a move back from a remote computer). */
  isThisComputer?: boolean;
}

/** A process or terminal that stops before the copy. */
export interface SessionMoveWriter {
  id: string;
  /** Short name, for example "dev server" or "Terminal 2". */
  name: string;
  command: string;
  /** Started after the operator confirmed (Q21). */
  isNew?: boolean;
}

/** What moves: the same facts the target shows after arrival. */
export interface SessionMoveCapture {
  branch: string;
  unpushedCommits: number;
  changedFiles: number;
  additions: number;
  deletions: number;
  /** Size of the copy, for example "4.2 MB". */
  sizeLabel: string;
}

/** A note the dialog shows only when it is true for this move. */
export type SessionMoveNote =
  | { kind: "ignored-not-copied" }
  | { kind: "ignored-deleted"; count: number; sizeLabel: string; partial?: boolean }
  | { kind: "checkout-keeps-changes" }
  | { kind: "derived-branch"; branch: string; derived: string }
  | { kind: "runtime-fallback"; model: string; fallback: string }
  | { kind: "clone"; originUrl: string; path: string }
  | { kind: "pull-request"; label: string }
  | { kind: "monitors-cancelled"; count: number }
  | { kind: "after-turn" };

export type SessionMoveNoteTone = "neutral" | "warning";

/** Warnings about data that is deleted use the warning tone; every other note stays neutral. */
export function sessionMoveNoteTone(note: SessionMoveNote): SessionMoveNoteTone {
  return note.kind === "ignored-deleted" ? "warning" : "neutral";
}

/** The note sentence, from `_uiux.md` S2. `source` and `target` are computer names. */
export function sessionMoveNoteText(note: SessionMoveNote, source: string, target: string): string {
  switch (note.kind) {
    case "ignored-not-copied":
      return "Ignored files such as .env are not copied.";
    case "ignored-deleted": {
      const size = note.partial ? `at least ${note.sizeLabel}` : note.sizeLabel;
      return `${note.count} ignored items (${size}) in the worktree on ${source} are deleted when the worktree is removed. ${target} sets up its own copies with the project setup.`;
    }
    case "checkout-keeps-changes":
      return `Your checkout on ${source} keeps its current changes. Later edits there stay on ${source}.`;
    case "derived-branch":
      return `${note.branch} is checked out in the project root on ${target}. The session continues on ${note.derived} there.`;
    case "runtime-fallback":
      return `${note.model} is not available on ${target}. The session uses ${note.fallback}.`;
    case "clone":
      return `${target} clones ${note.originUrl} into ${note.path}.`;
    case "pull-request":
      return `${note.label} is watched again on ${target}.`;
    case "monitors-cancelled":
      return `${note.count} monitors are cancelled. The agent is told.`;
    case "after-turn":
      return "The agent is working. The session moves after this turn.";
  }
}

/** How the target profile line reads and changes. */
export interface SessionMoveProfileChoice {
  value: string;
  options: readonly string[];
  onChange: (value: string) => void;
}
