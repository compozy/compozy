import { PageContent } from "@compozy/ui";
import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { HeldActionDock, type HeldActionDockProps } from "../../held-action-dock";
import { companionPanelState } from "../../../mocks/companion-panel";
import { AlwaysOnCompanionPanelView } from "./always-on-companion-panel-view";

export const meta = definePrototype({
  title: "Always-on companion",
  spec: "always-on-autonomy",
  surface: "S19",
  route: "/sessions/$id",
  states: [
    { id: "together", label: "One decision of each type" },
    { id: "many", label: "All groups with more proposals" },
    { id: "scheduled", label: "Completed scheduled work" },
    { id: "team", label: "A team at work" },
    { id: "team-limit", label: "A team at the daily limit" },
    { id: "waits", label: "Answers that did not confirm" },
    { id: "incomplete", label: "A check that missed a source" },
    { id: "day-incomplete", label: "Today · A source did not answer" },
    { id: "day-unread", label: "Today · No complete check yet" },
    { id: "day-quiet", label: "Today · Nothing found" },
    { id: "day-limit", label: "Today · Daily limit of notices reached" },
    { id: "day-unavailable", label: "Today · Could not load" },
    { id: "partial", label: "Reports unavailable" },
    { id: "loading", label: "Loading reports" },
    { id: "empty", label: "No pending decisions" },
    { id: "offline", label: "Offline computer" },
  ],
});

export default function CompanionPrototype({ state }: PrototypeProps) {
  const panel = companionPanelState(state);
  const needs = panel.readOnly
    ? panel.needs
    : panel.needs && {
        ...panel.needs,
        renderHeld: (approval: HeldActionDockProps["approval"]) => (
          <HeldActionDock approval={approval} isSubmitting={false} decide={() => undefined} />
        ),
      };
  return (
    <PageContent density="compact" className="mx-auto h-dvh max-w-[390px] px-0">
      <AlwaysOnCompanionPanelView {...panel} needs={needs} />
    </PageContent>
  );
}
