import type { ComponentProps } from "react";

import { cn } from "@compozy/ui";

import { withOccurrenceKeys } from "@/lib/occurrence-keys";

import type { LoopFanOutBand } from "../../lib/loop-run-fanout-band";
import type { LoopStepRow } from "../../lib/loop-run-progress";
import { humanizeLoopNodeId } from "../../lib/loop-node-labels";
import { LOOP_PROGRESS_SEGMENT_CLASS } from "./loop-progress-segment-class";
import { LoopNodeStateChip } from "./loop-node-state-chip";
import { LoopRunChildRuns } from "./loop-run-child-runs";
import { STEP_ROW_CLASS } from "./loop-run-page-classes";

interface LoopRunStepRowProps extends Omit<ComponentProps<"li">, "children"> {
  step: LoopStepRow;
}

/**
 * One step of the round — and, when the step fanned out, its whole width.
 *
 * A fan-out is one row, never a set of siblings. But collapsing it to "2/3"
 * would hide which worker is holding things up, so the band draws a lane per
 * worker in the same segment vocabulary the bar above uses, and names them while
 * there are few enough to read. Past that it keeps the lanes and says the rest
 * in a sentence: width and fate stay visible at any scale.
 */
interface LoopStepFanOutBandProps extends Omit<ComponentProps<"div">, "children"> {
  band: LoopFanOutBand;
}

function LoopStepFanOutBand({ band, className, ...props }: LoopStepFanOutBandProps) {
  return (
    <div
      className={cn("mt-1.5 min-w-0 basis-full border-s border-line-soft ps-2.5", className)}
      data-testid="loop-run-step-fanout"
      {...props}
    >
      <div
        aria-label={band.summary}
        className="flex h-1 gap-0.5"
        data-testid="loop-run-step-fanout-lanes"
        role="img"
      >
        {withOccurrenceKeys(band.segments, segment => segment).map(({ item: segment, key }) => (
          <span
            className={`flex-1 rounded-pill ${LOOP_PROGRESS_SEGMENT_CLASS[segment]}`}
            data-state={segment}
            key={key}
          />
        ))}
      </div>
      {band.wide ? (
        <p className="mt-1.5 text-form-hint text-subtle" data-testid="loop-run-step-fanout-summary">
          {band.summary}
        </p>
      ) : (
        <ul className="mt-1.5 flex flex-col gap-1">
          {band.branches.map(branch => (
            <li
              className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-form-hint"
              data-branch={branch.label}
              key={branch.key}
            >
              <span className="min-w-0 flex-[1_1_5rem] wrap-anywhere text-subtle">
                {humanizeLoopNodeId(branch.label)}
              </span>
              {branch.attemptLabel ? (
                <span className="shrink-0 font-mono text-mono-id text-faint">
                  {branch.attemptLabel}
                </span>
              ) : null}
              <span className="ms-auto max-w-full">
                <LoopNodeStateChip
                  chip={branch.chip}
                  className="max-w-full whitespace-normal wrap-anywhere"
                />
              </span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

export function LoopRunStepRow({ step, className, ...props }: LoopRunStepRowProps) {
  return (
    <li
      className={cn(STEP_ROW_CLASS, "flex-wrap gap-y-0.5", className)}
      data-node-class={step.nodeClass ?? undefined}
      data-node-id={step.nodeId}
      data-quiet={step.quiet ? "true" : undefined}
      data-testid={`loop-run-step-${step.nodeId}`}
      {...props}
    >
      <div className="flex min-w-0 flex-[1_1_6rem] flex-wrap items-center gap-x-2 gap-y-0.5">
        {/* The default register is read by people, not by `grep`: the
              authored id reaches the reader as words. `data-node-id` above and
              the test id keep the canonical spelling for everything that is not
              a reader (task_05 requirement 1, E2E-012). */}
        <span className="min-w-0 wrap-anywhere text-small-body font-medium text-fg-strong">
          {humanizeLoopNodeId(step.nodeId)}
        </span>
        {step.attemptLabel ? (
          // Attempts are metadata on the step. They never become steps.
          <span className="shrink-0 font-mono text-mono-id text-faint">{step.attemptLabel}</span>
        ) : null}
      </div>
      <span className="ms-auto max-w-full">
        {step.fanOut ? (
          <span
            className="inline-flex max-w-full items-center gap-1.5"
            data-testid={`loop-run-step-rollup-${step.nodeId}`}
          >
            <span className="font-mono text-mono-id text-subtle">{step.fanOut.countLabel}</span>
            <LoopNodeStateChip
              chip={step.chip}
              className="min-w-0 shrink whitespace-normal wrap-anywhere"
            />
          </span>
        ) : (
          <LoopNodeStateChip
            chip={step.chip}
            className="min-w-0 shrink whitespace-normal wrap-anywhere"
          />
        )}
      </span>
      {step.fanOut ? <LoopStepFanOutBand band={step.fanOut} /> : null}
      <LoopRunChildRuns childRuns={step.childRuns} className="min-w-0 basis-full" />
    </li>
  );
}
