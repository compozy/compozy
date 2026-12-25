/** The daemon writes a heartbeat after each protocol ping. Browsers hide the ping from the page. */
const HEARTBEAT_INTERVAL_MS = 30_000;
/** Silence past two heartbeats plus slack: the connection looks open, but its peer is gone. */
export const STREAM_STALL_MS = 75_000;
/** After a wake, one missed heartbeat is enough: a sleep breaks connections without a close. */
export const STREAM_WAKE_STALL_MS = HEARTBEAT_INTERVAL_MS + 5_000;

export interface StreamSilence {
  /** A frame arrived. `heartbeat`: it proves that this daemon also signs a quiet stream. */
  noteFrame: (heartbeat: boolean) => void;
  /** The last frame is too old for a connection that works. */
  overdue: () => boolean;
  stop: () => void;
}

/**
 * Finds a connection that stays open after its peer is gone. The watch starts at the first
 * heartbeat: an older daemon sends none, and its quiet streams are not broken.
 */
export function createStreamSilence(onStall: () => void): StreamSilence {
  let lastFrameAt: number | null = null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  return {
    noteFrame(heartbeat) {
      if (!heartbeat && lastFrameAt === null) return;
      lastFrameAt = Date.now();
      clearTimeout(timer);
      timer = setTimeout(onStall, STREAM_STALL_MS);
    },
    overdue: () => lastFrameAt !== null && Date.now() - lastFrameAt > STREAM_WAKE_STALL_MS,
    stop() {
      lastFrameAt = null;
      clearTimeout(timer);
    },
  };
}
