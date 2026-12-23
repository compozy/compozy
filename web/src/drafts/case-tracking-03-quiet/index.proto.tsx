/** Heartbeats that called no model, a view of Activity. */
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { Activity } from "@compozy/ui/icons";

import { ActivityTitle } from "../case-tracking-shared/activity-switch";
import { ReviewFrame } from "../case-tracking-shared/review-frame";
import { QuietHeartbeats } from "./quiet-heartbeats";
import { scenarioOf } from "./scenarios";

export const meta = definePrototype({
  title: "Quiet heartbeats",
  spec: "case-tracking-view",
  surface: "S6 S7",
  route: "/activity",
  states: [
    { id: "default", label: "Flow 1 · Quiet day" },
    { id: "group-open", label: "Flow 1 · One reason open" },
    { id: "group-loading", label: "One reason open, loading" },
    { id: "group-error", label: "One reason open, read failed" },
    { id: "source-failed", label: "Flow 9 · A source failed" },
    { id: "source-failed-week", label: "Flow 9 · Failed earlier in the week" },
    { id: "source-failed-model", label: "A source failed in a heartbeat that called a model" },
    { id: "source-failed-both", label: "The same source failed with and without a model" },
    { id: "source-failed-model-pt", label: "A source failed with a model · pt-BR" },
    { id: "called-model", label: "Some heartbeats called a model" },
    { id: "not-recorded", label: "Source results not recorded" },
    { id: "history", label: "History starts inside the period" },
    { id: "paused", label: "One agent paused, one with Heartbeat off" },
    { id: "empty", label: "No heartbeat yet" },
    { id: "loading", label: "Loading" },
    { id: "error", label: "Read failed" },
    { id: "default-pt", label: "Flow 1 · Quiet day · pt-BR" },
    { id: "source-failed-pt", label: "Flow 9 · A source failed · pt-BR" },
  ],
});

export default function QuietHeartbeatsPrototype({ state }: PrototypeProps) {
  return (
    <ReviewFrame glyph={<Activity />} state={state} title={<ActivityTitle />}>
      <QuietHeartbeats key={state} scenario={scenarioOf(state)} />
    </ReviewFrame>
  );
}
