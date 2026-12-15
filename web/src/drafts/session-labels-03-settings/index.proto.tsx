import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { LabelsWorkspace } from "../session-labels-shared/workspace";

export const meta = definePrototype({
  title: "Labels",
  spec: "session-labels",
  surface: "A · Settings",
  route: "/settings/labels",
  roles: ["operator", "viewer"],
  states: [
    { id: "catalog", label: "Labels in the default profile" },
    { id: "empty-catalog", label: "First label or group" },
    { id: "new-group", label: "New group · selection rule" },
    { id: "edit-label", label: "Edit High · name, color and group" },
    { id: "conflict", label: "Area · two values on one session" },
    { id: "validation", label: "Duplicate name · keep the draft" },
    { id: "delete-group", label: "Delete Area · keep both labels" },
    { id: "archived", label: "Archived labels" },
    { id: "restore-conflict", label: "Restore blocked by an active name" },
    { id: "stale", label: "Another window changed the catalog" },
    { id: "capacity", label: "100 active labels" },
    { id: "failed", label: "Couldn’t load labels" },
    { id: "loading", label: "Loading groups and labels" },
    { id: "offline", label: "omarchy · saved labels only" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <LabelsWorkspace key={state + role} screen="settings" state={state} role={role} />;
}
