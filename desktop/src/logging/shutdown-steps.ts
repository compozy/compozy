import type { DesktopLogger } from "./desktop-logger";

const SLOW_STEP_MS = 1_000;

/**
 * Runs the shutdown steps in order. A step that fails does not stop the next one. The log gets one
 * summary, a line for each step that failed, and a line for each step that still runs after one
 * second, so a shutdown that hangs names its step.
 */
export class ShutdownSteps {
  readonly #logger: Pick<DesktopLogger, "info" | "error" | "flush">;
  readonly #startedAt = Date.now();
  readonly #errors: Error[] = [];
  readonly #failed: string[] = [];
  #steps = 0;

  constructor(logger: Pick<DesktopLogger, "info" | "error" | "flush">) {
    this.#logger = logger;
  }

  /** Resolves `false` when the step failed. */
  async run(name: string, step: () => void | Promise<void>): Promise<boolean> {
    this.#steps += 1;
    const slow = setTimeout(() => {
      this.#logger.info("desktop shutdown step still running", { step: name });
    }, SLOW_STEP_MS);
    try {
      await step();
      return true;
    } catch (error) {
      this.#logger.error("desktop shutdown step failed", error, { step: name });
      this.#errors.push(error instanceof Error ? error : new Error(String(error)));
      this.#failed.push(name);
      return false;
    } finally {
      clearTimeout(slow);
    }
  }

  /** Writes the summary to the disk, then rejects when a step failed. */
  async finish(): Promise<void> {
    this.#logger.info("desktop shutdown completed", {
      steps: this.#steps,
      failed: this.#failed,
      duration_ms: Date.now() - this.#startedAt,
    });
    await this.#logger.flush();
    if (this.#errors.length === 1) throw this.#errors[0];
    if (this.#errors.length > 1) {
      throw new AggregateError(this.#errors, "Desktop cleanup failed.");
    }
  }
}
