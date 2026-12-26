import { Console } from "node:console";

import type {
  CloseCallback,
  ExtensionOptions,
  ExtensionSession,
  ReadyCallback,
} from "./extension-contract.js";
import { writeExtensionError } from "./extension-context.js";
import type { HostAPI } from "./host-api.js";

/** The process belongs to the SDK only when it creates the default stdio transport. */
export class ExtensionLifecycle {
  private readonly stop = new AbortController();
  private readonly callbacks = new Set<ReadyCallback>();
  private readonly cleanup = new Set<CloseCallback>();
  private readonly active = new Set<Promise<void>>();
  private readonly requests = new Map<AbortController, Promise<unknown>>();
  private exitScheduled = false;
  private shutdownDeadline = Number.POSITIVE_INFINITY;
  private initialized?: { host: HostAPI; session: ExtensionSession };
  private closing?: Promise<void>;
  private ownsProcess: boolean;

  public constructor(private readonly options: ExtensionOptions) {
    this.ownsProcess = !options.transport && !options.describeProcess;
  }

  public useCustomTransport(): void {
    this.ownsProcess = false;
  }

  public reserveStdout(): void {
    if (!this.ownsProcess) return;
    // React detects console.timeStamp before start(). Keep Node's inspector methods and redirect only the writers.
    Object.assign(globalThis.console, new Console(process.stderr, process.stderr));
  }

  public onReady(callback: ReadyCallback): void {
    if (this.stop.signal.aborted || this.callbacks.has(callback)) return;
    this.callbacks.add(callback);
    if (this.initialized) queueMicrotask(() => void this.run(callback));
  }

  public onClose(callback: CloseCallback): void {
    if (!this.stop.signal.aborted) this.cleanup.add(callback);
  }

  public async ready(host: HostAPI, session: ExtensionSession): Promise<void> {
    this.initialized = { host, session };
    // onReady schedules later registrations itself, including ones made by a running callback.
    const initialCallbacks = Array.from(this.callbacks);
    for (const callback of initialCallbacks) {
      if (this.options.readyMode === "background") void this.run(callback);
      else await this.run(callback);
    }
  }

  private async run(callback: ReadyCallback): Promise<void> {
    if (this.stop.signal.aborted || !this.initialized) return;
    const { host, session } = this.initialized;
    const { signal } = this.stop;
    const task = Promise.resolve().then(() => callback(host, session, { signal }));
    this.active.add(task);
    try {
      await task;
    } catch (error) {
      if (!signal.aborted || signal.reason !== error) {
        writeExtensionError(
          this.options.stderr ?? process.stderr,
          "onReady callback failed",
          error
        );
      }
    } finally {
      this.active.delete(task);
    }
  }

  public async request(
    method: string,
    parent: AbortSignal,
    dispatch: (signal: AbortSignal) => Promise<unknown>
  ): Promise<unknown> {
    if (method === "shutdown" || method === "initialize" || this.stop.signal.aborted)
      return dispatch(parent);
    const controller = new AbortController();
    const abort = () => controller.abort(parent.reason);
    if (parent.aborted) abort();
    else parent.addEventListener("abort", abort, { once: true });
    const request = dispatch(controller.signal);
    this.requests.set(controller, request);
    try {
      return await request;
    } finally {
      this.requests.delete(controller);
      parent.removeEventListener("abort", abort);
    }
  }

  public close(deadlineMs: number): Promise<void> {
    return (this.closing ??= this.drain(deadlineMs));
  }

  private async drain(deadlineMs: number): Promise<void> {
    this.shutdownDeadline = performance.now() + deadlineMs;
    this.stop.abort();
    const tasks = [...this.cleanup].map(async callback => {
      try {
        await callback();
      } catch (error) {
        writeExtensionError(
          this.options.stderr ?? process.stderr,
          "onClose callback failed",
          error
        );
      }
    });
    this.cleanup.clear();
    this.callbacks.clear();
    // Leave the host time to receive the reply and close stdin.
    const budget = Math.max(
      1,
      this.shutdownDeadline - performance.now() - Math.min(1000, deadlineMs / 5)
    );
    const cancel = setTimeout(() => {
      for (const controller of this.requests.keys()) controller.abort();
    }, budget / 2).unref();
    let deadline: NodeJS.Timeout | undefined;
    try {
      await Promise.race([
        Promise.allSettled([...tasks, ...this.active, ...this.requests.values()]),
        new Promise<void>(resolve => {
          deadline = setTimeout(resolve, budget).unref();
        }),
      ]);
    } finally {
      clearTimeout(cancel);
      clearTimeout(deadline);
    }
  }

  public exitIfBusy(): void {
    if (this.ownsProcess && this.options.exitOnClose !== false && !this.exitScheduled) {
      this.exitScheduled = true;
      // Split the remaining time between the reply flush and the host's exit wait.
      const remaining = this.shutdownDeadline - performance.now();
      const delay = Math.max(1, Math.min(1000, remaining / 2));
      setTimeout(() => process.exit(process.exitCode ?? 0), delay).unref();
    }
  }
}
