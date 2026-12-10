/**
 * Swarm panel tab definitions wired to gallery drafts via `protoHref`.
 * Kept outside generic `panel-frame.tsx` so the host frame stays swarm-free.
 */
import { protoHref } from "@protohq/cli";

import type { PanelFrameTab } from "./panel-frame";

export type SwarmTabId = "overview" | "messages" | "members" | "activity" | "progress";

export interface SwarmPanelTabCounts {
  unreadMessages?: number;
  liveMembers?: number;
}

export function swarmPanelTabs({
  unreadMessages = 0,
  liveMembers = 0,
}: SwarmPanelTabCounts): readonly PanelFrameTab<SwarmTabId>[] {
  return [
    {
      value: "overview",
      label: "Overview",
      href: protoHref("swarm-05-overview", "working"),
      testId: "swarm-tab-overview",
    },
    {
      value: "messages",
      label: "Messages",
      count: unreadMessages > 0 ? unreadMessages : undefined,
      href: protoHref("swarm-07-messages", "live"),
      testId: "swarm-tab-messages",
    },
    {
      value: "members",
      label: "Members",
      count: liveMembers > 0 ? liveMembers : undefined,
      href: protoHref("swarm-08-members"),
      testId: "swarm-tab-members",
    },
    {
      value: "activity",
      label: "Activity",
      href: protoHref("swarm-09-activity"),
      testId: "swarm-tab-activity",
    },
    {
      value: "progress",
      label: "Progress",
      href: protoHref("swarm-10-progress"),
      testId: "swarm-tab-progress",
    },
  ];
}
