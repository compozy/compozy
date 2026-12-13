/**
 * Spec Cycle Review prototype (`spec-cycle-05-review`): Review-Repair-Verify return loop,
 * reviewer progress rows, `file:line` agreement matching, and interactive findings feed.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  REVIEW_ACTORS_ACTIVE,
  REVIEW_ACTORS_DONE,
  REVIEW_FINDINGS_ALL_VERIFIED,
  REVIEW_FINDINGS_OPEN,
  REVIEW_FINDINGS_VOLUME,
  REVIEW_LOOP_ARCS,
  REVIEW_LOOP_STAGES_ACTIVE,
  REVIEW_LOOP_STAGES_VERIFIED,
} from "../spec-cycle-shared/fixtures/review";
import {
  REVIEW_OPEN_SPEC,
  REVIEW_VERIFIED_SPEC,
  RUNNING_SPEC,
} from "../spec-cycle-shared/fixtures/snapshots";
import { ReviewScreen, type ReviewPreset } from "./review-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Review",
  spec: "spec-cycle-panel",
  surface: "SC5",
  route: "/sessions/$id",
  states: [
    { id: "open-blockers", label: "SC5 - Review - round 2 with conductor fix in progress" },
    { id: "finding-expanded", label: "SC5 - Review - blocker expanded with repair status" },
    { id: "reviewer-filtered", label: "SC5 - Review - filtered to Security reviewer" },
    { id: "agreement-overlap", label: "SC5 - Review - shared spot agreement filter active" },
    { id: "repair-round", label: "SC5 - Review - return arc open with round 1 fix reason" },
    { id: "all-verified", label: "SC5 - Review - all blockers verified, ready to ship" },
    { id: "not-started", label: "SC5 - Review - waiting for parts to finish combining" },
    { id: "volume-findings", label: "SC5 - Review - volume (18 findings across 2 reviewers)" },
  ],
});

const BASE: ReviewPreset = {
  snapshot: REVIEW_OPEN_SPEC,
  loopStages: REVIEW_LOOP_STAGES_ACTIVE,
  loopArcs: REVIEW_LOOP_ARCS,
  actors: REVIEW_ACTORS_ACTIVE,
  findings: REVIEW_FINDINGS_OPEN,
};

const PRESETS: Record<string, ReviewPreset> = {
  "open-blockers": BASE,
  "finding-expanded": {
    ...BASE,
    defaultExpandedId: "f-004-sec",
  },
  "reviewer-filtered": {
    ...BASE,
    defaultActorId: "rev-sec",
  },
  "agreement-overlap": {
    ...BASE,
    defaultAgreedOnly: true,
    defaultExpandedId: "f-004-sec",
  },
  "repair-round": {
    ...BASE,
    defaultLoopSelected: "rev-loop-1",
  },
  "all-verified": {
    snapshot: REVIEW_VERIFIED_SPEC,
    loopStages: REVIEW_LOOP_STAGES_VERIFIED,
    loopArcs: REVIEW_LOOP_ARCS,
    actors: REVIEW_ACTORS_DONE,
    findings: REVIEW_FINDINGS_ALL_VERIFIED,
  },
  "not-started": {
    snapshot: RUNNING_SPEC,
    loopStages: [],
    loopArcs: [],
    actors: [],
    findings: [],
    notStarted: true,
  },
  "volume-findings": {
    ...BASE,
    findings: REVIEW_FINDINGS_VOLUME,
  },
};

export default function SpecCycleReviewPrototype({ state }: PrototypeProps) {
  return <ReviewScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
