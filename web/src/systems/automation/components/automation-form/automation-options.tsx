import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";
import type { ReactNode, Ref } from "react";

import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Input,
  NativeSelect,
  NativeSelectOption,
  PillGroup,
  Switch,
  cn,
} from "@compozy/ui";

import type { AutomationFormModel } from "../../hooks/use-automation-form";
import { retryDraftForStrategy } from "../../lib/automation-drafts";
import type { AutomationFormDraft } from "../../lib/automation-form-draft";
import type { AutomationCatchUpPolicy } from "../../types";

const LOOP_DEFAULT = "loop-default";
type MissedChoice = AutomationCatchUpPolicy | typeof LOOP_DEFAULT;

interface AutomationOptionsProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  ref?: Ref<HTMLDivElement>;
}

/**
 * The Options fold: retries, run limit, failure limit and missed runs
 * (schedules only) and turn-on, closed by default behind a mono summary of the current values.
 */
export function AutomationOptions({
  draft,
  form,
  open,
  onOpenChange,
  ref,
}: AutomationOptionsProps) {
  const locale = useLocale();

  const retry = form.retry;
  const recurring = draft.start === "schedule" && draft.schedule.mode !== "at";

  return (
    <Collapsible
      className="mt-7 border-t border-line pt-3"
      data-testid="automation-form-options"
      onOpenChange={onOpenChange}
      open={open}
      ref={ref}
    >
      <CollapsibleTrigger
        className="flex w-full items-center gap-2 py-2 text-start outline-none focus-visible:shadow-focus-ring"
        data-testid="automation-options-toggle"
        type="button"
      >
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "size-4 shrink-0 text-muted-foreground app-motion-safe:transition-transform",
            open && "rotate-90"
          )}
        />
        <span className="text-small-body font-semibold text-fg-strong">
          {m.automation_options({}, { locale })}
        </span>
        <span
          className="ms-auto min-w-0 text-end wrap-anywhere font-mono text-form-hint text-subtle"
          data-testid="automation-options-summary"
        >
          {form.optionsSummary}
        </span>
      </CollapsibleTrigger>
      <CollapsibleContent className="flex flex-col divide-y divide-line-soft pt-1">
        <OptionRow
          description={
            retry.strategy === "backoff"
              ? m.automation_up_to_max_retries_times_first_after_base(
                  { max_retries: retry.max_retries, base_delay: retry.base_delay },
                  { locale }
                )
              : m.automation_try_again_waiting_longer_each_time({}, { locale })
          }
          label={m.automation_retry_if_it_fails({}, { locale })}
        >
          <PillGroup
            aria-label={m.automation_retry_if_it_fails({}, { locale })}
            items={[
              {
                value: "none",
                label: m.automation_no({}, { locale }),
                testId: "automation-retry-none",
              },
              {
                value: "backoff",
                label: m.automation_up_to_max_retries_times(
                  { max_retries: retryDraftForStrategy("backoff", retry).max_retries },
                  { locale }
                ),
                testId: "automation-retry-backoff",
              },
            ]}
            onChange={next => form.onRetryChange(retryDraftForStrategy(next, retry))}
            size="sm"
            value={retry.strategy}
          />
        </OptionRow>
        {retry.strategy === "backoff" ? (
          <>
            <OptionRow
              label={m.automation_times({}, { locale })}
              description={m.automation_how_many_retries_before_it_gives_up({}, { locale })}
            >
              <Input
                aria-label={m.automation_max_retries({}, { locale })}
                className="w-20 font-mono"
                data-testid="automation-retry-max"
                min={1}
                onChange={event =>
                  form.onRetryChange({ ...retry, max_retries: Number(event.target.value || "0") })
                }
                type="number"
                value={retry.max_retries}
              />
            </OptionRow>
            <OptionRow
              label={m.automation_first_wait({}, { locale })}
              description={m.automation_how_long_before_the_first_retry({}, { locale })}
            >
              <Input
                aria-label={m.automation_base_delay({}, { locale })}
                className="w-20 font-mono"
                data-testid="automation-retry-delay"
                onChange={event => form.onRetryChange({ ...retry, base_delay: event.target.value })}
                placeholder="2s"
                value={retry.base_delay}
              />
            </OptionRow>
          </>
        ) : null}
        <OptionRow
          label={m.automation_run_limit({}, { locale })}
          description={m.automation_stops_a_runaway_automation({}, { locale })}
        >
          <Input
            aria-label={m.automation_max_runs({}, { locale })}
            className="w-20 font-mono"
            data-testid="automation-fire-limit-max"
            min={1}
            onChange={event =>
              form.onFireLimitChange({
                ...fireLimit(draft),
                max: Number(event.target.value || "1"),
              })
            }
            type="number"
            value={fireLimit(draft).max}
          />
          <span className="font-mono text-form-hint text-subtle">
            {m.automation_per({}, { locale })}
          </span>
          <Input
            aria-label={m.automation_window({}, { locale })}
            className="w-20 font-mono"
            data-testid="automation-fire-limit-window"
            onChange={event =>
              form.onFireLimitChange({ ...fireLimit(draft), window: event.target.value })
            }
            placeholder="1h"
            value={fireLimit(draft).window}
          />
        </OptionRow>
        {recurring ? <FailureLimitRow draft={draft} form={form} /> : null}
        {recurring ? <MissedRunsRow draft={draft} form={form} /> : null}
        <OptionRow
          label={m.automation_turn_on_after_saving({}, { locale })}
          description={m.automation_off_keeps_it_saved_without_running({}, { locale })}
        >
          <Switch
            aria-label={m.automation_turn_on_after_saving({}, { locale })}
            checked={draft.enabled ?? true}
            data-testid="automation-enabled-toggle"
            onCheckedChange={form.onEnabledChange}
          />
        </OptionRow>
      </CollapsibleContent>
    </Collapsible>
  );
}

