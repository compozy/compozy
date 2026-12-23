/** The case list, a view of Activity. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Activity } from "@compozy/ui/icons";

import { ActivityTitle } from "../case-tracking-shared/activity-switch";
import { ReviewFrame } from "../case-tracking-shared/review-frame";
import { CaseList } from "./case-list";
import { scenarioOf } from "./scenarios";

export const meta = definePrototype({
  title: "Cases",
  spec: "case-tracking-view",
  surface: "S1 S7 S10",
  route: "/cases",
  states: [
    { id: "default", label: "Needs you first, then the latest" },
    { id: "thousands", label: "Flow 11 · 4,218 cases" },
    { id: "filtered", label: "Flow 11 · Filtered by source and state" },
    { id: "other-signal", label: "Flow 7 · Search matches another signal" },
    { id: "grouped", label: "Grouped by source" },
    { id: "options", label: "View options open" },
    { id: "no-work", label: "Signals with no work started, shown" },
    { id: "only-no-work", label: "Only signals with no work started" },
    { id: "no-match", label: "No case matches" },
    { id: "first-use", label: "No case yet" },
    { id: "loading", label: "Loading" },
    { id: "error", label: "Read failed, nothing to show" },
    { id: "error-kept", label: "Read failed, last data kept" },
    { id: "stale", label: "Connection lost" },
    { id: "new-items", label: "Updated cases offered" },
    { id: "paused", label: "The always-on agent is paused" },
    { id: "default-pt", label: "Needs you first · pt-BR" },
  ],
});

export default function CaseListPrototype({ state }: PrototypeProps) {
  return (
    <ReviewFrame glyph={<Activity />} state={state} title={<ActivityTitle />}>
      <CaseList key={state} scenario={scenarioOf(state)} />
    </ReviewFrame>
  );
}
