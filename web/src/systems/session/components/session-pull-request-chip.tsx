import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import {
  CheckCircle2,
  ChevronDownIcon,
  CircleAlertIcon,
  CircleHelpIcon,
  CircleSlashIcon,
  CircleX,
  ClockIcon,
  GitBranchIcon,
} from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  DropdownMenu,
  DropdownMenuTrigger,
  Spinner,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import { PULL_REQUEST_SHAPE_ICON, SESSION_CHIP_CLASS } from "./session-pull-request-chip-style";
import { SessionPullRequestDetails } from "./session-pull-request-details";
import { pullRequestChipModel, type PullRequestChipModel } from "../lib/pull-request-signal";
import type { PullRequestExitPlanView } from "../lib/pull-request-actions";
import type { SessionPullRequestFacts } from "../lib/session-pull-request";
import type { SessionPullRequestPromptKind } from "../lib/pull-request-menu-tree";
import {
  SessionPullRequestMenu,
  type SessionPullRequestMenuProps,
} from "./session-pull-request-menu";

export interface SessionPullRequestChipProps {
  facts: SessionPullRequestFacts;
  /** User-controllable sessions get exit actions and agent prompts in the menu. */
  controllable: boolean;
  /** The bound managed worktree's exit plan; absent for workspace-root sessions. */
  exitPlan?: PullRequestExitPlanView;
  exitRunning?: boolean;
  refreshing?: boolean;
  onExitAction?: (action: string) => void;
  onRefresh?: () => void;
  onPrompt?: (kind: SessionPullRequestPromptKind, text: string) => void;
  /** Opens the Review panel on Changes (US-007.AC-8); absent in user scope. */
  onReviewChanges?: () => void;
  /** Opens the session's worktree details; the menu shows `Worktree details` last. */
  onOpenWorktree?: () => void;
  /** The linked item's own verbs: where it runs, its child session, link and unlink. */
  link?: Pick<SessionPullRequestMenuProps, "worktree" | "onOpenSession" | "onLink" | "onUnlink">;
  /** Opens with the menu shown (prototypes and stories). */
  defaultMenuOpen?: boolean;
}

/** What the tooltip reads: the full branch name, or the PR and each of its signals. */
function chipSummary(model: PullRequestChipModel, locale: Locale = getLocale()): string {
  if (model.kind === "branch") return model.branch;
  return [
    model.ariaLabel,
    ...model.signals.map(signal => signal.label),
    model.stale && m.session_work_stale({}, { locale }),
  ]
    .filter(Boolean)
    .join(" · ");
}

/**
 * The session's branch or pull request in the head: the PR number or the branch name with one
 * status mark. The menu carries the details and the next delivery action. No branch renders nothing.
 */
export function SessionPullRequestChip({
  facts,
  controllable,
  exitPlan,
  exitRunning = false,
  refreshing = false,
  onExitAction,
  onRefresh,
  onPrompt,
  onReviewChanges,
  onOpenWorktree,
  link,
  defaultMenuOpen = false,
}: SessionPullRequestChipProps) {
  const locale = useLocale();

  const [menuOpen, setMenuOpen] = useState(defaultMenuOpen);
  const model = pullRequestChipModel(facts, locale);
  if (model === null) return null;
  const Glyph = model.kind === "branch" ? GitBranchIcon : PULL_REQUEST_SHAPE_ICON[model.shape];

  return (
    <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
      <Tooltip disabled={menuOpen}>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  aria-label={model.ariaLabel}
                  className={SESSION_CHIP_CLASS}
                  data-kind={model.kind}
                  data-slot="session-pull-request-chip"
                  data-stale={model.kind === "pull-request" && model.stale ? "true" : undefined}
                  data-testid="session-pull-request-chip"
                  size="sm"
                  type="button"
                  variant="quiet"
                />
              }
            />
          }
        >
          <Glyph aria-hidden className="size-3.5 shrink-0 text-muted-foreground" />
          {model.kind === "branch" ? (
            <span className={MONO_ID} data-slot="chip-branch">
              {model.branchLabel}
            </span>
          ) : (
            <span className="tabular-nums" data-slot="chip-number">
              #{model.number}
            </span>
          )}
          <ChipMark model={model} refreshing={refreshing} />
          <ChevronDownIcon aria-hidden="true" className="size-3 text-subtle" />
        </TooltipTrigger>
        <TooltipContent
          className="max-w-80 text-wrap wrap-anywhere"
          data-testid="session-pull-request-tooltip"
          side="bottom"
        >
          {chipSummary(model, locale)}
        </TooltipContent>
      </Tooltip>
      <SessionPullRequestMenu
        {...link}
        branch={facts.branch}
        controllable={controllable}
        exitPlan={exitPlan}
        exitRunning={exitRunning}
        header={<ChipMenuHeader model={model} />}
        label={
          model.kind === "branch"
            ? m.session_work_branch_actions({}, { locale })
            : m.session_work_pull_request_actions({}, { locale })
        }
        observedAt={facts.pull_request_lookup?.observed_at}
        onExitAction={onExitAction}
        onOpenWorktree={onOpenWorktree}
        onPrompt={onPrompt}
        onRefresh={onRefresh}
        onReviewChanges={onReviewChanges}
        pullRequest={facts.pull_request}
        refreshing={refreshing}
      />
    </DropdownMenu>
  );
}

