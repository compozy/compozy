import type { App } from "electron";

import type { DesktopLogger } from "./desktop-logger";

/**
 * Records the failures that no caller handles: errors of the main process, and child processes of
 * Chromium that end, such as the GPU process. A rejection does not stop the app. An uncaught error
 * keeps the default behavior of Electron, which shows it.
 */
export function logProcessErrors(app: Pick<App, "on">, logger: Pick<DesktopLogger, "error">): void {
  process.on("uncaughtExceptionMonitor", error => {
    logger.error("uncaught error in the main process", error);
  });
  process.on("unhandledRejection", reason => {
    logger.error("unhandled rejection in the main process", reason);
  });
  app.on("child-process-gone", (_event, { type, name, reason, exitCode }) => {
    if (reason === "clean-exit") return;
    logger.error(
      "desktop child process exited",
      new Error(`${name ?? type}: ${reason} (exit code ${exitCode}).`)
    );
  });
}
