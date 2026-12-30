import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { monthlyLimitFixture } from "../../mocks/check-in-control-fixtures";
import { CheckInMonthlyBudget } from "./check-in-monthly-budget";
export const meta = definePrototype({
  title: "Monthly budget",
  route: "/agents/triage",
  states: [
    { id: "paused", label: "Monthly pause" },
    { id: "read-only", label: "Read only" },
  ],
});
export default function Prototype({ state }: PrototypeProps) {
  return (
    <CheckInMonthlyBudget
      instance={monthlyLimitFixture}
      readOnly={state === "read-only"}
      saving={false}
      onSave={() => {}}
      onResume={() => {}}
    />
  );
}
