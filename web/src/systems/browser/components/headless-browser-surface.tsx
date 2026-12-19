import { Button, Pill, Spinner } from "@compozy/ui";
import {
  useHeadlessBrowserSurface,
  type BrowserSurfaceProps,
} from "../hooks/use-headless-browser-surface";
export type { BrowserSurfaceProps } from "../hooks/use-headless-browser-surface";
import { AgentBrowserCursor } from "./agent-browser-cursor";
import { BrowserPagePrompts } from "./browser-page-prompts";

export function HeadlessBrowserSurface(props: BrowserSurfaceProps) {
  const { scope, tab, agentName } = props;
  const { stream, canvas, cursor, menu, setMenu, redacted, canInput, refresh, send, viewport } =
    useHeadlessBrowserSurface(props);
  const stopped = stream.state === "gone" || stream.state === "error";
  return (
    <div className="relative size-full overflow-hidden bg-canvas">
      {!redacted && (
        <canvas
          ref={canvas}
          aria-label="Browser page"
          role="application"
          tabIndex={canInput ? 0 : -1}
          className="block size-full touch-none outline-none focus-visible:shadow-focus-inset"
        />
      )}
      {cursor && !redacted && tab.control.owner.startsWith("agent:") && (
        <AgentBrowserCursor point={cursor} viewport={viewport} label={agentName} />
      )}
      {stream.state === "degraded" && (
        <Pill className="absolute top-2 right-2" tone="warning">
          {stream.reason || "Reduced quality"}
        </Pill>
      )}
      {(redacted ||
        stopped ||
        stream.state === "connecting" ||
        stream.state === "reconnecting") && (
        <div
          role="status"
          className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-canvas/90 p-4 text-small-body"
        >
          {redacted ? (
            "Vault protected · Page hidden"
          ) : stopped ? (
            <>
              {stream.reason ?? "This tab is closed."}
              <Button variant="secondary" size="sm" onClick={stream.retry}>
                Reconnect
              </Button>
            </>
          ) : (
            <>
              <Spinner />
              {stream.state === "connecting" ? "Connecting…" : "Reconnecting…"}
            </>
          )}
        </div>
      )}
      {canInput && (
        <BrowserPagePrompts
          scope={scope}
          tab={tab}
          menu={menu}
          send={send}
          onRefresh={refresh}
          onDismissMenu={() => setMenu(undefined)}
        />
      )}
    </div>
  );
}
