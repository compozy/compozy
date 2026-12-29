import type { ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import * as shell from "@compozy/i18n/messages/shell_core";
import { ProjectApprovalsView, SettingsApiError, useProjectApprovals } from "@/systems/settings";

export function ProjectApprovals({
  openAll,
  fallback = null,
}: {
  openAll?: () => void;
  fallback?: ReactNode;
}) {
  const review = useProjectApprovals();
  const locale = useLocale();
  const { project, error, failure } = review;
  if (!project) return fallback;

  const readError =
    error instanceof SettingsApiError
      ? error.message
      : shell.shell_core_read_approvals({}, { locale });
  const changeError =
    failure instanceof SettingsApiError
      ? failure.code === "project_declaration_changed"
        ? m.settings_forms_review_changed({}, { locale })
        : failure.message
      : m.settings_forms_approval_error({}, { locale });

  return (
    <ProjectApprovalsView
      review={{
        ...review,
        project,
        error: error ? readError : null,
        failure: failure ? changeError : null,
      }}
      openAll={openAll}
      fallback={fallback}
    />
  );
}
