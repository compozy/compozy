import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useState, type ReactNode } from "react";
import { Button, Pill, Spinner, Textarea } from "@compozy/ui";
import {
  useHeadlessBrowserSurface,
  type BrowserSurfaceProps as StreamSurfaceProps,
} from "../hooks/use-headless-browser-surface";
import { AgentBrowserCursor } from "./agent-browser-cursor";
import { BrowserPdfPage } from "./browser-pdf-page";
import { BrowserPagePrompts } from "./browser-page-prompts";
import { BrowserViewportState } from "./browser-viewport-state";

export interface BrowserSurfaceProps extends StreamSurfaceProps {
  onFirstPress?: () => Promise<boolean>;
}

export function HeadlessBrowserSurface(props: BrowserSurfaceProps) {
  const locale = useLocale();

  const { scope, tab, agentName } = props;
  const {
    stream,
    canvas,
    wrapper,
    keyboard,
    setSurface,
    mark,
    pageCursor,
    cursor,
    menu,
    setMenu,
    pdf,
    closePdf,
    redacted,
    canInput,
    canAnswer,
    refresh,
    send,
    viewport,
  } = useHeadlessBrowserSurface(props);
  return (
    <div
      ref={setSurface}
      data-slot="headless-browser-surface"
      className="relative flex size-full items-center justify-center overflow-hidden bg-sunken"
    >
      {!redacted && (
        <div ref={wrapper} className="absolute">
          <canvas
            ref={canvas}
            aria-label={m.browser_browser_page({}, { locale })}
            tabIndex={canInput ? 0 : -1}
            style={{ cursor: pageCursor }}
            className="block max-w-none touch-none outline-none focus-visible:shadow-focus-inset"
          />
          {mark && (
            <svg
              aria-hidden="true"
              className="pointer-events-none absolute inset-0 size-full overflow-hidden"
              preserveAspectRatio="none"
              viewBox={`0 0 ${viewport.width} ${viewport.height}`}
            >
              <rect
                x={mark.x}
                y={mark.y}
                width={mark.width}
                height={mark.height}
                fill="var(--color-warning)"
                fillOpacity={0.45}
                stroke="var(--color-warning)"
                vectorEffect="non-scaling-stroke"
              />
            </svg>
          )}
        </div>
      )}
      {!redacted && (
        <Textarea
          ref={keyboard}
          tabIndex={-1}
          aria-label={m.browser_browser_keyboard_input({}, { locale })}
          className="pointer-events-none absolute top-0 left-0 size-px min-h-0 resize-none overflow-hidden border-0 p-0 opacity-0"
          autoCapitalize="off"
          autoComplete="off"
          spellCheck={false}
        />
      )}
      {cursor && !redacted && tab.control.owner.startsWith("agent:") && (
        <AgentBrowserCursor point={cursor} viewport={viewport} label={agentName} />
      )}
      <StreamStatus stream={stream} redacted={redacted} dialogOpen={Boolean(tab.pending_dialog)} />
      {pdf && !redacted && (
        <BrowserPdfPage
          key={pdf.id}
          scope={scope}
          tabId={tab.tab_id}
          document={pdf}
          onClose={closePdf}
        />
      )}
      {canAnswer && (
        <BrowserPagePrompts
          scope={scope}
          tab={{ ...tab, viewport }}
          menu={canInput ? menu : undefined}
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

function StreamStatus({
  stream,
  redacted,
  dialogOpen,
}: {
  stream: BrowserStream;
  redacted: boolean;
  dialogOpen: boolean;
}) {
  const locale = useLocale();

  if (redacted)
    return (
      <div role="status" className="absolute inset-0 z-20" data-state="protected">
        <BrowserViewportState
          state="protected"
          title={m.browser_vault_protected_page_hidden({}, { locale })}
        />
      </div>
    );
  // An open dialog stops the pictures, so an attached page does not wait for one.
  const answers = stream.attached && dialogOpen;
  switch (stream.state) {
    case "connecting":
      return answers ? null : (
        <StreamCover>
          <Spinner />
          {m.browser_connecting({}, { locale })}
        </StreamCover>
      );
    case "reconnecting":
      return answers ? null : <StreamReconnecting />;
    case "elsewhere":
      return (
        <div role="status" className="absolute inset-0 z-20" data-state="elsewhere">
          <BrowserViewportState state="elsewhere" onRetry={stream.showHere} />
        </div>
      );
    case "degraded":
      return (
        <Pill className="absolute top-2 right-2 z-20" tone="warning">
          {stream.reason || m.browser_reduced_quality({}, { locale })}
        </Pill>
      );
    case "error":
      return (
        <StreamCover>
          {stream.reason ?? m.browser_this_tab_is_closed({}, { locale })}
          <Button variant="secondary" size="sm" onClick={stream.retry}>
            {m.browser_reconnect({}, { locale })}
          </Button>
        </StreamCover>
      );
    default:
      return null;
  }
}

/** A short loss of the connection keeps the last picture in view. */
function StreamReconnecting() {
  const locale = useLocale();

  const [delayed, setDelayed] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setDelayed(true), 2000);
    return () => clearTimeout(timer);
  }, []);
  const text = m.browser_reconnecting({}, { locale });
  if (!delayed)
    return (
      <Pill role="status" className="absolute top-2 right-2 z-20">
        {text}
      </Pill>
    );
  return (
    <StreamCover>
      <Spinner />
      {text}
    </StreamCover>
  );
}

function StreamCover({ children }: { children: ReactNode }) {
  return (
    <div
      role="status"
      className="absolute inset-0 z-20 flex flex-col items-center justify-center gap-3 bg-canvas/90 p-4 text-small-body"
    >
      {children}
    </div>
  );
}
