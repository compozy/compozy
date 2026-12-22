export interface PacedRuns {
  /** Asks for a run. All requests before the next run share it. */
  request(): void;
  /** Drops a run that waits. A later request starts again with the first delay. */
  cancel(): void;
}

/**
 * Runs `run` for changes that arrive in bursts. The first run waits for `delayMs`, so one burst gives
 * one run. The next one starts `gapMs` after the end of the last one, so a busy source cannot keep
 * the phone at work all the time. The last change always gets its run.
 */
export function pacedRuns(
  run: () => Promise<void> | void,
  { delayMs, gapMs }: { delayMs: number; gapMs: number }
): PacedRuns {
  let requested = false;
  /** Set from the first request to the end of the gap. */
  let timer: ReturnType<typeof setTimeout> | null = null;

  async function start() {
    if (!requested) {
      timer = null;
      return;
    }
    requested = false;
    const current = timer;
    try {
      await run();
    } finally {
      // A cancel during the run already ended this cycle.
      if (timer === current) timer = setTimeout(() => void start(), gapMs);
    }
  }

  return {
    request() {
      requested = true;
      timer ??= setTimeout(() => void start(), delayMs);
    },
    cancel() {
      if (timer) clearTimeout(timer);
      timer = null;
      requested = false;
    },
  };
}
