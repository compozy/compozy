import { useId, useState, type ComponentProps } from "react";
import type { LucideIcon } from "@compozy/ui/icons";
import {
  AlertCircle,
  Archive,
  ArrowRight,
  Bot,
  ChevronRight,
  Clock,
  History,
  MessageSquare,
  Play,
  Repeat2,
  RotateCcw,
  SkipForward,
} from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { Button, Empty, SkeletonRegion, StateGlyph, Time, cn } from "@compozy/ui";

import type { AutomationEntity } from "../../lib/automation-entity";
import { buildAutomationRunView } from "../../lib/automation-run-model";
import type { AutomationRunIcon, AutomationRunView } from "../../lib/automation-run-model";
import type { AutomationRun } from "../../types";
import { WorkspaceBadge, type WorkspaceBadgeIdentity } from "@/systems/workspace";
import {
  PANEL_SHELL,
  RUN_ROW_CHEVRON,
  RUN_ROW_GRID,
  RUN_ROW_RESULT,
} from "./automation-run-list-classes";
import { AutomationRunRowsSkeleton } from "./automation-run-list-skeleton";
import { AutomationDetailSection } from "./automation-detail-section";

const RUN_ICONS = {
  agent: Bot,
  session: MessageSquare,
  loop: Repeat2,
  task: Archive,
  manual: Play,
  skip: SkipForward,
  clock: Clock,
} as const satisfies Record<AutomationRunIcon, LucideIcon>;

function runLinkProps(link: NonNullable<AutomationRunView["link"]>) {
  switch (link.kind) {
    case "loop-run":
      return {
        to: "/loop-runs/$runId",
        params: { runId: link.id },
        search: link.workspaceId ? { workspace: link.workspaceId } : {},
      } as const;
    case "session":
      return { to: "/session/$id", params: { id: link.id } } as const;
  }
}

interface RunDrawerActionsProps extends Omit<ComponentProps<"div">, "children"> {
  view: AutomationRunView;
  onSetUpRetries?: () => void;
}

/**
 * The drawer's next step: open what the run produced (only when the daemon
 * recorded it) and, for a failure with no retries, the fix.
 */
function RunDrawerActions({ view, onSetUpRetries, className, ...props }: RunDrawerActionsProps) {
  const retries = view.offerRetries && onSetUpRetries;
  if (!view.link && !retries) return null;
  return (
    <div className={cn("mt-2.5 flex flex-wrap items-center gap-2", className)} {...props}>
      {view.link ? (
        <Button
          data-testid={`automation-run-open-${view.id}`}
          nativeButton={false}
          render={<Link {...runLinkProps(view.link)} />}
          size="xs"
          variant="neutral"
        >
          <ArrowRight />
          {view.link.label}
        </Button>
      ) : null}
      {retries ? (
        <Button
          data-testid={`automation-run-retries-${view.id}`}
          onClick={onSetUpRetries}
          size="xs"
          type="button"
          variant="neutral"
        >
          <RotateCcw />
          Set up retries
        </Button>
      ) : null}
    </div>
  );
}

interface RunRowProps extends Omit<ComponentProps<"li">, "children"> {
  view: AutomationRunView;
  open: boolean;
  onOpenToggle: () => void;
  onSetUpRetries?: () => void;
}

function RunRow({ view, open, onOpenToggle, onSetUpRetries, className, ...props }: RunRowProps) {
  const MetaIcon = RUN_ICONS[view.icon];
  const drawerId = useId();
  return (
    <li className={cn("border-t border-line-soft first:border-t-0", className)} {...props}>
      <button
        aria-controls={drawerId}
        aria-expanded={open}
        className={cn(
          RUN_ROW_GRID,
          "text-left transition-colors duration-base ease-out",
          "hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none",
          open && "bg-selected"
        )}
        data-testid={`automation-run-${view.id}`}
        onClick={onOpenToggle}
        type="button"
      >
        <span
          className="inline-flex min-w-0 items-center gap-1.5 text-small-body text-fg-2"
          data-state={view.glyph}
        >
          <StateGlyph state={view.glyph} />
          <span className="truncate">{view.statusLabel}</span>
        </span>
        <span
          className={cn(
            RUN_ROW_RESULT,
            "flex items-center gap-1.5 text-small-body text-muted-foreground"
          )}
        >
          {view.project ? (
            <WorkspaceBadge
              className="max-w-[40%] shrink"
              data-testid={`automation-run-project-${view.id}`}
              identity={view.project}
            />
          ) : null}
          <MetaIcon aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
          <span className="min-w-0 truncate" data-tone="neutral">
            {view.meta.text}
          </span>
          {view.meta.monoId ? (
            <span className="max-w-1/2 truncate font-mono text-mono-id text-subtle">
              {view.meta.monoId}
            </span>
          ) : null}
        </span>
        <span className="text-right text-meta tabular-nums text-subtle">{view.duration}</span>
        <span className="text-right text-meta tabular-nums text-muted-foreground">
          {view.at ? <Time iso={view.at} /> : "—"}
        </span>
        <ChevronRight
          aria-hidden="true"
          className={cn(
            RUN_ROW_CHEVRON,
            "text-subtle transition-transform duration-base ease-out motion-reduce:transition-none",
            open && "rotate-90 text-fg"
          )}
        />
      </button>
      <div
        className="space-y-1 bg-sunken px-4 pt-2.5 pb-3.5 wrap-anywhere"
        data-testid={`automation-run-drawer-${view.id}`}
        hidden={!open}
        id={drawerId}
      >
        {view.meta.monoId ? (
          <p className="select-text font-mono text-mono-id text-muted-foreground">
            {view.meta.monoId}
          </p>
        ) : null}
        {view.drawerLines.map(line => (
          <p
            className={cn(
              "text-small-body leading-relaxed",
              line.tone === "destructive" ? "text-destructive" : "text-muted-foreground"
            )}
            data-tone={line.tone}
            key={line.id}
          >
            {line.text}
          </p>
        ))}
        <RunDrawerActions onSetUpRetries={onSetUpRetries} view={view} />
      </div>
    </li>
  );
}

