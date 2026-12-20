import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  HelpTip,
  cn,
} from "@compozy/ui";
import {
  ChevronDown,
  ChevronsDownUp,
  ChevronsUpDown,
  Columns2,
  GitPullRequest,
  ListTree,
  RefreshCw,
  Rows3,
} from "@compozy/ui/icons";

import type {
  SessionChangesScope,
  SessionChangesSummary,
} from "../../adapters/session-changes-api";
import { changesHeadLabel, formatChangeCount } from "../../lib/session-changes";
import type { SessionDiffMode } from "../../hooks/use-session-review-panel-state";
import { BaseRefSelector } from "./base-ref-selector";
import { ChangesIconAction } from "./session-changes-states";

const SCOPE_LABEL = (locale: Locale): Record<SessionChangesScope, string> => ({
  get branch() {
    return m.session_work_branch({}, { locale });
  },
  get uncommitted() {
    return m.session_work_uncommitted({}, { locale });
  },
});

function ScopeMenu({
  scope,
  branchAvailable,
  onScopeChange,
}: {
  scope: SessionChangesScope;
  branchAvailable: boolean;
  onScopeChange: (scope: SessionChangesScope) => void;
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="xs"
            aria-label={m.session_work_scope_value(
              { value: SCOPE_LABEL(locale)[scope] },
              { locale }
            )}
            data-testid="changes-scope"
          />
        }
      >
        {SCOPE_LABEL(locale)[scope]}
        <ChevronDown aria-hidden data-icon="inline-end" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="min-w-36">
        <DropdownMenuRadioGroup
          value={scope}
          onValueChange={value => onScopeChange(value as SessionChangesScope)}
        >
          {/* No resolvable base: only Uncommitted is offered (US-008.EC-2). */}
          {branchAvailable ? (
            <DropdownMenuRadioItem value="branch" closeOnClick data-testid="changes-scope-branch">
              {m.session_work_branch({}, { locale })}
            </DropdownMenuRadioItem>
          ) : null}
          <DropdownMenuRadioItem
            value="uncommitted"
            closeOnClick
            data-testid="changes-scope-uncommitted"
          >
            {m.session_work_uncommitted({}, { locale })}
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function ChangeTotals({ totals }: { totals: SessionChangesSummary["totals"] }) {
  const locale = useLocale();

  const partial = totals.partial === true;
  const counts = (
    <span
      className="flex shrink-0 items-center gap-1.5 font-mono text-xs tabular-nums"
      data-testid="changes-totals"
    >
      <span className="text-success">+{formatChangeCount(totals.additions, partial, locale)}</span>
      <span className="text-destructive">
        −{formatChangeCount(totals.deletions, partial, locale)}
      </span>
    </span>
  );
  if (!partial) return counts;
  return (
    <span className="inline-flex shrink-0 items-center gap-0.5">
      {counts}
      <span className="sr-only">
        {m.session_work_lower_bound_large_or_binary_untracked_files_arent({}, { locale })}
      </span>
      <HelpTip label={m.session_work_about_partial_totals({}, { locale })}>
        {m.session_work_large_or_binary_untracked_files_arent_fully_counted({}, { locale })}
      </HelpTip>
    </span>
  );
}

export interface SessionChangesHeaderProps {
  workspaceId: string;
  sessionId: string;
  summary: SessionChangesSummary | undefined;
  /** The scope the header shows before a summary arrives. */
  scope: SessionChangesScope;
  /** The compared base; also shown before a summary when the chosen base was not found. */
  baseRef: string | undefined;
  branchAvailable: boolean;
  baseOpen: boolean;
  onBaseOpenChange: (open: boolean) => void;
  onScopeChange: (scope: SessionChangesScope) => void;
  onBaseChange: (ref: string) => void;
  refreshing: boolean;
  onRefresh: () => void;
  diffMode: SessionDiffMode;
  /** Narrow windows force unified diffs; the toggle is then unavailable. */
  diffModeLocked: boolean;
  onDiffModeToggle: () => void;
  allCollapsed: boolean;
  onCollapseAllToggle: () => void;
  treeOpen: boolean;
  onTreeToggle: () => void;
}

/**
 * The Changes header row (`_uiux.md` S2): scope menu, totals, `head → base ▾`, the PR, and the
 * icon toolbar (Refresh, split/unified, collapse all, files tree).
 */
export function SessionChangesHeader(props: SessionChangesHeaderProps) {
  const locale = useLocale();

  const { summary } = props;
  const scope = summary?.scope === "uncommitted" ? "uncommitted" : props.scope;
  const pullRequest = summary?.pull_request;
  return (
    <div
      className="flex min-h-9 shrink-0 flex-wrap items-center gap-x-1.5 gap-y-1 border-b border-line-soft px-2 py-1"
      data-testid="changes-header"
    >
      <ScopeMenu
        scope={scope}
        branchAvailable={props.branchAvailable}
        onScopeChange={props.onScopeChange}
      />
      {summary ? <ChangeTotals totals={summary.totals} /> : null}
      {scope === "branch" && props.baseRef ? (
        <span className="flex min-w-0 flex-[1_1_9rem] items-center gap-0.5 text-xs text-muted-foreground">
          <span className="min-w-0 truncate font-mono text-fg-2" data-testid="changes-head">
            {summary ? changesHeadLabel(summary.head) : ""}
          </span>
          <span aria-hidden>→</span>
          <BaseRefSelector
            workspaceId={props.workspaceId}
            sessionId={props.sessionId}
            value={props.baseRef}
            open={props.baseOpen}
            onOpenChange={props.onBaseOpenChange}
            onSelect={props.onBaseChange}
          />
        </span>
      ) : null}
      {pullRequest ? (
        <a
          href={pullRequest.url}
          target="_blank"
          rel="noreferrer"
          className="inline-flex shrink-0 items-center gap-1 rounded-pill px-1.5 font-mono text-xs text-fg-2 hover:bg-surface-2 focus-visible:shadow-focus-ring focus-visible:outline-none"
          data-testid="changes-pull-request"
        >
          <GitPullRequest aria-hidden className="size-3" />#{pullRequest.number}
        </a>
      ) : null}
      <div className="ml-auto flex shrink-0 items-center gap-0.5">
        <ChangesIconAction
          label={m.session_work_refresh({}, { locale })}
          testId="changes-refresh"
          disabled={props.refreshing}
          onClick={props.onRefresh}
        >
          <RefreshCw
            aria-hidden
            className={cn("size-3.5", props.refreshing && "app-motion-safe:animate-spin")}
          />
        </ChangesIconAction>
        <ChangesIconAction
          label={
            props.diffMode === "split"
              ? m.session_work_unified_diff({}, { locale })
              : m.session_work_split_diff({}, { locale })
          }
          testId="changes-diff-mode"
          pressed={props.diffMode === "split"}
          disabled={props.diffModeLocked}
          onClick={props.onDiffModeToggle}
        >
          {props.diffMode === "split" ? (
            <Rows3 aria-hidden className="size-3.5" />
          ) : (
            <Columns2 aria-hidden className="size-3.5" />
          )}
        </ChangesIconAction>
        <ChangesIconAction
          label={
            props.allCollapsed
              ? m.session_work_expand_all({}, { locale })
              : m.session_work_collapse_all({}, { locale })
          }
          testId="changes-collapse-all"
          onClick={props.onCollapseAllToggle}
        >
          {props.allCollapsed ? (
            <ChevronsUpDown aria-hidden className="size-3.5" />
          ) : (
            <ChevronsDownUp aria-hidden className="size-3.5" />
          )}
        </ChangesIconAction>
        <ChangesIconAction
          label={
            props.treeOpen
              ? m.session_work_hide_files({}, { locale })
              : m.session_work_show_files({}, { locale })
          }
          testId="changes-tree-toggle"
          pressed={props.treeOpen}
          onClick={props.onTreeToggle}
        >
          <ListTree aria-hidden className="size-3.5" />
        </ChangesIconAction>
      </div>
    </div>
  );
}
