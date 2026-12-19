import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { WorkspaceJournal } from "../integrated-browser-shared/journal";

export const meta = definePrototype({
  title: "Workspace Journal",
  spec: "integrated-browser",
  surface: "S5",
  route: "/browser/journal",
  roles: ["operator", "viewer"],
  states: [
    { id: "all", label: "All tabs · Today" },
    { id: "closed", label: "Closed tab · Staging" },
    { id: "exported", label: "Portable bundle · Entry files and images" },
    { id: "errors", label: "Errors only" },
    { id: "range", label: "Time range" },
    { id: "volume", label: "1,200 entries" },
    { id: "empty", label: "No journal entries" },
  ],
});

export default function Prototype({ state, role }: PrototypeProps) {
  return <WorkspaceJournal key={state + role} state={state} viewer={role === "viewer"} />;
}
