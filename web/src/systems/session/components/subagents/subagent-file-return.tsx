import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import { useRelativeTick } from "@compozy/ui";

import { subagentFileReturnGroup } from "../../lib/subagent-return";
import type { SubagentReturnProps } from "./subagent-code-return";
import { SubagentReturnGroup } from "./subagent-return-group";

/** The listed files that came back. Absent when the call listed no files. */
export function SubagentFileReturn({ subagent, onRetry }: SubagentReturnProps) {
  const locale = useLocale();
  const now = useRelativeTick(subagent.file_return?.expires_at ?? "");
  const group = subagentFileReturnGroup(subagent, now, locale);
  if (!group) return null;
  return (
    <SubagentReturnGroup
      group={group}
      onRetry={onRetry}
      slot="subagent-file-return"
      title={m.session_subagents_files({}, { locale })}
    />
  );
}
