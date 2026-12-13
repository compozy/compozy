import { spawn } from "node:child_process";
import { createConnection, createServer } from "node:net";
import { createInterface } from "node:readline";

const runner = spawn("/demo/bin/remotetest", ["-scenario", "remote-demo"], {
  stdio: ["ignore", "pipe", "inherit"],
});
const lines = createInterface({ input: runner.stdout });
let listener;
lines.once("line", line => {
  const manifest = JSON.parse(line);
  const controller = new URL(manifest.controller.web_url);
  listener = createServer(browser => {
    const daemon = createConnection({ host: controller.hostname, port: Number(controller.port) });
    browser.on("error", () => daemon.destroy());
    daemon.on("error", () => browser.destroy());
    browser.on("close", () => daemon.destroy());
    daemon.on("close", () => browser.destroy());
    browser.pipe(daemon).pipe(browser);
  });
  listener.on("error", error => {
    console.error(error.message);
    process.exitCode = 1;
    runner.kill("SIGTERM");
  });
  listener.listen(8070, "0.0.0.0", () => {
    manifest.controller.web_url = process.env.DEMO_PUBLISHED_URL;
    manifest.runtime_container = process.env.DEMO_RUNTIME;
    console.log(JSON.stringify(manifest));
  });
});
process.on("SIGINT", () => runner.kill("SIGTERM"));
process.on("SIGTERM", () => runner.kill("SIGTERM"));
runner.once("exit", (code, signal) => {
  listener?.close();
  process.exitCode ??= code ?? (signal ? 1 : 0);
});
