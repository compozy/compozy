import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";

import type { AuthoredFileKind } from "../stores/agent-authored-file-editor-store";

const fileLabels = { soul: "SOUL.md", heartbeat: "HEARTBEAT.md" };

const failureMessages = {
  validate: m.agent_editors_failed_validate,
  save: m.agent_editors_failed_save,
  create: m.agent_editors_failed_create,
  restore: m.agent_editors_failed_restore,
};

const successMessages = {
  save: m.agent_editors_file_saved,
  create: m.agent_editors_file_created,
  restore: m.agent_editors_file_restored,
};

export function operationFailureFallback(
  kind: AuthoredFileKind,
  operation: keyof typeof failureMessages
) {
  return failureMessages[operation]({ file: fileLabels[kind] }, { locale: getLocale() });
}

export function operationSuccessMessage(
  kind: AuthoredFileKind,
  operation: keyof typeof successMessages
) {
  return successMessages[operation]({ file: fileLabels[kind] }, { locale: getLocale() });
}
