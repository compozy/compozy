import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { fullSuggestionList, routineSuggestion } from "../mocks/routine-suggestion";
import { AutomationSuggestionsCard } from "./automation-suggestions-card";
import { RoutineEvidenceLinks } from "./automation-routine-evidence";

export const meta = definePrototype({
  title: "Review a routine suggestion",
  surface: "Automations",
  route: "/automations",
  states: [
    { id: "weekly", label: "Four requests in three conversations" },
    { id: "deleted", label: "Deleted conversation" },
    { id: "full", label: "Five pending suggestions" },
  ],
});
export default function AutomationSuggestionsPrototype({ state }: PrototypeProps) {
  return (
    <AutomationSuggestionsCard
      suggestions={state === "full" ? fullSuggestionList : [routineSuggestion]}
      onAccept={() => undefined}
      onDismiss={() => undefined}
      renderEvidence={ids => (
        <RoutineEvidenceLinks
          sessionIds={ids}
          unavailable={state === "deleted" ? ["operations"] : []}
        />
      )}
    />
  );
}
