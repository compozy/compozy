/**
 * Spec Cycle Delivery prototype (`spec-cycle-06-delivery`): merge readiness `RunTransit`,
 * CI `ChecksTrack`, QA journeys, review bots, and merge action.
 */
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  DELIVERY_BOTS_PENDING,
  DELIVERY_CHECKS_RUNNING,
  DELIVERY_CI_RED,
  DELIVERY_MERGED,
  DELIVERY_NO_FORGE,
  DELIVERY_QA_IN_PROGRESS,
  DELIVERY_READY_TO_MERGE,
} from "../spec-cycle-shared/fixtures/delivery";
import {
  CI_RED_SPEC,
  DELIVERED_SPEC,
  DELIVERING_BOTS_SPEC,
  DELIVERING_CHECKS_SPEC,
  DELIVERING_QA_SPEC,
  LOCAL_VERIFIED_SPEC,
  READY_TO_MERGE_SPEC,
  RUNNING_SPEC,
} from "../spec-cycle-shared/fixtures/snapshots";
import { DeliveryScreen, type DeliveryPreset } from "./delivery-screen";

export const meta = definePrototype({
  title: "Spec Cycle · Delivery",
  spec: "spec-cycle-panel",
  surface: "SC6",
  route: "/sessions/$id",
  states: [
    { id: "checks-running", label: "SC6 - Delivery - automated checks running on PR #418" },
    { id: "ci-red", label: "SC6 - Delivery - failed check sent back by conductor for a fix" },
    { id: "review-bots-pending", label: "SC6 - Delivery - waiting on CodeRabbit & Greptile" },
    { id: "qa-in-progress", label: "SC6 - Delivery - product journeys running in lab" },
    {
      id: "ready-to-merge",
      label: "SC6 - Delivery - all green, waiting for operator merge on PR #418",
    },
    { id: "merged", label: "SC6 - Delivery - PR #418 merged to main" },
    { id: "no-forge", label: "SC6 - Delivery - verified locally, waiting for operator merge" },
    { id: "not-started", label: "SC6 - Delivery - waiting for review to finish" },
  ],
});

const BASE: DeliveryPreset = {
  snapshot: DELIVERING_CHECKS_SPEC,
  delivery: DELIVERY_CHECKS_RUNNING,
};

const PRESETS: Record<string, DeliveryPreset> = {
  "checks-running": BASE,
  "ci-red": {
    snapshot: CI_RED_SPEC,
    delivery: DELIVERY_CI_RED,
  },
  "review-bots-pending": {
    snapshot: DELIVERING_BOTS_SPEC,
    delivery: DELIVERY_BOTS_PENDING,
  },
  "qa-in-progress": {
    snapshot: DELIVERING_QA_SPEC,
    delivery: DELIVERY_QA_IN_PROGRESS,
  },
  "ready-to-merge": {
    snapshot: READY_TO_MERGE_SPEC,
    delivery: DELIVERY_READY_TO_MERGE,
  },
  merged: {
    snapshot: DELIVERED_SPEC,
    delivery: DELIVERY_MERGED,
  },
  "no-forge": {
    snapshot: LOCAL_VERIFIED_SPEC,
    delivery: DELIVERY_NO_FORGE,
  },
  "not-started": {
    snapshot: RUNNING_SPEC,
    delivery: null,
  },
};

export default function SpecCycleDeliveryPrototype({ state }: PrototypeProps) {
  return <DeliveryScreen key={state} preset={PRESETS[state] ?? BASE} />;
}
