import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { LabelsWorkspace } from "../session-labels-shared/workspace";

export const meta = definePrototype({
  title: "Kanban",
  spec: "session-labels",
  surface: "F · Session board",
  route: "/sessions?view=board",
  roles: ["operator", "viewer"],
  states: [
    { id: "together", label: "Priority across both computers" },
    { id: "expanded", label: "Fix login · linked sessions" },
    { id: "status", label: "Five status columns" },
    { id: "separate", label: "Priority in each computer’s own order" },
    { id: "shared-filter", label: "Urgent only · move out of view" },
    { id: "create-remote", label: "Create Normal on omarchy" },
    { id: "partial-move", label: "Remote creation · retry the move" },
    { id: "rollback", label: "Rejected move · priority unchanged" },
    { id: "archived-column", label: "Archived priority · read-only destination" },
    { id: "column-error", label: "High is unavailable · retry one column" },
    { id: "offline", label: "omarchy offline · cached sessions" },
    { id: "permission", label: "View only · no drag or edits" },
    { id: "no-results", label: "No cards match the filters" },
    { id: "volume", label: "A full column with independent paging" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <LabelsWorkspace key={state + role} screen="kanban" state={state} role={role} />;
}
