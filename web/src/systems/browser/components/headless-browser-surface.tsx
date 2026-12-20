import { useEffect, useState } from "react";
import { Button, Pill, Spinner, Textarea } from "@compozy/ui";
import {
  useHeadlessBrowserSurface,
  type BrowserSurfaceProps as StreamSurfaceProps,
} from "../hooks/use-headless-browser-surface";
import { AgentBrowserCursor } from "./agent-browser-cursor";
import { BrowserPdfDialog } from "./browser-pdf-dialog";
import { BrowserPagePrompts } from "./browser-page-prompts";

export interface BrowserSurfaceProps extends StreamSurfaceProps {
  onFirstPress?: () => Promise<boolean>;
}

export function HeadlessBrowserSurface(props: BrowserSurfaceProps) {
  const { scope, tab, agentName } = props;
  const {
    stream,
    canvas,
    keyboard,
    setSurface,
    pageCursor,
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
    <div
      ref={setSurface}
      className="relative flex size-full items-center justify-center overflow-hidden bg-sunken"
    >
      {!redacted && (
        <canvas
          ref={canvas}
          aria-label="Browser page"
          tabIndex={canInput ? 0 : -1}
          style={{ cursor: pageCursor }}
          className="block max-w-none shrink-0 touch-none outline-none focus-visible:shadow-focus-inset"
        />
      )}
      {!redacted && (
        <Textarea
          ref={keyboard}
          tabIndex={-1}
          aria-label="Browser keyboard input"
          className="pointer-events-none absolute top-0 left-0 size-px min-h-0 resize-none overflow-hidden border-0 p-0 opacity-0"
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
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
          tab={{ ...tab, viewport }}
          menu={menu}
          send={send}
          onRefresh={refresh}
          onFirstPress={props.onFirstPress}
          onDismissMenu={() => setMenu(undefined)}
        />
      )}
    </div>
  );
}

type BrowserStream = ReturnType<typeof useHeadlessBrowserSurface>["stream"];

function StreamStatus({ stream, redacted }: { stream: BrowserStream; redacted: boolean }) {
  const [delayed, setDelayed] = useState(false);
  const retrying = stream.state === "reconnecting";
  useEffect(() => {
    if (!retrying) return;
    const timer = setTimeout(() => setDelayed(true), 2000);
    return () => {
      clearTimeout(timer);
      setDelayed(false);
    };
  }, [retrying]);
  if (retrying && !delayed && !redacted)
    return (
      <Pill role="status" className="absolute top-2 right-2">
        Reconnecting…
      </Pill>
    );
  const stopped = stream.state === "error" || stream.state === "elsewhere";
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
          className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-canvas/90 p-4 text-small-body data-[state=elsewhere]:bg-canvas"
          data-state={stream.state}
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
    const elsewhere = stream.state === "elsewhere";
    return (
      <>
        {elsewhere ? "Shown in another window" : (stream.reason ?? "This tab is closed.")}
        <Button variant="secondary" size="sm" onClick={elsewhere ? stream.showHere : stream.retry}>
          {elsewhere ? "Show here" : "Reconnect"}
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