const MONO_ID = "min-w-0 font-mono text-mono-id tracking-mono-id";

function ChipMenuHeader({ model }: { model: PullRequestChipModel }) {
  const locale = useLocale();

  const Glyph = model.kind === "branch" ? GitBranchIcon : PULL_REQUEST_SHAPE_ICON[model.shape];
  return (
    <>
      <div className="flex items-center gap-2 text-small-body font-medium text-fg">
        <Glyph aria-hidden className="size-4 shrink-0 text-muted-foreground" />
        {model.kind === "branch" ? (
          m.session_work_branch({}, { locale })
        ) : (
          <>
            {m.session_work_pull_request({}, { locale })}
            {model.number}
            <span className="ml-auto text-eyebrow text-muted-foreground">{model.word}</span>
          </>
        )}
      </div>
      <SessionPullRequestDetails model={model} />
    </>
  );
}

/**
 * One mark beside the number. A failure takes precedence over activity and keeps its words, so a
 * blocker stays readable at rest; stale facts show only their age mark.
 */
function ChipMark({ model, refreshing }: { model: PullRequestChipModel; refreshing: boolean }) {
  const locale = useLocale();

  if (model.kind === "branch") {
    if (refreshing)
      return <Spinner aria-label={m.session_work_refreshing({}, { locale })} className="size-3" />;
    return <BranchMarker marker={model.marker} />;
  }
  if (model.stale) {
    return (
      <span className="grid place-items-center text-subtle" data-slot="chip-stale">
        <ClockIcon aria-label={m.session_work_stale({}, { locale })} className="size-3" />
      </span>
    );
  }
  const failure = model.signals.find(signal => signal.tone === "destructive");
  if (failure) {
    const Mark = failure.id === "checks" ? CircleX : CircleAlertIcon;
    return (
      <span
        className="inline-flex items-center gap-1 text-destructive tabular-nums"
        data-signal={failure.id}
        data-slot="chip-signal"
        data-tone="destructive"
      >
        <Mark aria-hidden className="size-3.5" />
        {failure.label}
      </span>
    );
  }
  const pending = model.signals.find(signal => signal.mark === "spinner");
  if (refreshing || pending) {
    return (
      <span
        className="grid place-items-center text-muted-foreground"
        data-signal={pending?.id}
        data-slot="chip-signal"
      >
        <Spinner
          aria-label={refreshing ? m.session_work_refreshing({}, { locale }) : pending?.label}
          className="size-3"
        />
      </span>
    );
  }
  const ready = model.signals.find(signal => signal.id === "ready");
  if (!ready) return null;
  return (
    <span
      className="grid place-items-center text-success"
      data-signal="ready"
      data-slot="chip-signal"
      data-tone="success"
    >
      <CheckCircle2 aria-label={ready.label} className="size-3.5" />
    </span>
  );
}

function BranchMarker({ marker }: { marker: "pending" | "unavailable" | "incomplete" | null }) {
  const locale = useLocale();

  if (marker === null) return null;
  return (
    <span
      className="grid place-items-center text-subtle"
      data-marker={marker}
      data-slot="chip-marker"
    >
      {marker === "pending" ? (
        <StateGlyph label={m.session_work_looking_up({}, { locale })} size="sm" state="queued" />
      ) : marker === "unavailable" ? (
        <CircleSlashIcon
          aria-label={m.session_work_unavailable({}, { locale })}
          className="size-3"
        />
      ) : (
        <CircleHelpIcon
          aria-label={m.session_work_no_confirmed_match({}, { locale })}
          className="size-3.5"
        />
      )}
    </span>
  );
}
