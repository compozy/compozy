import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/panels";
import { useQuery } from "@tanstack/react-query";
import { useEffect, type ReactNode } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { PanelScope } from "../adapters/session-panels-api";
import { SessionPanelHost } from "../components/session-panel-host";
import { SessionPanelsMenu } from "../components/session-panels-menu";
import { sessionPanelsOptions } from "../lib/query-options";
import { PANEL_ATTENTION_TONE, type PanelDescriptor } from "../types";
import { sessionRightRegionStore } from "../stores/right-region-store";
import type { PanelAttachmentSource } from "./use-panel-connection";
import { useSessionRightRegion } from "./use-session-right-region";

/** The menu row reason of a panel whose extension does not run now. */
export const unhealthyPanelReason = m.panels_unhealthy_reason;

export interface SessionPanelsHostInput {
  workspaceId: string;
  sessionId: string;
  profile?: string;
  /** A remote computer that runs the session; absent for a local session. */
  computerId?: ComputerId;
  /** Panels need a session with a project; other windows show none. */
  enabled: boolean;
  liveEnabled?: boolean;
  attachment: PanelAttachmentSource;
  /** The effective `session.panel.toggle` chord, for the menu tooltip. */
  shortcut?: string;
}

export interface SessionPanelsHost {
  /** The head Extension panels menu, rows in head order; null when the session has no panel. */
  panelsControl: ReactNode;
  /** Panel ids in head order, for `session.panel.toggle`. */
  activePanelIds: readonly string[];
  /** The open panel's content for the right region; null when no panel is open. */
  extensionPanel: { title: string; content: ReactNode; defaultSize?: string } | null;
  panels: readonly PanelDescriptor[];
}

const NO_PANELS: readonly PanelDescriptor[] = [];

/**
 * The panel host of one session window (US-019, US-029): the head panels menu, the open panel, a
 * badge that asks to open once, and a panel that leaves the list when its extension is
 * disabled or no longer matches the session.
 */
export function useSessionPanelsHost(input: SessionPanelsHostInput): SessionPanelsHost {
  const locale = useLocale();
  const scope: PanelScope = {
    workspaceId: input.workspaceId,
    sessionId: input.sessionId,
    profile: input.profile,
    computerId: input.computerId,
  };
  const query = useQuery(sessionPanelsOptions(scope, input.enabled, input.liveEnabled));
  const panels = (input.enabled ? query.data : undefined) ?? NO_PANELS;
  const region = useSessionRightRegion(input.sessionId);
  const openId = region.extensionPanel;
  const listed = query.isSuccess && input.enabled;
  const autoOpenId =
    input.liveEnabled === false ? undefined : panels.find(panel => panel.badge?.open_once)?.id;

  const sessionId = input.sessionId;
  useEffect(() => {
    if (autoOpenId) sessionRightRegionStore.trigger.autoOpened({ sessionId, panel: autoOpenId });
  }, [autoOpenId, sessionId]);

  // A disabled extension takes its panel and its menu row away; the region keeps the size and tab.
  const openIsListed = openId !== null && panels.some(panel => panel.id === openId);
  useEffect(() => {
    if (!listed || !openId || openIsListed) return;
    sessionRightRegionStore.trigger.closed({ sessionId, kind: "extension", panel: openId });
  }, [listed, openId, openIsListed, sessionId]);

  const open = openId ? panels.find(panel => panel.id === openId) : undefined;
  const panelsControl =
    panels.length === 0 ? null : (
      <SessionPanelsMenu
        items={panels.map(panel => ({
          id: panel.id,
          title: panel.title,
          icon: panel.icon,
          count: panel.badge?.count ?? 0,
          attention: panel.badge?.tone === PANEL_ATTENTION_TONE && panel.badge.count > 0,
          unhealthyReason: panel.healthy ? undefined : unhealthyPanelReason({}, { locale }),
        }))}
        onToggle={panelId => region.toggle("extension", panelId)}
        openId={openId}
        shortcut={input.shortcut}
      />
    );

  return {
    panels,
    panelsControl,
    activePanelIds: panels.map(panel => panel.id),
    extensionPanel:
      open && input.liveEnabled !== false
        ? {
            title: open.title,
            defaultSize: open.default_size,
            content: (
              <SessionPanelHost
                activeTab={region.value.tabs[open.id]}
                attachment={input.attachment}
                descriptor={open}
                key={open.id}
                onClose={() => region.close("extension", open.id)}
                onSelectTab={tab => region.selectTab(open.id, tab)}
                scope={scope}
              />
            ),
          }
        : null,
  };
}
