import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/skill";
import { useLocale } from "@compozy/i18n/react";
import { exposureSentence } from "../lib/skill-exposure-view";
import { Button, cn, MonoId, StatusDot } from "@compozy/ui";

import type { SkillExposeModel } from "../hooks/use-skill-expose";
import type { SkillExposeResultView, SkillExposureView } from "../lib/skill-exposure-view";
import type { SkillExposeTarget } from "../types";
import { SkillExposeTargetPicker } from "./skill-expose-target-picker";

interface SkillExposePanelProps {
  exposures: readonly SkillExposureView[];
  targets: readonly SkillExposeTarget[];
  targetsLoading?: boolean;
  targetsError?: string | null;
  onRetryTargets?: () => void;
  model: SkillExposeModel;
  /** Label for each target, so a pending row reads like the row it becomes. */
  labelForTarget: (slug: string) => string;
}

const TEST_ID = "skill-expose-panel";

/**
 * Which other tools can see this skill, and whether each link still works.
 *
 * Statuses come from the daemon's reconcile against the filesystem, so a link
 * we created and can repair reads differently from a file someone else put at
 * the same path — and the second one gets no action at all.
 */
export function SkillExposePanel({
  exposures,
  targets,
  targetsLoading = false,
  targetsError = null,
  onRetryTargets,
  model,
  labelForTarget,
}: SkillExposePanelProps) {
  const locale = useLocale();

  const pendingTargets = new Set(model.pendingTargets);
  const listed = new Set(exposures.map(exposure => exposure.target));
  const pending = model.pendingTargets.filter(target => !listed.has(target));

  return (
    <div
      className="flex min-w-0 flex-col gap-2.5 px-3.5 py-1.5 wrap-anywhere"
      data-testid={TEST_ID}
    >
      {model.failure !== null ? (
        <div
          className="flex flex-col gap-1.5 rounded-md border bg-destructive-tint px-3 py-2"
          data-testid={`${TEST_ID}-failure`}
          role="alert"
        >
          <p className="text-small-body text-destructive">
            <b className="font-medium">{m.skill_couldn_rsquo_t_update_exposures({}, { locale })}</b>{" "}
            {model.failure}
            {model.rolledBack
              ? m.skill_the_target_that_had_finished_was_undone({}, { locale })
              : ""}
          </p>
          <div>
            <Button onClick={model.dismiss} size="sm" type="button" variant="ghost">
              {m.skill_dismiss({}, { locale })}
            </Button>
          </div>
        </div>
      ) : null}

      {exposures.length === 0 && pending.length === 0 ? null : (
        <div className="flex flex-col" data-testid={`${TEST_ID}-list`}>
          {exposures.map(exposure => (
            <ExposureRow
              busy={model.isPending}
              exposure={exposure}
              key={exposure.target}
              label={labelForTarget(exposure.target)}
              onExposeAgain={() => model.expose([exposure.target])}
              onUnexpose={() => model.unexpose([exposure.target])}
              pending={pendingTargets.has(exposure.target)}
              pendingAction={model.pendingAction}
            />
          ))}
          {pending.map(target => (
            <PendingRow key={target} label={labelForTarget(target)} action={model.pendingAction} />
          ))}
        </div>
      )}

      {model.results.length > 0 && model.failure !== null ? (
        <ResultLedger results={model.results} labelForTarget={labelForTarget} />
      ) : null}

      <div>
        <SkillExposeTargetPicker
          disabled={model.isPending}
          error={targetsError}
          loading={targetsLoading}
          onExpose={model.expose}
          onRetry={onRetryTargets}
          targets={targets}
        />
      </div>
    </div>
  );
}

type PendingAction = "expose" | "unexpose" | null;

function pendingStatusWord(action: PendingAction, locale = getLocale()): string {
  return action === "unexpose"
    ? m.skill_removing({}, { locale })
    : m.skill_exposing({}, { locale });
}

/** The status word a row shows: the in-flight verb while pending, otherwise the daemon's sentence. */
function exposureStatusText(
  exposure: SkillExposureView,
  pending: boolean,
  pendingAction: PendingAction,
  locale = getLocale()
): string {
  return pending
    ? pendingStatusWord(pendingAction, locale)
    : exposureSentence(exposure.status, locale);
}

function exposureStatusClass(exposure: SkillExposureView, pending: boolean): string {
  return !pending && exposure.repairable ? "text-destructive" : "text-subtle";
}