function fireLimit(draft: AutomationFormDraft) {
  return draft.fire_limit ?? { max: 12, window: "1h" };
}

function FailureLimitRow({
  draft,
  form,
}: {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}) {
  const locale = useLocale();

  return (
    <OptionRow
      description={m.automation_failure_limit_description({}, { locale })}
      label={m.automation_failure_limit({}, { locale })}
    >
      <Input
        aria-label={m.automation_failed_runs_in_a_row({}, { locale })}
        className="w-20 font-mono"
        data-testid="automation-failure-limit"
        inputMode="numeric"
        max={1000}
        min={0}
        onChange={event => {
          const failedRuns = Math.trunc(Number(event.target.value));
          form.onFailureLimitChange(failedRuns > 0 ? failedRuns : 0);
        }}
        step={1}
        type="number"
        value={draft.failure_limit ?? 0}
      />
    </OptionRow>
  );
}

function MissedRunsRow({ draft, form }: { draft: AutomationFormDraft; form: AutomationFormModel }) {
  const locale = useLocale();

  const policy = draft.schedule.catch_up_policy;
  const loopTarget = form.does === "loop";
  const value: MissedChoice = policy ?? (loopTarget ? LOOP_DEFAULT : "skip_missed");
  const skipping = value === "skip_missed";

  return (
    <OptionRow
      description={m.automation_what_to_do_with_runs_it_missed({}, { locale })}
      label={m.automation_if_compozyos_was_off_at_the_start_time({}, { locale })}
    >
      <NativeSelect
        aria-label={m.automation_missed_runs({}, { locale })}
        className="max-w-full min-w-52"
        data-testid="automation-missed-runs"
        onChange={event => {
          const next = event.target.value as MissedChoice;
          form.onCatchUpPolicyChange(next === LOOP_DEFAULT ? undefined : next);
        }}
        value={value}
      >
        {loopTarget ? (
          <NativeSelectOption value={LOOP_DEFAULT}>
            {m.automation_use_the_loops_default({}, { locale })}
          </NativeSelectOption>
        ) : null}
        <NativeSelectOption value="skip_missed">
          {m.automation_skip_them({}, { locale })}
        </NativeSelectOption>
        <NativeSelectOption value="coalesce">
          {m.automation_run_once_to_catch_up({}, { locale })}
        </NativeSelectOption>
        <NativeSelectOption value="replay">
          {m.automation_run_every_missed_time({}, { locale })}
        </NativeSelectOption>
        {policy === "run_once_on_catchup" ? (
          <NativeSelectOption value="run_once_on_catchup">
            {m.automation_run_once_then_continue({}, { locale })}
          </NativeSelectOption>
        ) : null}
      </NativeSelect>
      {skipping ? (
        <>
          <span className="font-mono text-form-hint text-subtle">
            {m.automation_wait_up_to({}, { locale })}
          </span>
          <Input
            aria-label={m.automation_late_start_limit_seconds({}, { locale })}
            className="w-16 font-mono"
            data-testid="automation-misfire-grace"
            inputMode="numeric"
            min={0}
            onChange={event => {
              // Kept as typed; the request keeps it only as a positive whole number.
              const raw = event.target.value;
              const seconds = Number(raw);
              form.onMisfireGraceChange(raw === "" || Number.isNaN(seconds) ? undefined : seconds);
            }}
            placeholder="0"
            step={1}
            type="number"
            value={draft.schedule.misfire_grace_seconds ?? ""}
          />
          <span className="font-mono text-form-hint text-subtle">s</span>
        </>
      ) : null}
    </OptionRow>
  );
}

function OptionRow({
  label,
  description,
  children,
}: {
  label: string;
  description?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-3">
      <div className="min-w-0">
        <div className="text-small-body font-medium text-fg">{label}</div>
        {description ? (
          <div className="text-form-hint text-muted-foreground">{description}</div>
        ) : null}
      </div>
      <div className="flex max-w-full shrink-0 items-center gap-2">{children}</div>
    </div>
  );
}
