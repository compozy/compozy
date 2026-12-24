/** A run can have many visible lanes. At most this number of trace reads runs at one time. */
const SESSION_TRACE_CONCURRENCY = 4;

let running = 0;
const waiting: (() => void)[] = [];

/** Runs one trace read when a place is free. An aborted read leaves the queue. */
export async function withSessionTraceGate<T>(
  read: () => Promise<T>,
  signal?: AbortSignal
): Promise<T> {
  signal?.throwIfAborted();
  if (running < SESSION_TRACE_CONCURRENCY) running += 1;
  else await waitForPlace(signal);
  try {
    return await read();
  } finally {
    // The place goes directly to the next read, so the count does not change.
    const next = waiting.shift();
    if (next) next();
    else running -= 1;
  }
}

function waitForPlace(signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const enter = () => {
      signal?.removeEventListener("abort", leave);
      resolve();
    };
    const leave = () => {
      const index = waiting.indexOf(enter);
      if (index >= 0) waiting.splice(index, 1);
      reject(signal?.reason);
    };
    waiting.push(enter);
    signal?.addEventListener("abort", leave, { once: true });
  });
}
