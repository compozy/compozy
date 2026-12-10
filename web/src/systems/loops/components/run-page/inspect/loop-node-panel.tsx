import type { ReactNode } from "react";
import { ArrowUpRight, CircleSlash } from "@compozy/ui/icons";

import { Panel, Pill, PropertyRow, Time } from "@compozy/ui";
import { Link } from "@tanstack/react-router";

import type { LoopNodeLink, LoopNodePanelModel } from "../../../lib/loop-node-panel-view";
import type { LoopExecutionTarget } from "../executions/loop-execution-sheet";
import { LoopNodeStateChip } from "../loop-node-state-chip";
import { LoopRunChildRuns } from "../loop-run-child-runs";
import { useWindowBindingSearch } from "@/systems/workspace";

interface LoopNodePanelProps {
  panel: LoopNodePanelModel;
  /** Node verbs the daemon authorises for this state. Absent, never disabled. */
  actions?: ReactNode;
  /** Opens the S5 execution detail sheet for this step (defaulting to latest_execution_id). */
  onOpenExecution?: (target: LoopExecutionTarget) => void;
}

/**
 * One node, opened from the graph or the roster.
 *
 * Everything here is what the operator came for and could not get from a status
 * word: how many attempts it took, what class of failure they were, when the
 * next one lands, who cancelled it and why — and the two links that let them
 * leave for the session or the execution record without losing their place.
 *
 * Links stay valid after the run ends. Where retention has removed the target,
 * the row degrades to a sentence rather than a link that 404s on click.
 */
const LINK_CLASS =
  "inline-flex items-center gap-1 text-form-label text-subtle hover:text-fg-strong";

function LoopNodeLinkRow({
  link,
  panel,
  onOpenExecution,
}: {
  link: LoopNodeLink;
  panel: LoopNodePanelModel;
  onOpenExecution?: (target: LoopExecutionTarget) => void;
}) {
  const bindingSearch = useWindowBindingSearch();
  const label = (
    <>
      {link.label}
      <ArrowUpRight aria-hidden="true" className="size-3" />
    </>
  );
  const testId = `loop-node-panel-link-${link.kind}`;
  // Each destination is its own typed route or overlay: sessions and child runs
  // navigate, while execution attempts open the in-page S5 detail sheet.
  if (link.kind === "session") {
    return (
      <Link className={LINK_CLASS} data-testid={testId} params={{ id: link.id }} to="/session/$id">
        {label}
      </Link>
    );
  }
  if (link.kind === "child-run") {
    return (
      <Link
        className={LINK_CLASS}
        data-testid={testId}
        params={{ runId: link.id }}
        search={bindingSearch}
        to="/loop-runs/$runId"
      >
        {label}
      </Link>
    );
  }
  return (
    <button
      className={LINK_CLASS}
      data-testid={testId}
      onClick={() =>
        onOpenExecution?.({
          nodeId: panel.nodeId,
          itemIndex: panel.itemIndex,
          generation: panel.generation,
          executionId: link.id,
        })
      }
      type="button"
    >
      {label}
    </button>
  );
}

