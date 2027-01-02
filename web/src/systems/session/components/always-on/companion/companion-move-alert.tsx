import * as m from "@compozy/i18n/messages/agent_moves";
import { useLocale } from "@compozy/i18n/react";
import { MonitorUp, TriangleAlert } from "@compozy/ui/icons";

import { Alert, AlertDescription, AlertTitle, HelpTip } from "@compozy/ui";

import type { AgentMoveNotice } from "../../../lib/agent-move-copy";

/** Why this copy of the agent starts no work: a move holds it, or it works on another computer. */
export function CompanionMoveAlert({ notice }: { notice: AgentMoveNotice }) {
  const locale = useLocale();
  const Icon = notice.tone === "warning" ? TriangleAlert : MonitorUp;
  return (
    <Alert data-testid="companion-move-alert" variant={notice.tone}>
      <Icon aria-hidden="true" className="size-4" />
      <AlertTitle className="flex items-center gap-1.5">
        {notice.title}
        {notice.help ? (
          <HelpTip label={m.agent_moves_help_label({}, { locale })}>{notice.help}</HelpTip>
        ) : null}
      </AlertTitle>
      <AlertDescription>{notice.body}</AlertDescription>
    </Alert>
  );
}
