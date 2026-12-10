/**
 * Session panels · Session list prototype (`swarm-01-session-list`):
 * covers S5 annotated children fold, urgency rollup, nested helpers, search match,
 * zero live children, 86-member volume, and the real Kanban lead card rollup.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  NEEDS_YOU_MANY_SWARM,
  NORMAL_SWARM,
  STARTING_SWARM,
  VOLUME_SWARM,
} from "../swarm-shared/fixtures/swarm";
import { SessionListScreen, type SessionListPreset } from "./session-list-screen";

export const meta = definePrototype({
  title: "Session panels · Session list",
  spec: "swarm",
  surface: "S5",
  route: "/sessions",
  states: [
    { id: "folded", label: "S5 - Session list - folded with summary" },
    { id: "folded-attention", label: "S5 - Session list - folded keeps most urgent state" },
    { id: "unfolded", label: "S5 - Session list - unfolded members under lead" },
    { id: "unfolded-helpers", label: "S5 - Session list - unfolded with helpers nested" },
    { id: "search-match", label: "S5 - Session list - search match inside folded branch" },
    { id: "no-live-members", label: "S5 - Session list - zero live members" },
    { id: "volume-86", label: "S5 - Session list - volume (4 live, 82 retired)" },
    { id: "kanban-card", label: "S5 - Session list - Kanban lead card with rollup" },
  ],
});

const BASE: SessionListPreset = {
  swarm: NORMAL_SWARM,
  defaultExpanded: false,
};

const PRESETS: Record<string, SessionListPreset> = {
  folded: BASE,
  "folded-attention": {
    swarm: NEEDS_YOU_MANY_SWARM,
    defaultExpanded: false,
    initialSessionId: "sess-sib-pr-chip",
  },
  unfolded: {
    swarm: NORMAL_SWARM,
    defaultExpanded: true,
    defaultExpandedChildren: [],
  },
  "unfolded-helpers": {
    swarm: NORMAL_SWARM,
    defaultExpanded: true,
    defaultExpandedChildren: ["member-schema", "member-rollout"],
  },
  "search-match": {
    swarm: NORMAL_SWARM,
    defaultExpanded: false,
    initialSearchQuery: "backfill",
  },
  "no-live-members": {
    swarm: STARTING_SWARM,
    defaultExpanded: false,
  },
  "volume-86": {
    swarm: VOLUME_SWARM,
    defaultExpanded: true,
    defaultExpandedChildren: ["member-001"],
  },
  "kanban-card": {
    swarm: NORMAL_SWARM,
    mode: "kanban",
  },
};

export default function SessionListPrototype({ state }: PrototypeProps) {
  return <SessionListScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
