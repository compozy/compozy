import { readFile, unlink, writeFile } from "node:fs/promises";
import { join } from "node:path";

import type { DesktopInstance } from "./fixtures";

const categories = ["cc", "gpu", "viz", "renderer.scheduler"];
const eventNames = new Set([
  "BeginFrame",
  "BeginMainFrame",
  "DrawFrame",
  "Display::DrawAndSwap",
  "LayerTreeHost::UpdateLayers",
  "LayerTreeHostImpl::DrawLayers",
  "PipelineReporter",
  "RasterTask",
  "RunTask",
]);

// Keep only timing fields. Chromium can add host metadata even with argument filtering.
export function timingEvents(input: unknown) {
  if (!Array.isArray(input)) throw new Error("Chromium returned no trace events.");
  const events = [];
  for (const event of input) {
    if (!event || !categories.includes(event.cat) || !["X", "B", "E", "I", "i"].includes(event.ph))
      continue;
    const { cat, ph, ts, pid, tid, dur } = event;
    if (![ts, pid, tid].every(Number.isFinite)) continue;
    events.push({
      cat,
      ph,
      ts,
      pid,
      tid,
      dur: Number.isFinite(dur) ? dur : undefined,
      name: eventNames.has(event.name) ? event.name : cat,
    });
  }
  if (!events.length) throw new Error("Chromium returned no frame timings.");
  return events;
}

export async function withContentTrace(
  desktop: DesktopInstance,
  output: string,
  run: () => Promise<void>
) {
  if (process.env.COMPOZY_DESKTOP_CONTENT_TRACE !== "1") return await run();
  const raw = join(desktop.home, "chromium-trace.json");
  await desktop.app.evaluate(
    ({ contentTracing }, included) =>
      contentTracing.startRecording({
        included_categories: included,
        enable_argument_filter: true,
        trace_buffer_size_in_kb: 8192,
      }),
    categories
  );
  try {
    await run();
  } finally {
    await desktop.app.evaluate(
      ({ contentTracing }, path) => contentTracing.stopRecording(path),
      raw
    );
    try {
      const { traceEvents } = JSON.parse(await readFile(raw, "utf8"));
      await writeFile(output, JSON.stringify({ traceEvents: timingEvents(traceEvents) }), {
        flag: "wx",
        mode: 0o600,
      });
    } finally {
      await unlink(raw);
    }
  }
}
