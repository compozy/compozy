import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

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
          aria-label={m.browser_browser_page({}, { locale })}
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
  const locale = useLocale();

  const stopped = stream.state === "gone" || stream.state === "error";
  const connecting = stream.state === "connecting" || stream.state === "reconnecting";
  return (
    <>
      {stream.state === "degraded" && (
        <Pill className="absolute top-2 right-2" tone="warning">
          {stream.reason || m.browser_reduced_quality({}, { locale })}
        </Pill>
      )}
      {(redacted || stopped || connecting) && (
        <div
          role="status"
          className="absolute inset-0 flex flex-col items-center justify-center gap-3 bg-canvas/90 p-4 text-small-body"
        >
          {redacted ? (
            m.browser_vault_protected_page_hidden({}, { locale })
          ) : (
            <StreamConnection stream={stream} stopped={stopped} />
          )}
        </div>
      )}
    </>
  );
}

function StreamConnection({ stream, stopped }: { stream: BrowserStream; stopped: boolean }) {
  const locale = useLocale();

  if (stopped) {
    return (
      <>
        {stream.reason ?? m.browser_this_tab_is_closed({}, { locale })}
        <Button variant="secondary" size="sm" onClick={stream.retry}>
          {m.browser_reconnect({}, { locale })}
        </Button>
      </>
    );
  }
  return (
    <>
      <Spinner />
      {stream.state === "connecting"
        ? m.browser_connecting({}, { locale })
        : m.browser_reconnecting({}, { locale })}
    </>
  );
}
