import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { LabelsWorkspace } from "../session-labels-shared/workspace";

export const meta = definePrototype({
  title: "List",
  spec: "session-labels",
  surface: "B–E · Session list",
  route: "/sessions",
  roles: ["operator", "viewer"],
  states: [
    { id: "populated", label: "Pinned and active sessions by computer" },
    { id: "picker", label: "Fix login · priority and areas" },
    { id: "first-label", label: "First label in an empty profile" },
    { id: "create-failure", label: "Quick creation · retry the assignment" },
    { id: "combined", label: "Web or API, and Release" },
    { id: "path", label: "Check tokens · matching grandchild" },
    { id: "no-results", label: "No matching priority · clear filters" },
    { id: "grouped", label: "Priority sections in manual order" },
    { id: "pinned-family", label: "A pinned parent and a pin inside its tree" },
    { id: "bulk", label: "Two top-level sessions and one skipped child" },
    { id: "bulk-failure", label: "Bulk update · retry only Update docs" },
    { id: "shared-filter", label: "Urgent on both computers" },
    { id: "loading", label: "Loading with Release still applied" },
    { id: "volume", label: "Children, subagents, model switch and long labels" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <LabelsWorkspace key={state + role} screen="list" state={state} role={role} />;
}
