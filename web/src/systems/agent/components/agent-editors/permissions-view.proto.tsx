import { definePrototype, type PrototypeProps } from "@protohq/cli";
import { createDefaultAgentCreateDraft } from "../../lib/agent-create-draft";
import { permissionsProps } from "../../mocks/permissions-fixtures";
import { AgentCreatePermissionsSection } from "../agent-create-permissions-section";
import { AgentPermissionsView } from "./permissions-view";

export const meta = definePrototype({
  title: "Agent permissions",
  route: "/agents/triage/permissions",
  states: [
    { id: "new", label: "New always-on agent" },
    { id: "existing", label: "Existing agent at Accept edits" },
    { id: "dismissed", label: "Offer dismissed" },
    { id: "unavailable", label: "No reviewer model" },
    { id: "locked", label: "Read-only permissions" },
  ],
});

export default function Prototype({ state }: PrototypeProps) {
  if (state === "new") {
    return (
      <AgentCreatePermissionsSection
        draft={{ ...createDefaultAgentCreateDraft(false), kind: "always_on" }}
        duplicate={false}
        noModel={false}
        onDraftChange={() => {}}
      />
    );
  }
  return (
    <AgentPermissionsView
      {...permissionsProps({
        level: state === "unavailable" ? "auto" : "approve-edits",
        offer: state === "existing" ? { accept: () => {}, dismiss: () => {} } : undefined,
        readOnly: state === "locked",
        reviewer: state === "unavailable" ? "unavailable" : "available",
      })}
    />
  );
}
