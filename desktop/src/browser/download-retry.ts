import type { DownloadItem } from "electron";

/** About two minutes without a new byte: 1, 2, 4, 8, 16 and three times 30 seconds. */
const retryLimit = 8;
const longestPause = 30_000;

/**
 * Resumes an interrupted download after a pause. Chromium sees a person in each resume of the app, so
 * its own limit of attempts never applies.
 */
export function downloadRetry(item: DownloadItem) {
  let attempts = 0;
  let most = 0;
  let abandoned = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let expired = false;
  // Small bursts can reset the stall counter forever. Bound each transfer independently.
  const deadline = setTimeout(() => {
    expired = true;
    clearTimeout(timer);
    item.cancel();
  }, 30 * 60_000);
  return {
    get expired() {
      return expired;
    },
    interrupted() {
      if (timer || expired) return;
      const received = item.getReceivedBytes();
      if (received > most) {
        most = received;
        attempts = 0;
      }
      if (abandoned || attempts >= retryLimit || !item.canResume()) {
        item.cancel();
        return;
      }
      timer = setTimeout(
        () => {
          timer = undefined;
          item.resume();
        },
        Math.min(longestPause, 1_000 * 2 ** attempts++)
      );
    },
    /** Without its window, a download can end, but it does not wait for its server. */
    abandon() {
      abandoned = true;
      if (timer) item.cancel();
    },
    stop() {
      clearTimeout(deadline);
      clearTimeout(timer);
      timer = undefined;
    },
  };
}