export function LoopNodePanel({ panel, actions, onOpenExecution }: LoopNodePanelProps) {
  // The panel is where one step is read in full, so the child it started is
  // shown open here rather than behind the disclosure the step list keeps shut.
  const childRuns = panel.links.flatMap(link =>
    link.kind === "child-run" ? [{ key: link.id, runId: link.id, slotLabel: null }] : []
  );
  return (
    <Panel data-node-id={panel.nodeId} data-testid="loop-node-panel" title={panel.nodeId}>
      <div className="flex flex-col gap-3 px-4 py-3.5">
        <div className="flex flex-wrap items-center gap-2">
          <LoopNodeStateChip chip={panel.chip} />
          <span className="font-mono text-mono-id text-faint">
            round {panel.generation} · {panel.kindLabel}
          </span>
          {panel.attemptLabel ? (
            <span
              className="font-mono text-mono-id text-subtle"
              data-testid="loop-node-panel-attempt"
            >
              {panel.attemptLabel}
            </span>
          ) : null}
        </div>

        <LoopRunChildRuns childRuns={childRuns} defaultOpen />

        {panel.neverMaterialized ? (
          <p className="text-small-body text-muted-foreground" data-testid="loop-node-panel-never">
            This step hasn&apos;t started yet, so there&apos;s nothing to open.
          </p>
        ) : null}

        {panel.cancellation ? (
          <div className="flex flex-col gap-1" data-testid="loop-node-panel-cancellation">
            <span className="text-small-body text-fg-strong">{panel.cancellation.label}</span>
            {panel.cancellation.actorLabel ? (
              <span className="text-form-hint text-subtle">by {panel.cancellation.actorLabel}</span>
            ) : null}
            {panel.cancellation.cause ? (
              <span className="text-form-hint text-subtle">{panel.cancellation.cause}</span>
            ) : null}
          </div>
        ) : null}

        {panel.nextRetryAt ? (
          <PropertyRow label="Next retry" mono>
            <Time iso={panel.nextRetryAt} />
          </PropertyRow>
        ) : null}
        {panel.startedAt ? (
          <PropertyRow label="Started" mono>
            <Time iso={panel.startedAt} />
          </PropertyRow>
        ) : null}
        {panel.endedAt ? (
          <PropertyRow label="Ended" mono>
            <Time iso={panel.endedAt} />
          </PropertyRow>
        ) : null}

        {/* Every recorded attempt, including the only one: "it succeeded first
            try, at 18:43" is an answer, and hiding it makes a single-attempt node
            look like one with no history at all. */}
        {panel.attempts.length > 0 ? (
          <div data-testid="loop-node-panel-attempts">
            <ul className="flex flex-col divide-y divide-line-soft">
              {panel.attempts.map(attempt => {
                const isLatestAttempt = attempt.attempt === panel.attempts[0]?.attempt;
                const content = (
                  <>
                    <span className="font-mono text-mono-id text-subtle">
                      Attempt {attempt.attempt}
                    </span>
                    <LoopNodeStateChip chip={attempt.chip} />
                    {attempt.failureLabel ? (
                      <span className="text-form-hint text-muted-foreground">
                        {attempt.failureLabel}
                      </span>
                    ) : null}
                    {attempt.endedAt ? (
                      <span className="ml-auto text-form-hint text-faint">
                        <Time iso={attempt.endedAt} />
                      </span>
                    ) : null}
                  </>
                );
                return (
                  <li key={attempt.key}>
                    {onOpenExecution && panel.latestExecutionId ? (
                      <button
                        className="flex w-full items-center gap-2 rounded-sm py-1.5 text-left hover:bg-hover"
                        data-testid={`loop-node-panel-attempt-${attempt.attempt}`}
                        onClick={() =>
                          onOpenExecution({
                            nodeId: panel.nodeId,
                            itemIndex: panel.itemIndex,
                            generation: panel.generation,
                            executionId: isLatestAttempt
                              ? (panel.latestExecutionId ?? undefined)
                              : undefined,
                            attempt: attempt.attempt,
                          })
                        }
                        type="button"
                      >
                        {content}
                      </button>
                    ) : (
                      <div className="flex items-center gap-2 py-1.5">{content}</div>
                    )}
                  </li>
                );
              })}
            </ul>
          </div>
        ) : null}

        {panel.links.length > 0 || panel.degradedLinks.length > 0 || actions ? (
          <div className="flex flex-wrap items-center gap-3 border-t border-line-soft pt-3">
            {panel.links.map(link => (
              <LoopNodeLinkRow
                key={link.kind}
                link={link}
                onOpenExecution={onOpenExecution}
                panel={panel}
              />
            ))}
            {panel.degradedLinks.map(degraded => (
              <Pill
                data-testid={`loop-node-panel-degraded-${degraded.kind}`}
                key={degraded.kind}
                tone="neutral"
              >
                <CircleSlash aria-hidden="true" className="size-3" />
                {degraded.note}
              </Pill>
            ))}
            {actions ? <span className="ml-auto">{actions}</span> : null}
          </div>
        ) : null}
      </div>
    </Panel>
  );
}
