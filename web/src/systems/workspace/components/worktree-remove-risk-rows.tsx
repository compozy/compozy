import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { ArrowUpFromLine, FileDiff, FileX } from "@compozy/ui/icons";

import { Icon, cn } from "@compozy/ui";

import type { WorktreeRemovalRisk } from "../lib/worktree-refusal";

export interface WorktreeRiskRowProps {
  icon: typeof FileDiff;
  what: string;
  quantity: string;
  why: string;
  compact: boolean;
}

/** One blocker, quantified. The "why" is the sentence that prevents the mistake. */
function WorktreeRiskRow({ icon, what, quantity, why, compact }: WorktreeRiskRowProps) {
  return (
    <li
      data-slot="worktree-risk-row"
      className={cn(
        "grid grid-cols-[16px_minmax(0,1fr)] gap-x-2",
        compact ? "py-0.5" : "border-b border-line-soft py-2.5 last:border-b-0"
      )}
    >
      <Icon as={icon} size="sm" className="mt-0.5 justify-self-center text-warning" />
      <span className="flex min-w-0 flex-col gap-0.5">
        <span className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 wrap-anywhere">
          <span dir="auto" className="text-small-body font-medium text-fg">
            {what}
          </span>
          <span dir="ltr" className="font-mono text-mono-id text-subtle tabular-nums">
            {quantity}
          </span>
        </span>
        {compact ? null : (
          <span className="text-form-hint wrap-anywhere text-subtle rtl:text-right rtl:[unicode-bidi:plaintext]">
            {why}
          </span>
        )}
      </span>
    </li>
  );
}

export interface WorktreeRemovalRiskRowsProps {
  risk: WorktreeRemovalRisk;
  worktreeName: string;
  branch: string;
  /** One line per blocker, without the explanation — for dense per-target lists. */
  compact?: boolean;
  className?: string;
}

/**
 * Names exactly what is at risk. Rows render only for blockers that are real —
 * a zero count is not a blocker and must not pad the list.
 */
export function WorktreeRemovalRiskRows({
  risk,
  worktreeName,
  branch,
  compact = false,
  className,
}: WorktreeRemovalRiskRowsProps) {
  const locale = useLocale();

  return (
    <ul data-testid="worktree-remove-risks" className={cn("flex flex-col", className)}>
      {risk.changedFiles > 0 ? (
        <WorktreeRiskRow
          compact={compact}
          icon={FileDiff}
          what={
            risk.changedFiles === 1
              ? m.workspace_changed_one({}, { locale })
              : m.workspace_changed_many({ count: risk.changedFiles }, { locale })
          }
          quantity={`+${risk.insertions} −${risk.deletions}`}
          why={m.workspace_uncommitted_changes_in_worktree_name_removing_the_checkout(
            { worktree_name: worktreeName },
            { locale }
          )}
        />
      ) : null}
      {risk.leftoverFiles > 0 ? (
        <WorktreeRiskRow
          compact={compact}
          icon={FileX}
          what={
            risk.leftoverFiles === 1
              ? m.workspace_leftover_one({}, { locale })
              : m.workspace_leftover_many({ count: risk.leftoverFiles }, { locale })
          }
          quantity={m.workspace_no_git({}, { locale })}
          why={m.workspace_worktree_name_lost_its_git_metadata_so_git(
            { worktree_name: worktreeName },
            { locale }
          )}
        />
      ) : null}
      {risk.unpushedCommits > 0 ? (
        <WorktreeRiskRow
          compact={compact}
          icon={ArrowUpFromLine}
          what={
            risk.unpushedCommits === 1
              ? m.workspace_unpushed_one({}, { locale })
              : m.workspace_unpushed_many({ count: risk.unpushedCommits }, { locale })
          }
          quantity={`↑${risk.unpushedCommits}`}
          why={m.workspace_branch_has_commits_on_no_other_branch_or({ branch }, { locale })}
        />
      ) : null}
    </ul>
  );
}
