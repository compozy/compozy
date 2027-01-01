import { join } from "node:path";
import { createInterface } from "node:readline";
import type { Duplex } from "node:stream";

import { openNativeAppTransport } from "../browser/uds-transport";
import { watchInput } from "./detector";
import { MacDriver } from "./mac-driver";
import type { Command, Result } from "./protocol";

type Request = Command & { quiet_ms: number };
type State = Awaited<ReturnType<MacDriver["status"]>>;
type Reply = Result | { status: State };

class DesktopInput {
  private generation = 0;
  private lastInput = -Infinity;
  private ready = false;
  private failed = false;
  private observer: (() => void) | undefined;
  private driver: MacDriver | undefined;
  private closing = Promise.resolve();
  private directory = join(process.resourcesPath, "native-apps");
  private running = false;
  private cached: State | undefined;
  private current: Promise<State> | undefined;
  constructor(private readonly physical: () => void) {}

  stop() {
    this.generation++;
    this.observer?.();
    this.observer = undefined;
    this.ready = false;
    this.failed = false;
    const old = this.driver;
    this.current = undefined;
    this.cached = undefined;
    this.driver = undefined;
    if (old)
      this.closing = old.close().catch(() => {
        this.failed = true;
      });
  }

  private start() {
    if (this.driver) return this.driver;
    this.observer = watchInput(this.directory, {
      ready: () => {
        this.ready = true;
        this.lastInput = performance.now();
      },
      input: sample => {
        if (sample.origin !== "physical") return;
        this.generation++;
        this.lastInput = performance.now();
        this.physical();
      },
      unavailable: () => {
        this.failed = true;
        this.ready = false;
        this.generation++;
        this.physical();
      },
    });
    this.driver = new MacDriver(this.directory);
    return this.driver;
  }

  async run(command: Request | { op: "status"; quiet_ms: number }): Promise<Reply> {
    const generation = this.generation;
    await this.closing;
    if (generation !== this.generation) return { error: { code: "operator_active" } };
    const driver = this.start();
    const busy = () => performance.now() - this.lastInput < command.quiet_ms;
    if (command.op === "status") {
      if (this.running) return { status: this.cached ?? { state: "ready", apps: [] } };
      this.current ??= driver.status().finally(() => {
        this.current = undefined;
      });
      const current = await this.current;
      if (driver !== this.driver) return { status: { state: "driver_stopped", apps: [] } };
      const status = { ...current };
      if (current.permissions && (this.ready || this.failed)) {
        status.permissions = {
          ...current.permissions,
          input_monitoring:
            this.ready && !this.failed && current.permissions.input_monitoring !== false,
        };
      }
      this.cached = status;
      if (status.state !== "ready") return { status };
      if (this.failed)
        return {
          status: { ...status, state: "permission_missing", permission: "input_monitoring" },
        };
      if (!this.ready) return { status: { ...status, state: "driver_stopped" } };
      return { status: { ...status, state: busy() ? "operator_active" : "ready" } };
    }
    await this.current;
    const input = command.op === "open" || command.op === "act";
    const check = () => {
      if (generation !== this.generation || (input && (!this.ready || busy())))
        throw new Error("operator_active");
    };
    if (input && !this.ready) {
      if (this.failed) return { error: { code: "permission_missing" } };
      return { error: { code: "operator_active" } };
    }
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
  if (process.platform !== "darwin" || !process.resourcesPath || browser.destroyed) return;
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
