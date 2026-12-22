export interface PacedRuns {
  /** Asks for a run. All requests before the next run share it. */
  request(): void;
  /** Drops a run that waits. It does not stop a run that already started. */
  cancel(): void;
}

/**
 * Runs `run` for changes that arrive in bursts. The first run waits for `delayMs`, so one burst gives
 * one run. Two runs never overlap, and they start at least `intervalMs` apart. The time counts from
 * the start, so a slow run does not make the next one later still. The last change always gets its run.
 * A run that first waits for other work uses a part of its interval for that wait.
 */
export function pacedRuns(
  run: () => Promise<void> | void,
  { delayMs, intervalMs }: { delayMs: number; intervalMs: number }
): PacedRuns {
  let requested = false;
  let running = false;
  /** The first delay, or the rest of the interval. */
  let timer: ReturnType<typeof setTimeout> | null = null;

  function fire() {
    timer = null;
    void next();
  }

  async function next() {
    if (!requested || running || timer) return;
    requested = false;
    running = true;
    timer = setTimeout(fire, intervalMs);
    try {
      await run();
    } finally {
      running = false;
      void next();
    }
  }

  return {
    request() {
      requested = true;
      if (!running) timer ??= setTimeout(fire, delayMs);
    },
    cancel() {
      if (timer) clearTimeout(timer);
      timer = null;
      requested = false;
    },
  };
}
