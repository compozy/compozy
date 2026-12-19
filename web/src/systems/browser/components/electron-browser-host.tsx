import * as m from "@compozy/i18n/messages/browser";
import { useLocale } from "@compozy/i18n/react";
import { useDesktopPage } from "../hooks/use-desktop-page";
import { Button, Pill } from "@compozy/ui";
import { isRemoteComputerId } from "@/lib/computer-scope";
import type { BrowserPoint } from "../lib/browser-wire-client";
import { HeadlessBrowserSurface, type BrowserSurfaceProps } from "./headless-browser-surface";
import { AgentBrowserCursor } from "./agent-browser-cursor";

import { browserDesktopBridge, type BrowserDesktopBridge } from "../lib/browser-desktop";
export interface ElectronBrowserHostProps extends BrowserSurfaceProps {
  annotationSessionId?: string;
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
  const locale = useLocale();

  const { interactive, agentName, tab } = props;
  const { host, cursor, turn, failure, setFailure, retry } = useDesktopPage(props);
  return (
    <div className="relative size-full overflow-hidden">
      <div ref={host} className="size-full" inert={!interactive} />
      {turn && cursor && (
        <AgentBrowserCursor point={cursor} viewport={tab.viewport} label={agentName} />
      )}
      {failure && (
        <div
          role="alert"
          className="absolute inset-0 flex items-center justify-center gap-2 bg-canvas"
        >
          <Pill tone="warning">{failure}</Pill>
          <Button
            variant="secondary"
            onClick={() => {
              setFailure("");
              retry(value => value + 1);
            }}
          >
            {m.browser_retry({}, { locale })}
          </Button>
        </div>
      )}
    </div>
  );
}
