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
  const { interactive, agentName, tab } = props;
  const { control, viewer } = tab;
  const canPress = viewer
    ? viewer.can_drive &&
      (viewer.driving || control.owner === "unclaimed" || control.owner.startsWith("agent:"))
    : interactive;
  const selecting = props.annotationSessionId && viewer?.driving && control.annotating;
  const locked =
    (!selecting && (!canPress || control.annotating)) ||
    control.draining ||
    control.devtools ||
    (tab.state !== undefined && tab.state !== "ready");
  const { host, cursor, turn, failure, retry } = useDesktopPage(props);
  return (
    <div className="relative size-full overflow-hidden">
      <div ref={host} data-scroll-owner="" className="size-full" inert={locked} />
      {turn && cursor && (
        <AgentBrowserCursor point={cursor} viewport={tab.viewport} label={agentName} />
      )}
      {failure && (
        <div
          role="alert"
          className="absolute inset-0 flex items-center justify-center gap-2 bg-canvas"
        >
          <Pill tone="warning">{failure}</Pill>
          <Button variant="secondary" onClick={retry}>
            Retry
          </Button>
        </div>
      )}
    </div>
  );
}
