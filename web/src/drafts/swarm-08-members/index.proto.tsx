/**
 * Swarm · Members prototype (`swarm-08-members`): covers every S9 roster state and
 * S12 member dialog state (US-022, US-015).
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { NORMAL_SWARM } from "../swarm-shared/fixtures/swarm";
import {
  DELETED_SESSION_MEMBER,
  DETAIL_DELETED_SWARM,
  HELPERS_FOLD_SWARM,
  LEAD_ONLY_SWARM,
  LONG_NAMES_SWARM,
  MIXED_ROSTER_SWARM,
  VOLUME_MEMBERS_SWARM,
} from "../swarm-shared/members/member-presets";
import { MembersScreen, type MembersPreset } from "./members-screen";

export const meta = definePrototype({
  title: "Swarm · Members",
  spec: "swarm",
  surface: "S9, S12",
  route: "/sessions/$id",
  states: [
    { id: "default", label: "S9 - Members - normal swarm roster" },
    { id: "mixed", label: "S9 - Members - mixed states in groups" },
    { id: "lead-only", label: "S9 - Members - lead only (no members yet)" },
    { id: "helpers", label: "S9 - Members - helpers nested with +3 fold" },
    { id: "previous-members", label: "S9 - Members - previous members (82) unfolded" },
    { id: "volume-86-grid", label: "S9 - Members - volume 86 grid view" },
    { id: "long-names", label: "S9 - Members - three 32-character names" },
    { id: "detail", label: "S9 - Members - member detail view" },
    { id: "detail-deleted", label: "S9 - Members - member detail with deleted session" },
    { id: "actions-menu", label: "S9 - Members - per-state actions menu open" },
    { id: "change-model", label: "S9 - Members - change model form with RuntimeSelector" },
    { id: "stop-turn-dialog", label: "S12 - Members - stop turn confirmation" },
    { id: "retire-dialog", label: "S12 - Members - retire member confirmation" },
    { id: "retire-failed", label: "S12 - Members - retire failed toast" },
  ],
});

const BASE: MembersPreset = {
  swarm: NORMAL_SWARM,
};

const PRESETS: Record<string, MembersPreset> = {
  default: BASE,
  mixed: {
    swarm: MIXED_ROSTER_SWARM,
  },
  "lead-only": {
    swarm: LEAD_ONLY_SWARM,
    railPreset: "empty-members",
  },
  helpers: {
    swarm: HELPERS_FOLD_SWARM,
    initialFoldedParents: ["schema"],
  },
  "previous-members": {
    swarm: VOLUME_MEMBERS_SWARM,
    initialPreviousOpen: true,
    scrollToPreviousOnMount: true,
    useVolumeMessages: true,
  },
  "volume-86-grid": {
    swarm: VOLUME_MEMBERS_SWARM,
    initialViewMode: "grid",
    useVolumeMessages: true,
  },
  "long-names": {
    swarm: LONG_NAMES_SWARM,
    useVolumeMessages: true,
  },
  detail: {
    swarm: NORMAL_SWARM,
    initialDetailMemberName: "rollout",
  },
  "detail-deleted": {
    swarm: DETAIL_DELETED_SWARM,
    initialDetailMemberName: DELETED_SESSION_MEMBER.name,
    useVolumeMessages: true,
  },
  "actions-menu": {
    swarm: NORMAL_SWARM,
    openOnMountSelector: '[data-testid="member-actions-schema"]',
  },
  "change-model": {
    swarm: MIXED_ROSTER_SWARM,
    initialDialog: {
      kind: "change-model",
      memberName: "backfill",
      initialSelection: {
        provider: "claude",
        model: "claude-sonnet-5-5",
        reasoning_effort: "medium",
      },
    },
  },
  "stop-turn-dialog": {
    swarm: NORMAL_SWARM,
    initialDialog: { kind: "stop-turn", memberName: "schema" },
  },
  "retire-dialog": {
    swarm: NORMAL_SWARM,
    initialDialog: { kind: "retire", memberName: "rollout" },
  },
  "retire-failed": {
    swarm: NORMAL_SWARM,
    initialRetireFailure: {
      memberName: "backfill",
      cause: "session is still stopping after 15s timeout",
    },
  },
};

export default function SwarmMembersPrototype({ state }: PrototypeProps) {
  return <MembersScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
