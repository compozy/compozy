import { isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { createStreamEventSource } from "@/lib/ticketed-event-source";
import type { ComputerChangePayload } from "../types";

export interface ComputersStreamHandlers {
  onComputerChanged?: (change: ComputerChangePayload) => void;
  onComputerSetup?: (change: ComputerChangePayload) => void;
  onReset?: () => void;
  onError?: () => void;
}

function unwrapComputerEventData(raw: string): ComputerChangePayload {
  try {
    const parsed = JSON.parse(raw) as ComputerChangePayload | { data?: ComputerChangePayload };
    if (parsed && typeof parsed === "object" && "data" in parsed && parsed.data) {
      return parsed.data;
    }
    return parsed as ComputerChangePayload;
  } catch {
    return {};
  }
}

// Setup prompts cannot replay after a terminal closure. Share the active source only.
const setupStreams = new Map<string, { source: EventSource; users: number }>();

export function openComputersStream(
  handlers: ComputersStreamHandlers,
  options: { url?: string } = {}
): () => void {
  if (typeof EventSource === "undefined") {
    return () => undefined;
  }
  const url = options.url ?? "/api/computers/stream";
  const current = setupStreams.get(url);
  const lease =
    current && current.source.readyState !== EventSource.CLOSED
      ? current
      : { source: new EventSource(url), users: 0 };
  lease.users++;
  setupStreams.set(url, lease);
  const source = lease.source;
  const onChanged = (event: MessageEvent<string>) => {
    handlers.onComputerChanged?.(unwrapComputerEventData(event.data));
  };
  const onSetup = (event: MessageEvent<string>) => {
    handlers.onComputerSetup?.(unwrapComputerEventData(event.data));
  };
  const onReset = () => {
    handlers.onReset?.();
  };
  const onError = () => {
    handlers.onError?.();
  };
  source.addEventListener("computer.changed", onChanged);
  source.addEventListener("computer.setup", onSetup);
  source.addEventListener("stream_reset", onReset);
  source.addEventListener("error", onError);
  let stopped = false;
  return () => {
    if (stopped) return;
    stopped = true;
    source.removeEventListener("computer.changed", onChanged);
    source.removeEventListener("computer.setup", onSetup);
    source.removeEventListener("stream_reset", onReset);
    source.removeEventListener("error", onError);
    if (--lease.users === 0) {
      source.close();
      // A new subscriber can replace a closed source before its last owner leaves.
      if (setupStreams.get(url) === lease) setupStreams.delete(url);
    }
  };
}

/** Only registry reads may resume after a terminal closure. Setup prompts must stay on their own stream. */
export function openComputerRegistryStream(
  handlers: Pick<ComputersStreamHandlers, "onComputerChanged" | "onReset">
): () => void {
  if (typeof EventSource === "undefined") return () => undefined;
  // This stream lives as long as the page, so a local one stays out of the request pool.
  const source = createStreamEventSource("/api/computers/stream", {
    transport: isHostedBrowserMode() ? undefined : "websocket",
    resumeWithLastEventId: true,
  });
  let hasCursor = false;
  let interrupted = false;
  source.onopen = () => {
    // Without Last-Event-ID the server sends neither replay nor a reset after a gap.
    if (interrupted && !hasCursor) handlers.onReset?.();
    interrupted = false;
  };
  source.onerror = () => {
    interrupted = true;
  };
  const onFrame = (event: Event) => {
    if (!(event instanceof MessageEvent)) return;
    hasCursor = Boolean(event.lastEventId);
    if (event.type === "stream_reset") handlers.onReset?.();
    if (event.type === "computer.changed" && typeof event.data === "string") {
      handlers.onComputerChanged?.(unwrapComputerEventData(event.data));
    }
  };
  source.addEventListener("computer.changed", onFrame);
  // Setup frames advance the shared cursor without initiating any setup action.
  source.addEventListener("computer.setup", onFrame);
  source.addEventListener("stream_reset", onFrame);
  return () => source.close();
}
