// SC-010. Run this file only on an isolated desktop.
import { execFileSync, spawn } from "node:child_process";
import { closeSync, mkdirSync, openSync, writeSync } from "node:fs";
import { join } from "node:path";

import { compileDetector, injectorPath } from "./build-detector";
import { detectorPath, watchInput, type InputSample } from "./detector";

const mode = process.argv[2];
if (
  mode !== "synthetic" &&
  mode !== "physical" &&
  !(mode === "quartz" && process.platform === "darwin")
) {
  throw new Error("usage: bun desktop/src/native-apps/proof.ts physical|synthetic|quartz");
}

const output = join(import.meta.dir, "../../.artifacts/sc-010");
mkdirSync(output, { recursive: true });
const path = join(output, `${process.platform}-${process.arch}-${mode}.jsonl`);
const file = openSync(path, "w", 0o600);
const expected = mode === "physical" ? "physical" : "synthetic";
const counts = { keyboard: 0, mouse: 0 };
let errors = 0;
let total = 0;

function record(sample: InputSample) {
  const expectedDevice = total % 2 === 0 ? "keyboard" : "mouse";
  const correct =
    sample.origin === expected && (expected === "physical" || sample.device === expectedDevice);
  if (!correct) errors++;
  counts[sample.device]++;
  total++;
  writeSync(file, JSON.stringify({ index: total, expected, ...sample, correct }) + "\n");
}

function live(): Promise<void> {
  return new Promise((resolve, reject) => {
    let timer: ReturnType<typeof setTimeout> | undefined;
    let injector: ReturnType<typeof spawn> | undefined;
    let finished = false;
    function finish(reason?: string) {
      if (finished) return;
      finished = true;
      clearTimeout(timer);
      stop();
      injector?.kill();
      if (reason) reject(new Error(reason));
      else resolve();
    }
    if (process.platform !== "darwin" && mode === "synthetic") {
      execFileSync(detectorPath(output), ["--proof"], { timeout: 5_000 });
    }
    const stop = watchInput(output, {
      unavailable: () => finish("input_detector_unavailable"),
      input: record,
      ready() {
        if (expected === "physical") {
          console.log(
            "Type in a blank editor and move the mouse for two minutes. Use at least 125 short keystrokes."
          );
          console.log(
            "Digite em um editor vazio e mova o mouse por dois minutos. Pressione teclas brevemente pelo menos 125 vezes."
          );
          timer = setTimeout(() => finish(), 120_000);
          return;
        }
        injector = spawn(injectorPath(output), [], { stdio: "ignore", windowsHide: true });
        timer = setTimeout(() => finish("injection_timeout"), 30_000);
        injector.once("error", () => finish("injection_failed"));
        injector.once("exit", code => {
          if (finished) return;
          clearTimeout(timer);
          injector = undefined;
          if (code !== 0) finish("injection_failed");
          // Allow pending callbacks to arrive. Extra events also fail the proof.
          else timer = setTimeout(() => finish(), 1000);
        });
      },
    });
  });
}

let failure: string | undefined;
try {
  compileDetector(output, mode !== "physical");
  if (mode === "quartz") {
    const lines = execFileSync(injectorPath(output), ["--quartz"], {
      encoding: "utf8",
      timeout: 15_000,
    });
    for (const line of lines.trimEnd().split("\n")) {
      const [device, origin] = line.split(" ");
      if (
        (device !== "keyboard" && device !== "mouse") ||
        (origin !== "physical" && origin !== "synthetic")
      )
        throw new Error("invalid_quartz_sample");
      record({ device, origin });
    }
  } else {
    await live();
  }
} catch (error) {
  failure = error instanceof Error ? error.message : "input_proof_failed";
}
const complete =
  expected === "physical" ? counts.keyboard >= 250 && counts.mouse >= 250 : total === 500;
const result = !failure && complete && errors === 0 ? "PASS" : "FAIL";
const summary = {
  result,
  platform: process.platform,
  arch: process.arch,
  mode,
  total,
  counts,
  errors,
  complete,
  failure,
};
writeSync(file, JSON.stringify(summary) + "\n");
closeSync(file);
console.log(result, path, JSON.stringify(summary));
if (result === "FAIL") process.exitCode = 1;
