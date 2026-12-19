import { Button, Pill, Spinner } from "@compozy/ui";
import {
  useHeadlessBrowserSurface,
  type BrowserSurfaceProps,
} from "../hooks/use-headless-browser-surface";
export type { BrowserSurfaceProps } from "../hooks/use-headless-browser-surface";
import { AgentBrowserCursor } from "./agent-browser-cursor";
import { BrowserPdfDialog } from "./browser-pdf-dialog";
import { BrowserPagePrompts } from "./browser-page-prompts";

export function HeadlessBrowserSurface(props: BrowserSurfaceProps) {
  const { scope, tab, agentName } = props;
  const {
    stream,
    canvas,
    cursor,
    menu,
    setMenu,
    pdf,
    closePdf,
    redacted,
    canInput,
    refresh,
    send,
    viewport,
  } = useHeadlessBrowserSurface(props);
  return (
    <div className="relative size-full overflow-hidden bg-canvas">
      {!redacted && (
        <canvas
          ref={canvas}
          aria-label="Browser page"
          tabIndex={canInput ? 0 : -1}
          className="block size-full touch-none outline-none focus-visible:shadow-focus-inset"
        />
      )}
      {cursor && !redacted && tab.control.owner.startsWith("agent:") && (
        <AgentBrowserCursor point={cursor} viewport={viewport} label={agentName} />
      )}
      <StreamStatus stream={stream} redacted={redacted} />
      {pdf && !redacted && (
        <BrowserPdfDialog
          key={pdf.id}
          scope={scope}
          tabId={tab.tab_id}
          document={pdf}
          onClose={closePdf}
        />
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

type BrowserStream = ReturnType<typeof useHeadlessBrowserSurface>["stream"];

function StreamStatus({ stream, redacted }: { stream: BrowserStream; redacted: boolean }) {
  const stopped = stream.state === "gone" || stream.state === "error";
  const connecting = stream.state === "connecting" || stream.state === "reconnecting";
  return (
    <>
      {stream.state === "degraded" && (
        <Pill className="absolute top-2 right-2" tone="warning">
          {stream.reason || "Reduced quality"}
        </Pill>
      )}
      {(redacted || stopped || connecting) && (
        <div
          role="status"
          className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-canvas/90 p-4 text-small-body"
        >
          {redacted ? (
            "Vault protected · Page hidden"
          ) : (
            <StreamConnection stream={stream} stopped={stopped} />
          )}
        </div>
      )}
    </>
  );
}

function StreamConnection({ stream, stopped }: { stream: BrowserStream; stopped: boolean }) {
  if (stopped) {
    return (
      <>
        {stream.reason ?? "This tab is closed."}
        <Button variant="secondary" size="sm" onClick={stream.retry}>
          Reconnect
        </Button>
      </>
    );
  }
  return (
    <>
      <Spinner />
      {stream.state === "connecting" ? "Connecting…" : "Reconnecting…"}
    </>
  );
}
