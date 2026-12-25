import { TerminalEmulatorQueue } from "./terminal-emulator-queue";
import { TerminalGapBuffer } from "./terminal-gap-buffer";

type TerminalOutputConsumerOptions = {
  emulator: TerminalEmulatorQueue;
  gapBuffer: TerminalGapBuffer;
  reset: () => void;
  write: (data: Uint8Array | string) => void | Promise<void>;
  replayTarget: () => bigint | null;
  discardReplay: () => boolean;
  finishReplay: () => void;
  isResyncing: () => boolean;
  currentEpoch: () => number;
  isStopped: () => boolean;
  commit: (seqEnd: bigint) => void;
  onReplayComplete: () => void;
  reportError: (cause: unknown) => void;
  reconnect: () => void;
};

/** Commits PTY bytes only after the emulator parses them. */
export class TerminalOutputConsumer {
  constructor(private readonly options: TerminalOutputConsumerOptions) {}

  /**
   * Clears the screen and restores the modes that the retained history starts
   * with. Queued on the emulator, so it lands ahead of the history itself.
   */
  beginHistory(modes: string): void {
    const epoch = this.options.currentEpoch();
    this.options.emulator
      .run(async () => {
        if (this.options.isStopped() || epoch !== this.options.currentEpoch()) return;
        this.options.reset();
        if (modes !== "") await this.options.write(modes);
      })
      .catch(cause => this.fail(epoch, cause));
  }

  consume(seq: bigint, bytes: Uint8Array): void {
    const replayTarget = this.options.replayTarget();
    const discarding = this.options.discardReplay() && replayTarget !== null;
    const size = bytes.byteLength;
    const end = seq + BigInt(size);
    const replayComplete = replayTarget !== null && end >= replayTarget;
    if (replayComplete) this.options.finishReplay();
    if (discarding) {
      return;
    }
    if (this.options.isResyncing()) {
      this.options.gapBuffer.hold(seq, bytes);
      return;
    }
    const epoch = this.options.currentEpoch();
    this.options.emulator.output(
      seq,
      bytes,
      replayComplete,
      async (data, through, complete) => {
        if (epoch !== this.options.currentEpoch()) return;
        await this.options.write(data);
        this.options.commit(through);
        if (complete && epoch === this.options.currentEpoch()) this.options.onReplayComplete();
      },
      cause => this.fail(epoch, cause),
      // The daemon bounds a replay by its retained output. Charging it here would leave no room for
      // live output behind a full history, and the whole history would give way to a snapshot.
      replayTarget === null ? size : 0
    );
  }

  private fail(epoch: number, cause: unknown): void {
    if (this.options.isStopped() || epoch !== this.options.currentEpoch()) return;
    this.options.reportError(cause);
    this.options.reconnect();
  }
}
