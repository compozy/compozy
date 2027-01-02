import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
import { join } from "node:path";

import { detectorPath } from "./detector";

export function compileDetector(directory: string, proof = false): void {
  const platform = process.platform;
  if (platform !== "darwin" && platform !== "win32" && platform !== "linux") {
    throw new Error("unsupported_input_platform");
  }
  mkdirSync(directory, { recursive: true });
  const libraries =
    platform === "darwin"
      ? ["-framework", "ApplicationServices"]
      : platform === "linux"
        ? ["-Wl,-Bstatic", "-lXRes", "-Wl,-Bdynamic", "-lXext", "-lXi", "-lX11", "-pthread"]
        : ["-luser32", "-ladvapi32", "-lwtsapi32", "-lshell32", "-lversion"];
  const compile = (sources: string[], output: string, extra: string[] = []) => {
    execFileSync(
      platform === "win32" ? "clang" : "cc",
      ["-std=c11", "-O2", ...sources, ...libraries, ...extra, "-o", output],
      { cwd: join(import.meta.dir, "input"), stdio: "inherit", timeout: 60_000 }
    );
  };
  const guard = platform === "darwin" ? [] : ["guard-" + platform + ".c"];
  compile(
    ["main.c", platform + ".c", ...guard],
    detectorPath(directory),
    proof ? ["-DCOMPOZY_PROOF"] : []
  );
  if (proof) {
    compile(["inject.c"], injectorPath(directory), platform === "linux" ? ["-lXtst"] : []);
  }
}

export function injectorPath(directory: string): string {
  return join(directory, process.platform === "win32" ? "inject.exe" : "inject");
}
