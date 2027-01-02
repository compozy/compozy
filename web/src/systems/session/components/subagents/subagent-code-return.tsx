import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import { useRelativeTick } from "@compozy/ui";

import { subagentCodeReturnGroup } from "../../lib/subagent-return";
import { SubagentReturnGroup } from "./subagent-return-group";
import type { SubagentView } from "./types";

export interface SubagentReturnProps {
  subagent: SubagentView;
  /** Asks the other computer to send the parts that did not come back. */
  onRetry?: () => Promise<unknown>;
}

/** The commits that came back from the other computer, or why they did not. */
export function SubagentCodeReturn({ subagent, onRetry }: SubagentReturnProps) {
  const locale = useLocale();
  const now = useRelativeTick(subagent.code_return?.expires_at ?? "");
  const group = subagentCodeReturnGroup(subagent, now, locale);
  if (!group) return null;
  return (
    <SubagentReturnGroup
      group={group}
      onRetry={onRetry}
      slot="subagent-code-return"
      title={m.session_subagents_code({}, { locale })}
    />
  );
}
