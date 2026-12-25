import type { PanelBlockHost } from "../../contexts/panel-block-context";
import type { TeamNav } from "../../lib/team-run/types";
import { createPanelActionStore } from "../../stores/panel-action-store";
import { teamAssetUrl } from "./images";

const ignore = () => undefined;

/** The moves of a view with no panel behind it. */
export const FIXTURE_NAV: TeamNav = {
  openTab: ignore,
  openNeed: ignore,
  openActivity: ignore,
  openMessage: ignore,
  writeTo: ignore,
  openMember: ignore,
  openSession: ignore,
  openLimits: ignore,
};

/** A block host with no program. Each action succeeds. */
export function fixtureHost(overrides: Partial<PanelBlockHost> = {}): PanelBlockHost {
  return {
    extensionName: "swarm",
    workspaceId: "ws-browser",
    actions: createPanelActionStore(),
    runAction: async () => true,
    renderBlocks: () => null,
    headerCondensed: false,
    assetUrl: teamAssetUrl,
    ...overrides,
  };
}
