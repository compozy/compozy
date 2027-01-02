import { join } from "node:path";
import { createInterface } from "node:readline";
import type { Duplex } from "node:stream";

import { openNativeAppTransport } from "../browser/uds-transport";
import { watchInput } from "./detector";
import { environmentRefusal } from "./x11";
import { DesktopDriver } from "./desktop-driver";
import type { Command, Result } from "./protocol";

type Request = Command & { quiet_ms: number };
type State = Awaited<ReturnType<DesktopDriver["status"]>>;
type Reply = Result | { status: State };

const observerRetryMs = 1000;

export class DesktopInput {
  private generation = 0;
  private lastInput = -Infinity;
  private ready = false;
  private retryAt = 0;
  private closeFailed = false;
  private observer: (() => void) | undefined;
  private driver: DesktopDriver | undefined;
  private closing = Promise.resolve();
  private running = false;
  private cached: State | undefined;
  private current: Promise<State> | undefined;
  private missing: State | undefined;
  constructor(
    private readonly physical: () => void,
    private readonly directory = join(process.resourcesPath, "native-apps"),
    private readonly platform = process.platform
  ) {}

  stop() {
    this.retire();
  }

  private retire(failed = false) {
    const pending = failed && this.platform === "darwin" ? this.current : undefined;
    this.missing = failed && this.cached?.state === "permission_missing" ? this.cached : undefined;
    this.generation++;
    this.observer?.();
    this.observer = undefined;
    this.ready = false;
    this.closeFailed = false;
    const old = this.driver;
    this.current = undefined;
    this.cached = undefined;
    this.driver = undefined;
    if (!old) return;
    // Revoke input immediately. Let the read-only macOS probe finish before closing its socket.
    const generation = this.generation;
    const close = pending ? this.closeAfterProbe(old, pending, generation) : old.close();
    this.closing = close.catch(() => {
      this.closeFailed = true;
    });
  }

  private async closeAfterProbe(old: DesktopDriver, probe: Promise<State>, generation: number) {
    try {
      const status = await probe;
      if (this.generation === generation && status.state === "permission_missing") {
        this.missing = status;
      }
    } finally {
      await old.close();
    }
  }

  private start() {
    if (this.driver) return this.driver;
    this.missing = undefined;
    const driver = new DesktopDriver(this.directory, this.platform);
    this.driver = driver;
    this.observer = watchInput(this.directory, {
      ready: () => {
        if (driver !== this.driver) return;
        this.ready = true;
        this.cached = undefined;
        this.lastInput = performance.now();
      },
      input: sample => {
        if (driver !== this.driver || sample.origin !== "physical") return;
        this.generation++;
        this.lastInput = performance.now();
        this.physical();
      },
      unavailable: () => {
        if (driver !== this.driver) return;
        this.retryAt = performance.now() + observerRetryMs;
        this.retire(true);
        this.physical();
      },
    });
    return driver;
  }

  async run(command: Request | { op: "status"; quiet_ms: number }): Promise<Reply> {
    const generation = this.generation;
    await this.closing;
    if (generation !== this.generation) return { error: { code: "operator_active" } };
    if (this.platform === "linux") {
      const state = environmentRefusal(process.env);
      if (state)
        return command.op === "status"
          ? { status: { state, apps: [] } }
          : { error: { code: state } };
    }
    if (this.closeFailed || performance.now() < this.retryAt) {
      const state =
        this.platform === "darwin" && !this.closeFailed ? "permission_missing" : "driver_stopped";
      return command.op === "status"
        ? { status: this.missing ?? { state, apps: [] } }
        : { error: { code: state } };
    }
    const driver = this.start();
    const busy = () => performance.now() - this.lastInput < command.quiet_ms;
    if (command.op === "status") {
      if (this.running) return { status: this.cached ?? { state: "ready", apps: [] } };
      this.current ??= driver
        .status(() => driver === this.driver && this.ready)
        .finally(() => {
          if (driver === this.driver) this.current = undefined;
        });
      const status = await this.current;
      if (driver !== this.driver) {
        await this.closing;
        return { status: this.missing ?? { state: "driver_stopped", apps: [] } };
      }
      this.cached = status;
      if (status.state !== "ready") return { status };
      return { status: { ...status, state: busy() ? "operator_active" : "ready" } };
    }
    if (!this.current && !this.cached) {
      this.current = driver
        .status(() => driver === this.driver && this.ready)
        .finally(() => {
          if (driver === this.driver) this.current = undefined;
        });
    }
    const fresh = await this.current;
    if (fresh && driver === this.driver) this.cached = fresh;
    const input = command.op === "open" || command.op === "act";
    const check = () => {
      if (generation !== this.generation || (input && (!this.ready || busy())))
        throw new Error("operator_active");
    };
    const state = this.cached?.state;
    if (state && state !== "ready" && state !== "operator_active") {
      this.cached = undefined;
      return { error: { code: state } };
    }
    if (!this.ready || driver !== this.driver) return { error: { code: "operator_active" } };
    check();
    this.running = true;
    try {
      return await driver.execute(command, check);
    } finally {
      this.running = false;
    }
  }
}

