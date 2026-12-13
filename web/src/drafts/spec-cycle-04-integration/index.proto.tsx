/**
 * Spec Cycle Integration prototype (`spec-cycle-04-integration`): vertical squash commit graph
 * on `feat/billing-export` paired with parallel file conflict detection and resolution.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  ALL_LANDED_COMMITS,
  buildVolume24Commits,
  CONFLICT_COLUMNS,
  CONFLICT_COMMITS,
  CONFLICT_FILES,
  FAILED_SQUASH_COMMITS,
  INTEGRATING_COMMITS,
  VOLUME_CONFLICT_COLUMNS,
  VOLUME_CONFLICT_FILES,
} from "../spec-cycle-shared/fixtures/integration";
import {
  AUTHORING_SPEC,
  CONFLICT_SPEC,
  FAILED_SPEC,
  REVIEW_OPEN_SPEC,
  RUNNING_SPEC,
  VOLUME_24_SPEC,
} from "../spec-cycle-shared/fixtures/snapshots";
import { IntegrationScreen, type IntegrationPreset } from "./integration-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Integration",
  spec: "spec-cycle-panel",
  surface: "SC4",
  route: "/sessions/$id",
  states: [
    { id: "integrating", label: "SC4 - Integration - 4 landed, Queue combining" },
    { id: "commit-expanded", label: "SC4 - Integration - landed commit expanded" },
    { id: "conflict-open", label: "SC4 - Integration - conductor combining overlapping file" },
    { id: "conflict-resolved", label: "SC4 - Integration - overlap resolved by conductor" },
    { id: "all-landed", label: "SC4 - Integration - all 9 parts landed" },
    { id: "empty-no-commits", label: "SC4 - Integration - empty before first part lands" },
    { id: "failed-squash", label: "SC4 - Integration - combine stopped after test failure" },
    { id: "volume-24", label: "SC4 - Integration - volume (14 commits on integration)" },
  ],
});

const VOLUME_COMMITS = buildVolume24Commits();

const BASE: IntegrationPreset = {
  snapshot: RUNNING_SPEC,
  commits: INTEGRATING_COMMITS,
  columns: CONFLICT_COLUMNS,
  files: CONFLICT_FILES.slice(1),
};

const PRESETS: Record<string, IntegrationPreset> = {
  integrating: BASE,
  "commit-expanded": {
    ...BASE,
    defaultExpandedId: "c-s4",
  },
  "conflict-open": {
    snapshot: CONFLICT_SPEC,
    commits: CONFLICT_COMMITS,
    columns: CONFLICT_COLUMNS,
    files: CONFLICT_FILES,
  },
  "conflict-resolved": {
    snapshot: RUNNING_SPEC,
    commits: INTEGRATING_COMMITS,
    columns: CONFLICT_COLUMNS,
    files: CONFLICT_FILES,
    defaultResolved: { "internal/billing/export_routes.go": "S5" },
  },
  "all-landed": {
    snapshot: REVIEW_OPEN_SPEC,
    commits: ALL_LANDED_COMMITS,
    defaultExpandedId: "c-s9",
  },
  "empty-no-commits": {
    snapshot: AUTHORING_SPEC,
    commits: [],
  },
  "failed-squash": {
    snapshot: FAILED_SPEC,
    commits: FAILED_SQUASH_COMMITS,
    defaultExpandedId: "c-s5",
  },
  "volume-24": {
    snapshot: VOLUME_24_SPEC,
    commits: VOLUME_COMMITS,
    columns: VOLUME_CONFLICT_COLUMNS,
    files: VOLUME_CONFLICT_FILES,
  },
};

export default function SpecCycleIntegrationPrototype({ state }: PrototypeProps) {
  return <IntegrationScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
