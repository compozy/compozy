import type { ProcessMetric } from "electron";

import { validDaemonOrigin } from "../bootstrap/bootstrap-event";
import { daemonFetcher } from "../bootstrap/runtime-health-monitor";

const processTypes = {
  Browser: "browser",
  Tab: "renderer",
  GPU: "gpu",
  Utility: "utility",
  Zygote: "zygote",
  "Sandbox helper": "sandbox",
  "Pepper Plugin": "plugin",
  "Pepper Plugin Broker": "plugin",
  Unknown: "other",
} as const satisfies Record<ProcessMetric["type"], string>;

interface ProcessUsage {
  type: ProcessMetric["type"];
  cpu: Pick<ProcessMetric["cpu"], "percentCPUUsage">;
  memory: Pick<ProcessMetric["memory"], "workingSetSize">;
}

// The runtime owns one sampling interval. Restarting bootstrap cancels the previous destination.
export function monitorProcessPerformance(origin: string, read: () => ProcessUsage[]): () => void {
  if (!validDaemonOrigin(origin)) return () => undefined;
  const url = new URL("/api/client-performance", origin).href;
  const send = daemonFetcher(origin);
  const controller = new AbortController();
  let pending = false;
  let cursor = 0;

  try {
    // Electron reports zero CPU on the first call. Start the measurement window now.
    read();
  } catch {
    return () => undefined;
  }
  const timer = setInterval(() => {
    if (pending) return;
    pending = true;
    void sample()
      .catch(() => undefined)
      .finally(() => {
        pending = false;
      });
  }, 60_000);
  timer.unref();

  function stop() {
    clearInterval(timer);
    controller.abort();
  }

  async function sample() {
    const metrics = read();
    if (!metrics.length) return;
    // Rotate in large installations so the first 64 processes cannot starve the rest.
    const count = Math.min(metrics.length, 64);
    const processes = [];
    for (let i = 0; i < count; i++) {
      const entry = metrics[(cursor + i) % metrics.length];
      if (!entry) continue;
      const cpu = entry.cpu.percentCPUUsage;
      const bytes = entry.memory.workingSetSize * 1024;
      if (!Number.isFinite(cpu) || cpu < 0 || !Number.isSafeInteger(bytes) || bytes < 0) continue;
      processes.push({
        process_type: Object.hasOwn(processTypes, entry.type) ? processTypes[entry.type] : "other",
        cpu_percent: cpu,
        memory_bytes: bytes,
      });
    }
    cursor = (cursor + count) % metrics.length;
    if (!processes.length) return;
    const response = await send(url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      redirect: "error",
      signal: AbortSignal.any([controller.signal, AbortSignal.timeout(3000)]),
      body: JSON.stringify({ processes }),
    });
    if (response.status === 404 || response.status === 405) stop();
    await response.body?.cancel();
  }
  return stop;
}
