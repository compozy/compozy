import { onINP, type INPMetricWithAttribution } from "web-vitals/attribution";

import type { FileRoutesByTo } from "@/routeTree.gen";
import { localPerformanceEndpoint, sendTimings, type Timing } from "../adapters/client-performance";

const batchSize = 8;
const intervalMs = 30_000;
const maxDurationMs = 600_000;

function milliseconds(value: number | undefined, duration: number): number {
  return Math.min(duration, Math.max(0, Math.round(value ?? 0)));
}

function interaction(
  { value, attribution }: INPMetricWithAttribution,
  route: Timing["route"]
): Timing {
  const duration = Math.round(value);
  const type = attribution.interactionType;
  return {
    kind: "interaction",
    route,
    source: type === "keyboard" || type === "pointer" ? type : "other",
    duration_ms: duration,
    script_ms: milliseconds(attribution.totalScriptDuration, duration),
    layout_ms: milliseconds(attribution.totalStyleAndLayoutDuration, duration),
  };
}

function scriptSource(type: string | undefined): Timing["source"] {
  switch (type) {
    case "classic-script":
    case "module-script":
    case "event-listener":
    case "user-callback":
    case "resolve-promise":
    case "reject-promise":
      return type;
    default:
      return "other";
  }
}

function longFrame(frame: PerformanceLongAnimationFrameTiming, route: Timing["route"]): Timing {
  let longest: PerformanceScriptTiming | undefined;
  let scriptMs = 0;
  let layoutMs =
    frame.styleAndLayoutStart > 0
      ? frame.startTime + frame.duration - frame.styleAndLayoutStart
      : 0;
  for (const script of frame.scripts) {
    if (!longest || script.duration > longest.duration) longest = script;
    layoutMs += script.forcedStyleAndLayoutDuration;
    scriptMs += script.duration - script.forcedStyleAndLayoutDuration;
  }
  const duration = Math.round(frame.duration);
  return {
    kind: "long_frame",
    route,
    source: layoutMs > scriptMs ? "layout" : scriptSource(longest?.invokerType),
    duration_ms: duration,
    script_ms: milliseconds(scriptMs, duration),
    layout_ms: milliseconds(layoutMs, duration),
  };
}

// The document owns the observers. A late callback can refer to an interaction before navigation.
export function installClientPerformance(
  router: { routesByPath: object; state: { matches: readonly { fullPath: string }[] } },
  subscribe: (changed: () => void) => () => void
): () => void {
  const endpoint = localPerformanceEndpoint();
  if (!endpoint || typeof PerformanceObserver === "undefined") return () => undefined;
  function currentRoute(): Timing["route"] {
    // TanStack fullPath is a template. Validate it against the static registry even on a miss.
    const fullPath = router.state.matches.at(-1)?.fullPath;
    if (!fullPath) return "other";
    const pattern = fullPath === "/" ? "/" : fullPath.replace(/\/$/u, "");
    return Object.hasOwn(router.routesByPath, pattern)
      ? (pattern as keyof FileRoutesByTo)
      : "other";
  }
  const routes = [{ at: 0, route: currentRoute() }];
  const unsubscribe = subscribe(() => {
    routes.push({ at: performance.now(), route: currentRoute() });
    if (routes.length > 16) routes.shift();
  });
  function routeAt(start: number | undefined): Timing["route"] {
    for (let i = routes.length - 1; i >= 0; i--) {
      if (start === undefined || routes[i].at <= start) return routes[i].route;
    }
    return "other";
  }

  let observer: PerformanceObserver | undefined;
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let nextHiddenFlush = 0;
  const pending: Timing[] = [];
  function enqueue(sample: Timing) {
    if (stopped || !Number.isFinite(sample.duration_ms) || sample.duration_ms > maxDurationMs)
      return;
    // Reserve a slot for INP when frames saturate the queue.
    if (pending.length === batchSize) {
      if (sample.kind !== "interaction") return;
      const frame = pending.findIndex(item => item.kind === "long_frame");
      if (frame < 0) return;
      pending.splice(frame, 1);
    }
    pending.push(sample);
    // Schedule once per batch. A late callback cannot suppress the next scheduled send.
    timer ??= setTimeout(flush, intervalMs);
  }
  function flush() {
    if (!endpoint || stopped || pending.length === 0) return;
    clearTimeout(timer);
    timer = undefined;
    nextHiddenFlush = performance.now() + intervalMs;
    void sendTimings(endpoint, pending.splice(0))
      .then(status => {
        if (status === 404 || status === 405) stop();
      })
      .catch(() => undefined);
  }
  function onHidden() {
    if (document.visibilityState === "hidden" && performance.now() >= nextHiddenFlush) flush();
  }
  function stop() {
    if (stopped) return;
    stopped = true;
    clearTimeout(timer);
    observer?.disconnect();
    unsubscribe();
    document.removeEventListener("visibilitychange", onHidden);
    pending.length = 0;
  }

  try {
    onINP(
      metric => {
        if (stopped || metric.value < 200) return;
        enqueue(interaction(metric, routeAt(metric.attribution.interactionTime)));
      },
      { reportAllChanges: true, generateTarget: () => "other" }
    );
    if (PerformanceObserver.supportedEntryTypes?.includes("long-animation-frame")) {
      observer = new PerformanceObserver(list => {
        for (const entry of list.getEntries()) {
          if (entry.duration >= 100) {
            enqueue(
              longFrame(entry as PerformanceLongAnimationFrameTiming, routeAt(entry.startTime))
            );
          }
        }
      });
      observer.observe({ type: "long-animation-frame", buffered: true });
    }
    document.addEventListener("visibilitychange", onHidden);
  } catch {
    stop();
  }
  return stop;
}