/** A foreign entry is reported, never touched: no repair, no removal. */
function ExposureActions({
  exposure,
  testId,
  busy,
  onExposeAgain,
  onUnexpose,
}: {
  exposure: SkillExposureView;
  testId: string;
  busy: boolean;
  onExposeAgain: () => void;
  onUnexpose: () => void;
}) {
  const locale = useLocale();

  return (
    <span className="ms-auto flex max-w-full flex-wrap items-center justify-end gap-1">
      {exposure.repairable ? (
        <Button
          data-testid={`${testId}-expose-again`}
          disabled={busy}
          onClick={onExposeAgain}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.skill_expose_again({}, { locale })}
        </Button>
      ) : null}
      {exposure.removable ? (
        <Button
          data-testid={`${testId}-unexpose`}
          disabled={busy}
          onClick={onUnexpose}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.skill_unexpose({}, { locale })}
        </Button>
      ) : null}
    </span>
  );
}

function ExposureRow({
  exposure,
  label,
  pending,
  pendingAction,
  busy,
  onExposeAgain,
  onUnexpose,
}: {
  exposure: SkillExposureView;
  label: string;
  pending: boolean;
  pendingAction: PendingAction;
  busy: boolean;
  onExposeAgain: () => void;
  onUnexpose: () => void;
}) {
  const locale = useLocale();

  const testId = `${TEST_ID}-row-${exposure.target}`;
  const status = exposureStatusText(exposure, pending, pendingAction, locale);
  const untouchable = pending || exposure.status === "foreign_conflict";
  return (
    <div
      className="flex min-w-0 flex-wrap items-start gap-2 border-b border-line-soft py-2 last:border-b-0"
      data-status={exposure.status}
      data-testid={testId}
    >
      <StatusDot
        className="mt-1 shrink-0"
        label={status}
        tone={pending ? "faint" : exposure.tone}
        variant={untouchable ? "ring" : "solid"}
      />
      <div className="flex min-w-0 grow basis-40 flex-col gap-0.5">
        <span className="flex min-w-0 flex-wrap items-baseline gap-1.5">
          <b className="text-body font-medium text-fg">{label}</b>
          <span
            className={cn("text-form-hint", exposureStatusClass(exposure, pending))}
            data-testid={`${testId}-status`}
          >
            {status}
          </span>
        </span>
        <span
          className={cn(
            "font-mono text-mono-id wrap-anywhere text-muted-foreground",
            exposure.stale ? "line-through" : null
          )}
          title={exposure.path}
        >
          {exposure.path}
        </span>
      </div>
      {untouchable ? null : (
        <ExposureActions
          busy={busy}
          exposure={exposure}
          onExposeAgain={onExposeAgain}
          onUnexpose={onUnexpose}
          testId={testId}
        />
      )}
    </div>
  );
}

/** A target being written has no reconciled state yet, so it claims no status word. */
function PendingRow({ label, action }: { label: string; action: PendingAction }) {
  const locale = useLocale();

  const status = pendingStatusWord(action, locale);
  return (
    <div
      className="flex min-w-0 flex-wrap items-center gap-2 border-b border-line-soft py-2 last:border-b-0"
      data-testid={`${TEST_ID}-pending-${label}`}
    >
      <StatusDot label={status} tone="faint" variant="ring" />
      <b className="text-body font-medium text-subtle">{label}</b>
      <span className="text-form-hint text-subtle">{status}</span>
    </div>
  );
}

function ResultLedger({
  results,
  labelForTarget,
}: {
  results: readonly SkillExposeResultView[];
  labelForTarget: (slug: string) => string;
}) {
  return (
    <div className="flex flex-col gap-1" data-testid={`${TEST_ID}-results`}>
      {results.map(result => (
        <div
          className="flex min-w-0 flex-wrap items-baseline gap-1.5 text-form-hint"
          data-ok={result.ok}
          data-rolled-back={result.rolledBack}
          data-testid={`${TEST_ID}-result-${result.target}`}
          key={result.target}
        >
          <span className="text-fg">{labelForTarget(result.target)}</span>
          <span className={result.ok ? "text-subtle" : "text-destructive"}>{result.sentence}</span>
          {result.code !== null ? (
            <MonoId className="text-faint" preserveCase value={result.code} />
          ) : null}
        </div>
      ))}
    </div>
  );
}
