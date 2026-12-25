import { selectsAlternateScreen, terminalPreambleModes } from "./terminal-mode-preamble";
import type { TerminalAttachedFrame } from "./terminal-wire-schema";

export interface TerminalReplayPlan {
  inputReady: boolean;
  /**
   * The modes that a replay of the retained history starts with, written after a
   * reset. Null when this attach does not paint the history from its start.
   */
  historyModes: string | null;
  startResync: boolean;
}

/** Owns the resume cursor and replay/gap state across connection passes. */
export class TerminalReplayState {
  private committed = 0n;
  private resumedFrom = 0n;
  private target: bigint | null = null;
  private discard = false;
  private resyncEpoch = 0;

  get committedSeq(): bigint {
    return this.committed;
  }

  get replayTarget(): bigint | null {
    return this.target;
  }

  get discardReplay(): boolean {
    return this.discard;
  }

  beginConnectionAttempt(): bigint {
    this.resumedFrom = this.committed;
    return this.resumedFrom;
  }

  /**
   * Decides how this attach fills the screen.
   *
   * A first attach paints the retained history, also when the daemon already
   * dropped its oldest part: a snapshot holds one screen and no scrollback. Two
   * cases still need the snapshot. A resumed screen has a hole behind it, and a
   * full-screen program that started before the retained output can miss parts.
   */
  applyAttached(frame: TerminalAttachedFrame): TerminalReplayPlan {
    this.target = frame.seq > this.resumedFrom ? frame.seq : null;
    const modes = frame.truncated ? terminalPreambleModes(frame.preamble) : "";
    const paintsHistory =
      this.resumedFrom === 0n &&
      this.target !== null &&
      modes !== null &&
      !selectsAlternateScreen(modes);
    const startResync = frame.truncated && !paintsHistory;
    this.discard = startResync && this.target !== null;
    return {
      inputReady: !startResync && this.target === null,
      historyModes: paintsHistory ? modes : null,
      startResync,
    };
  }

  commit(seqEnd: bigint): void {
    if (seqEnd > this.committed) this.committed = seqEnd;
  }

  finishReplay(): void {
    this.target = null;
    this.discard = false;
  }

  beginResync(connectionEpoch: number): void {
    this.resyncEpoch = connectionEpoch;
  }

  isResyncCancelled(stopped: boolean, connectionEpoch: number): boolean {
    return stopped || this.resyncEpoch !== connectionEpoch;
  }
}
