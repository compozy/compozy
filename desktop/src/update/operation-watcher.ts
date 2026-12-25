import { watch, type FSWatcher } from "node:fs";
import { readFile, stat } from "node:fs/promises";
import { basename, dirname } from "node:path";

import { parseUpdateOperation, type UpdateOperation } from "./operation-contract";

const MAXIMUM_OPERATION_BYTES = 1024 * 1024;
const DEFAULT_IDLE_POLL_INTERVAL_MS = 60_000;

function isMissingFile(error: unknown): boolean {
  return error instanceof Error && "code" in error && error.code === "ENOENT";
}

/** Reads the operation from the file data. `null` is a file that is too large to read. */
function decodeOperation(data: Buffer | null): UpdateOperation {
  if (!data || data.byteLength > MAXIMUM_OPERATION_BYTES) {
    throw new Error("The update operation exceeds its size limit.");
  }
  return parseUpdateOperation(JSON.parse(data.toString("utf8")) as unknown);
}

export class OperationWatcher {
  readonly #path: string;
  readonly #pollIntervalMs: number;
  readonly #idlePollIntervalMs: number;
  readonly #onOperation: (operation: UpdateOperation | null) => Promise<boolean>;
  readonly #onError: (error: Error) => void;
  #watcher: FSWatcher | null = null;
  #timer: NodeJS.Timeout | null = null;
  #running = false;
  #watchHealthy = false;
  #pendingRetry = false;
  #reading = false;
  #rerun = false;
  #rerunForce = false;
  #lastRevision = "";
  #lastStatKey = "";
  /** The file version that is not a valid operation. A new read helps only after it changes. */
  #unreadableStatKey = "";

  constructor(options: {
    path: string;
    pollIntervalMs: number;
    idlePollIntervalMs?: number;
    onOperation: (operation: UpdateOperation | null) => Promise<boolean>;
    onError: (error: Error) => void;
  }) {
    this.#path = options.path;
    this.#pollIntervalMs = options.pollIntervalMs;
    this.#idlePollIntervalMs =
      options.idlePollIntervalMs ?? Math.max(options.pollIntervalMs, DEFAULT_IDLE_POLL_INTERVAL_MS);
    this.#onOperation = options.onOperation;
    this.#onError = options.onError;
  }

  start(): void {
    if (this.#running) return;
    this.#running = true;
    const parent = dirname(this.#path);
    const filename = basename(this.#path);
    try {
      this.#watcher = watch(parent, (_event, changed) => {
        if (changed === null || changed === filename) void this.#readLatest(true);
      });
      this.#watchHealthy = true;
      this.#watcher.on("error", error => {
        this.#watchHealthy = false;
        this.#reschedule();
        this.#onError(error);
      });
    } catch (error) {
      this.#watchHealthy = false;
      this.#onError(error instanceof Error ? error : new Error(String(error)));
    }
    void this.#readLatest(true).finally(() => this.#scheduleNext());
  }

  stop(): void {
    this.#running = false;
    this.#watchHealthy = false;
    this.#watcher?.close();
    this.#watcher = null;
    if (this.#timer) clearTimeout(this.#timer);
    this.#timer = null;
  }

  #nextIntervalMs(): number {
    return this.#watchHealthy && !this.#pendingRetry
      ? this.#idlePollIntervalMs
      : this.#pollIntervalMs;
  }

  #reschedule(): void {
    if (!this.#running) return;
    if (this.#timer) {
      clearTimeout(this.#timer);
      this.#timer = null;
    }
    this.#scheduleNext();
  }

  #scheduleNext(): void {
    if (!this.#running || this.#timer) return;
    this.#timer = setTimeout(() => {
      this.#timer = null;
      void this.#readLatest(false).finally(() => this.#scheduleNext());
    }, this.#nextIntervalMs());
    this.#timer.unref();
  }

  async #readLatest(force: boolean): Promise<void> {
    if (!this.#running) return;
    if (this.#reading) {
      this.#rerun = true;
      if (force) this.#rerunForce = true;
      return;
    }
    this.#reading = true;
    const wasPendingRetry = this.#pendingRetry;
    let nextForce = force;
    try {
      do {
        this.#rerun = false;
        this.#rerunForce = false;
        await this.#readOnce(nextForce);
        nextForce = this.#rerunForce;
      } while (this.#rerun && this.#running);
    } finally {
      this.#reading = false;
      if (this.#running && wasPendingRetry !== this.#pendingRetry && this.#timer) {
        this.#reschedule();
      }
    }
  }

  async #readOnce(force: boolean): Promise<void> {
    try {
      const info = await stat(this.#path);
      const statKey = `${info.ino}:${info.size}:${info.mtimeMs}:${info.ctimeMs}`;
      if (statKey === this.#unreadableStatKey) return;
      if (!force && !this.#pendingRetry && statKey === this.#lastStatKey) return;
      const data = info.size > MAXIMUM_OPERATION_BYTES ? null : await readFile(this.#path);
      let operation: UpdateOperation;
      try {
        operation = decodeOperation(data);
      } catch (error) {
        this.#unreadableStatKey = statKey;
        this.#pendingRetry = false;
        this.#onError(error instanceof Error ? error : new Error(String(error)));
        return;
      }
      const revision = `${operation.operation_id}:${operation.revision}`;
      if (revision === this.#lastRevision && !this.#pendingRetry) {
        this.#lastStatKey = statKey;
        return;
      }
      const handled = await this.#onOperation(operation);
      if (handled) {
        this.#lastRevision = revision;
        this.#lastStatKey = statKey;
        this.#pendingRetry = false;
      } else {
        this.#pendingRetry = true;
      }
    } catch (error) {
      if (isMissingFile(error)) {
        if (this.#lastRevision !== "missing" || this.#pendingRetry) {
          try {
            const handled = await this.#onOperation(null);
            if (handled) {
              this.#lastRevision = "missing";
              this.#lastStatKey = "missing";
              this.#pendingRetry = false;
            } else {
              this.#pendingRetry = true;
            }
          } catch (handlerError) {
            this.#pendingRetry = true;
            this.#onError(
              handlerError instanceof Error ? handlerError : new Error(String(handlerError))
            );
          }
        } else {
          this.#lastStatKey = "missing";
        }
        return;
      }
      this.#pendingRetry = true;
      this.#onError(error instanceof Error ? error : new Error(String(error)));
    }
  }
}
