import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { routineFixture } from "../../mocks/check-in-control-fixtures";
import { CheckInRoutine } from "./check-in-routine";
export const meta = definePrototype({
  title: "Check-in model and proposals",
  route: "/agents/triage",
  states: [
    { id: "priced", label: "Known input prices" },
    { id: "unpriced", label: "Unknown price" },
    { id: "fallback", label: "Agent model" },
    { id: "released", label: "Hold released" },
    { id: "error", label: "Unavailable" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <CheckInRoutine
      data={routineFixture(state)}
      failed={state === "error"}
      onRetry={() => {}}
      onChange={() => {}}
      onRelease={() => {}}
      releasing={false}
      readOnly={false}
    />
  );
}