function present(reply: Reply) {
  if (!("error" in reply) || !reply.error) return reply;
  const { code, characters_sent = 0, effect_may_have_committed = false } = reply.error;
  return { error: { code, reason: code, details: { characters_sent }, effect_may_have_committed } };
}

function serve(stream: Duplex) {
  const send = (value: unknown) => {
    if (stream.destroyed) return;
    const line = JSON.stringify(value);
    if (Buffer.byteLength(line) > 2 * 1024 * 1024 || stream.writableLength > 2 * 1024 * 1024) {
      stream.destroy();
      return;
    }
    stream.write(line);
  };
  const desktop = new DesktopInput(() => send({ event: "physical" }));
  const lines = createInterface({ input: stream });
  const close = () => {
    lines.close();
    desktop.stop();
  };
  stream.once("close", close);
  stream.once("end", () => stream.destroy());
  stream.once("error", () => stream.destroy());
  lines.once("error", () => stream.destroy());
  lines.on("line", line => {
    try {
      if (Buffer.byteLength(line) > 512 * 1024) throw new Error("invalid_command");
      const frame = JSON.parse(line);
      if (frame.event === "stop") {
        desktop.stop();
        return;
      }
      const { id, command } = frame;
      if (
        typeof id !== "string" ||
        !command ||
        !["status", "windows", "snapshot", "act", "open"].includes(command.op) ||
        (command.op !== "status" && !Number.isSafeInteger(command.deadline_ms)) ||
        !Number.isFinite(command.quiet_ms) ||
        command.quiet_ms < 1000 ||
        command.quiet_ms > 60000
      )
        throw new Error("invalid_command");
      void desktop.run(command).then(
        result => send({ id, result: present(result) }),
        error => {
          const interrupted = error instanceof Error && error.message === "operator_active";
          send({
            id,
            result: {
              error: {
                code: interrupted ? "operator_active" : "driver_stopped",
                effect_may_have_committed:
                  !interrupted && (command.op === "act" || command.op === "open"),
              },
            },
          });
        }
      );
    } catch {
      stream.destroy();
    }
  });
}

// A desktop can have several product windows. Only one connection owns the shared input devices.
const products = new Map<Duplex, number>();
let owner: AbortController | undefined;

export function attachDesktopApps(product: number, browser: Duplex) {
  if (
    !["darwin", "win32", "linux"].includes(process.platform) ||
    !process.resourcesPath ||
    browser.destroyed
  )
    return;
  products.set(browser, product);
  browser.once("close", () => {
    products.delete(browser);
    if (!products.size) owner?.abort();
  });
  connect();
}

function connect() {
  if (owner || !products.size) return;
  const product = products.values().next().value;
  if (product === undefined) return;
  const lifetime = new AbortController();
  owner = lifetime;
  const retry = () => {
    if (owner !== lifetime) return;
    owner = undefined;
    if (products.size) setTimeout(connect, 2000).unref();
  };
  void openNativeAppTransport(product, lifetime.signal).then(stream => {
    stream.once("close", retry);
    if (lifetime.signal.aborted) {
      stream.destroy();
      return;
    }
    lifetime.signal.addEventListener("abort", () => stream.destroy(), { once: true });
    serve(stream);
  }, retry);
}
