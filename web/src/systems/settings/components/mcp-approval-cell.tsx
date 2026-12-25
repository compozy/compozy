import * as m from "@compozy/i18n/messages/settings_mcp";
import { useLocale } from "@compozy/i18n/react";
import { Pill } from "@compozy/ui";

import type { MCPApprovalReason } from "../lib/mcp-runtime-view-model";

export interface MCPApprovalCellProps {
  reason: MCPApprovalReason;
  /** A refused Allow (the file changed in between, or another failure), shown under the pill. */
  error?: string | null;
}

/**
 * The status cell of a project-file server waiting for the operator's Allow. The Allow button
 * sits in the row's actions; this cell says why it waits. The sentences fill the cell but ask for
 * 144px only, so a long one wraps beside the actions of a narrow row.
 */
export function MCPApprovalCell({ reason, error }: MCPApprovalCellProps) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-0.5">
      <Pill form="plain" tone="warning">
        <Pill.Dot />
        {m.settings_mcp_waiting_for_approval({}, { locale })}
      </Pill>
      <span className="w-36 min-w-full text-eyebrow text-subtle">
        {reason === "changed"
          ? m.settings_mcp_changed_since_you_allowed_it({}, { locale })
          : m.settings_mcp_added_by_a_file_in_this_project({}, { locale })}
      </span>
      {error ? (
        <span className="w-36 min-w-full text-eyebrow wrap-anywhere text-destructive" role="alert">
          {error}
        </span>
      ) : null}
    </div>
  );
}
