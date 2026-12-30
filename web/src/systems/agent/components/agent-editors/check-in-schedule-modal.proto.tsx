import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { scheduleModeFixture } from "../../mocks/check-in-control-fixtures";
import { CheckInScheduleModal } from "./check-in-schedule-modal";

export const meta = definePrototype({
  title: "Check-in schedule modes",
  route: "/agents/triage",
  states: [
    { id: "act", label: "Do the work" },
    { id: "check", label: "Check quietly" },
    { id: "report_always", label: "Always send a report" },
  ],
});

export default function Prototype({ state }: PrototypeProps) {
  return (
    <CheckInScheduleModal
      key={state}
      open
      mode="create"
      initialDraft={scheduleModeFixture(state)}
      readTools={[]}
      readOnly={false}
      saving={false}
      onOpenChange={() => {}}
      onSubmit={() => Promise.resolve()}
    />
  );
}
