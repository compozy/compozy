import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import * as shell from "@compozy/i18n/messages/shell_core";
import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { projectDeclarationFixtures } from "../mocks/project-declaration-fixtures";
import { ProjectApprovalsView } from "./project-approvals";

export const meta = definePrototype({
  title: "Project approvals",
  route: "/settings/general",
  surface: "Settings",
  states: [
    { id: "review", label: "Waiting and approved" },
    { id: "hooks", label: "Waiting hook" },
    { id: "long", label: "Long command" },
    { id: "pending", label: "Saving" },
    { id: "changed", label: "Declaration changed" },
    { id: "loading", label: "Loading" },
    { id: "error", label: "Read error" },
    { id: "empty", label: "No declarations" },
  ],
});

const ignore = () => undefined;

export default function ProjectApprovalsPrototype({ state }: PrototypeProps) {
  const locale = useLocale();
  return (
    <ProjectApprovalsView
      review={{
        project: "Acme",
        profile: "default",
        data: projectDeclarationFixtures(state),
        error: state === "error" ? shell.shell_core_read_approvals({}, { locale }) : null,
        failure: state === "changed" ? m.settings_forms_review_changed({}, { locale }) : null,
        isLoading: state === "loading",
        pending: state === "pending",
        change: ignore,
        retry: ignore,
      }}
      openAll={state === "hooks" ? ignore : undefined}
    />
  );
}
