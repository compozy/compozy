import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { Button, Pill } from "@compozy/ui";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useDesktopPage } from "../hooks/use-desktop-page";
import { browserDesktopBridge, type BrowserDesktopBridge } from "../lib/browser-desktop";
import type { BrowserPoint } from "../lib/browser-wire-client";
import { HeadlessBrowserSurface, type BrowserSurfaceProps } from "./headless-browser-surface";
import { AgentBrowserCursor } from "./agent-browser-cursor";
import { AbovePage } from "./desktop-layers";

export interface ElectronBrowserHostProps extends BrowserSurfaceProps {
  annotationSessionId?: string;
  /** An opaque card covers the page. A native page hides below it and stays loaded. */
  covered?: boolean;
  onPick?: (point: BrowserPoint) => void;
  onDevTools?: (open: boolean) => void;
}

export function ElectronBrowserHost(props: ElectronBrowserHostProps) {
  const bridge = browserDesktopBridge();
  if (
    !bridge ||
    props.tab.runtime !== "desktop" ||
    isRemoteComputerId(props.scope.computerId) ||
    props.readOnly
  )
    return <HeadlessBrowserSurface {...props} />;
  return <DesktopPage key={props.tab.tab_id} {...props} bridge={bridge} />;
}

function DesktopPage(props: ElectronBrowserHostProps & { bridge: BrowserDesktopBridge }) {
  const { host, locked, cursor, failure, retry } = useDesktopPage(props);
  return (
    <div className="relative size-full overflow-hidden">
      <div ref={host} data-scroll-owner="" className="size-full" inert={locked} />
      {cursor && (
        <AbovePage>
          <AgentBrowserCursor
            point={cursor}
            viewport={props.tab.viewport}
            label={props.agentName}
          />
        </AbovePage>
      )}
      {failure && <DesktopPageRecovery message={failure} retry={retry} />}
    </div>
  );
}

function DesktopPageRecovery({ message, retry }: { message: string; retry: () => void }) {
  const locale = useLocale();

  return (
    <div role="alert" className="absolute inset-0 flex items-center justify-center gap-2 bg-canvas">
      <Pill tone="warning">{message}</Pill>
      <Button variant="secondary" onClick={retry}>
        {m.browser_retry({}, { locale })}
      </Button>
    </div>
  );
}