interface AutomationRunListProps {
  entity: AutomationEntity;
  runs: readonly AutomationRun[];
  error: Error | null;
  isLoading: boolean;
  /** Schedules that are on name their next run in the empty state. */
  nextRunAt?: string;
  onRetry: () => void;
  /** Offered in a failed run's drawer when retries are off and the automation is editable. */
  onSetUpRetries?: () => void;
  /** Under All projects: each run names the project it is attributed to. */
  runProject?: (run: AutomationRun) => WorkspaceBadgeIdentity;
}

/** The collapsed section's gist; nothing while the list is loading or failed. */
function runListGist(settled: boolean, count: number): string | undefined {
  if (!settled) return undefined;
  return count === 0 ? "no runs yet" : "last 10 recorded";
}

function RunListEmpty({ nextRunAt }: { nextRunAt?: string }) {
  return (
    <Empty
      className="px-4 py-7"
      data-testid="automation-run-list-empty"
      description={
        nextRunAt ? (
          <>
            Next run <Time iso={nextRunAt} />
          </>
        ) : undefined
      }
      fill={false}
      icon={History}
      title="No runs yet"
    />
  );
}

function RunListError({ error, onRetry }: { error: Error; onRetry: () => void }) {
  return (
    <Empty
      action={
        <Button onClick={onRetry} size="sm" type="button" variant="neutral">
          Try again
        </Button>
      }
      className="px-4 py-7"
      data-testid="automation-run-list-error"
      description={error.message || "Failed to load automation runs."}
      fill={false}
      icon={AlertCircle}
      title="Unable to load runs"
    />
  );
}

/** Single-open accordion: opening a run closes the one before it. */
function RunListRows({
  views,
  onSetUpRetries,
}: {
  views: AutomationRunView[];
  onSetUpRetries?: () => void;
}) {
  const [openRunId, setOpenRunId] = useState<string | null>(null);
  return (
    <ul data-testid="automation-run-list-rows">
      {views.map(view => (
        <RunRow
          key={view.id}
          onOpenToggle={() => setOpenRunId(previous => (previous === view.id ? null : view.id))}
          onSetUpRetries={onSetUpRetries}
          open={openRunId === view.id}
          view={view}
        />
      ))}
    </ul>
  );
}

function RunListBody({
  entity,
  runs,
  error,
  isLoading,
  nextRunAt,
  onRetry,
  onSetUpRetries,
  runProject,
}: AutomationRunListProps) {
  if (isLoading) {
    return (
      <SkeletonRegion data-testid="automation-run-list-loading" label="Loading runs">
        <AutomationRunRowsSkeleton />
      </SkeletonRegion>
    );
  }
  if (error) return <RunListError error={error} onRetry={onRetry} />;
  if (runs.length === 0) return <RunListEmpty nextRunAt={nextRunAt} />;
  return (
    <RunListRows
      onSetUpRetries={onSetUpRetries}
      views={runs.map(run => buildAutomationRunView(run, entity, runProject))}
    />
  );
}

/**
 * Runs — the last activations the daemon kept, newest first, as a single-open
 * accordion so one run can be read without losing the list. One list for
 * every kind; the glyph carries the tone and the word stays quiet.
 */
export function AutomationRunList(props: AutomationRunListProps) {
  const settled = !props.isLoading && !props.error;
  return (
    <AutomationDetailSection
      count={settled ? props.runs.length : undefined}
      data-testid="automation-run-list"
      gist={runListGist(settled, props.runs.length)}
      icon={History}
      label="Runs"
    >
      <div className={PANEL_SHELL}>
        <RunListBody {...props} />
      </div>
    </AutomationDetailSection>
  );
}
