import { spawn } from "node:child_process";
import { join } from "node:path";
import { createInterface } from "node:readline";

export interface InputSample {
  readonly device: "keyboard" | "mouse";
  readonly origin: "physical" | "synthetic";
}

export interface InputObserver {
  ready(): void;
  input(sample: InputSample): void;
  unavailable(): void;
}

export function detectorPath(directory: string): string {
  return join(directory, process.platform === "win32" ? "input-detector.exe" : "input-detector");
}

/** Start one observer per desktop. Block actions before ready and after unavailable. */
export function watchInput(directory: string, observer: InputObserver): () => void {
  const child = spawn(detectorPath(directory), [], {
    windowsHide: true,
    stdio: ["pipe", "pipe", "ignore"],
  });
  const lines = createInterface({ input: child.stdout });
  let ready = false;
  let stopped = false;
  const startup = setTimeout(fail, 10_000);

  function stop() {
    if (stopped) return;
    stopped = true;
    clearTimeout(startup);
    lines.close();
    child.stdin.destroy();
    child.kill();
  }

  function fail() {
    if (stopped) return;
    stop();
    observer.unavailable();
  }

  child.once("error", fail);
  child.once("exit", fail);
  lines.once("close", fail);
  lines.once("error", fail);
  lines.on("line", (line: string) => {
    if (stopped) return;
    if (line === "ready" && !ready) {
      ready = true;
      clearTimeout(startup);
      observer.ready();
      return;
    }
    const [device, origin, extra] = line.split(" ");
    if (
      !ready ||
      extra !== undefined ||
      (device !== "keyboard" && device !== "mouse") ||
      (origin !== "physical" && origin !== "synthetic")
    ) {
      fail();
      return;
    }
    observer.input({ device, origin });
  });
  return stop;
}
