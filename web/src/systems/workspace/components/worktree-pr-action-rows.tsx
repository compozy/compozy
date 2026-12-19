import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { ExternalLinkIcon, GitPullRequestDraftIcon, GitPullRequestIcon } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { DropdownMenuItem, Spinner, SplitButton } from "@compozy/ui";

export type WorktreePrActionKey = "draft" | "create" | "view" | "browser";

export interface WorktreePrActionRow {
  key: WorktreePrActionKey;
  label: string;
  primary?: boolean;
  blocked?: boolean;
  /** Verbatim daemon reason. */
  reason?: string;
  url?: string;
}

interface WorktreePrActionRowsProps {
  rows: readonly WorktreePrActionRow[];
  submittingKey?: WorktreePrActionKey;
  onSelect: (row: WorktreePrActionRow) => void;
}

const ICON: Record<WorktreePrActionKey, ReactNode> = {
  draft: <GitPullRequestDraftIcon aria-hidden="true" />,
  create: <GitPullRequestIcon aria-hidden="true" />,
  view: <ExternalLinkIcon aria-hidden="true" />,
  browser: <ExternalLinkIcon aria-hidden="true" />,
};

const PENDING_LABEL: Record<WorktreePrActionKey, string> = {
  get draft() {
    return m.workspace_opening_draft();
  },
  get create() {
    return m.workspace_opening();
  },
  get view() {
    return m.workspace_opening();
  },
  get browser() {
    return m.workspace_opening();
  },
};

/**
 * The PR step's footer control. The primary verb is the split action; draft
 * and the compare link sit in the menu — the same pattern as commit. An empty
 * menu collapses to a single button. Every item exists because the payload
 * offers it; nothing is speculative.
 */
export function WorktreePrActionRows({ rows, submittingKey, onSelect }: WorktreePrActionRowsProps) {
  const locale = useLocale();

  const primary = rows.find(row => row.primary) ?? rows[0];
  if (!primary) return null;
  const alternatives = rows.filter(row => row.key !== primary.key);

  return (
    <SplitButton
      blocked={primary.blocked}
      blockedReason={primary.reason}
      data-action={primary.key}
      data-slot="worktree-pr-action"
      disabled={submittingKey !== undefined}
      icon={submittingKey === primary.key ? <Spinner className="size-3" /> : ICON[primary.key]}
      label={submittingKey === primary.key ? PENDING_LABEL[primary.key] : primary.label}
      menuLabel={m.workspace_pr_actions({}, { locale })}
      onAction={() => onSelect(primary)}
    >
      {alternatives.length === 0
        ? undefined
        : alternatives.map(row => (
            <DropdownMenuItem
              data-action={row.key}
              data-slot="worktree-pr-action"
              disabled={row.blocked || submittingKey !== undefined}
              key={row.key}
              onClick={() => onSelect(row)}
            >
              {ICON[row.key]}
              <span>{row.label}</span>
              {row.blocked && row.reason ? (
                <span className="ms-auto min-w-0 flex-1 text-end text-form-hint wrap-anywhere whitespace-normal text-subtle">
                  {row.reason}
                </span>
              ) : null}
            </DropdownMenuItem>
          ))}
    </SplitButton>
  );
}
