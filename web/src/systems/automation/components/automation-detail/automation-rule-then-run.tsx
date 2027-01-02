import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { ListChecks } from "@compozy/ui/icons";

import type { LinkedActions } from "../../hooks/use-linked-actions";
import type { AutomationJob } from "../../types";
import { OpenHeartbeatButton } from "../open-heartbeat-button";
import { RuleRow } from "./automation-rule-row";
import { RuleHeadline, RuleSubLine } from "./automation-rule-text";

/** Then run: the action that this schedule runs when it finds something, and what stops it. */
export function AutomationRuleThenRun({
  job,
  action,
}: {
  job: AutomationJob;
  action: LinkedActions;
}) {
  const locale = useLocale();
  const { block, title } = action;
  return (
    <RuleRow data-testid="automation-rule-then-run" label={m.automation_then_run({}, { locale })}>
      <RuleHeadline icon={ListChecks}>{title}</RuleHeadline>
      <RuleSubLine>
        {block === "missing"
          ? m.automation_action_gone_detail({}, { locale })
          : block
            ? m.automation_action_blocked_detail({}, { locale })
            : m.automation_then_run_hint({}, { locale })}
      </RuleSubLine>
      {block ? (
        <OpenHeartbeatButton
          agent={{
            name: job.agent_name,
            workspaceId: job.workspace_id ?? "",
            profile: job.profile_name,
          }}
          className="mt-2.5 self-start"
        />
      ) : null}
    </RuleRow>
  );
}
