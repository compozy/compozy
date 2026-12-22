import { useEffect, useRef } from "react";
import type { BrowserWindowState } from "../hooks/use-browser-window";
import { agentLabel } from "../lib/browser-agent-use";
import { installPassiveWheel, pageFrame, sendPageMenuClick } from "../lib/browser-input";
import type { BrowserTab } from "../types";
import { BrowserControlLayer } from "./browser-control-layer";

interface BrowserAgentLayerProps {
  tab: BrowserTab;
  view: BrowserWindowState;
  onTake: () => void;
}

/** Covers the page that an agent drives. The operator can still scroll it and open its menu. */
export function BrowserAgentLayer({ tab, view, onTake }: BrowserAgentLayerProps) {
  const surface = useRef<HTMLButtonElement>(null);
  const { stream, active } = view.passive;
  const send = active ? stream?.send : undefined;
  const { width, height, zoom } = pageFrame(tab);
  useEffect(() => {
    if (!surface.current || !send) return;
    return installPassiveWheel(surface.current, { width, height, zoom }, send);
  }, [width, height, zoom, send]);
  return (
    <BrowserControlLayer
      surface={surface}
      agent={agentLabel(tab, tab.control.owner.slice("agent:".length)) || view.agentName}
      pending={view.controlPending || view.control.isPending}
      onTake={onTake}
      onMenu={event =>
        send && stream?.menu
          ? sendPageMenuClick(event.currentTarget, event, { width, height, zoom }, send)
          : false
      }
    />
  );
}
