import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * Paired Daily Budget card (`S5`):
 * - `<FieldHeader>` + `<HelpTip>` for rate-card, in-flight turn, and paired-cap notes
 * - Single canonical `@compozy/ui` `<Alert variant="warning">` for budget pause or unpriced hold
 * - Plain-language `409` uncertain history conflict alert (`ErrBudgetHistoryUncertain`)
 * - USD presets preserving Token limit (and vice versa), submitting the full `{ tokens, usd }` pair
 */
import { CircleAlert, Coins, RotateCcw, TriangleAlert } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Field,
  FieldHeader,
  FieldLabel,
  HelpTip,
  Input,
  cn,
  toast,
} from "@compozy/ui";

import {
  dailyBudgetPresets,
  buildPairedDailyBudgetPatch,
  dailyBudgetDraftFromInstance,
  formatDailyBudgetMeter,
  formatUsd,
  isBudgetHistoryUncertainError,
  sameDailyBudgetDraft,
  type DailyBudgetDraft,
} from "../../lib/agent-daily-budget";
import { agentScopeLabel } from "../../lib/agent-instance";
import type { AgentInstancePayload } from "../../types";
import { CheckInBudgetMeter } from "./check-in-budget-meter";
import { EditorCard } from "./rich-controls";

export interface CheckInBudgetCardProps {
  instance: AgentInstancePayload;
  readOnly: boolean;
  saving: boolean;
  onSave: (dailyBudget: { tokens?: number | null; usd?: number | null }) => Promise<unknown>;
  onResume?: () => void;
}

type DailyBudgetMeterView = ReturnType<typeof formatDailyBudgetMeter>;

function budgetHoldCopy(
  meter: DailyBudgetMeterView,
  locale: Locale = getLocale()
): { title: string; description: string } {
  if (meter.isBudgetRecovery) {
    return {
      title: m.agent_editors_paused_while_verifying_todays_usage({}, { locale }),
      description: m.agent_editors_todays_usage_ledger_could_not_be_verified_review({}, { locale }),
    };
  }
  if (meter.isPausedByBudget && meter.hasUnpricedUsage) {
    return {
      title: m.agent_editors_paused_on_daily_budget({}, { locale }),
      description: m.agent_editors_check_ins_paused_because_today_includes_unpriced_model(
        {},
        { locale }
      ),
    };
  }
  if (meter.isPausedByBudget) {
    return {
      title: m.agent_editors_paused_on_daily_budget({}, { locale }),
      description: m.agent_editors_check_ins_reached_todays_daily_limit_raise_the({}, { locale }),
    };
  }
  return {
    title: m.agent_editors_includes_unpriced_model_usage({}, { locale }),
    description: m.agent_editors_one_or_more_turns_today_used_unpriced_models({}, { locale }),
  };
}

function BudgetHoldAlert({
  meter,
  usdCap,
  disabled,
  onRaiseCap,
  onResume,
}: {
  meter: DailyBudgetMeterView;
  usdCap: number | null;
  disabled: boolean;
  onRaiseCap: () => void;
  onResume?: () => void;
}) {
  const locale = useLocale();

  const showHoldAlert = meter.isPausedByBudget || (meter.hasUnpricedUsage && meter.hasUsdCap);
  if (!showHoldAlert) return null;
  const copy = budgetHoldCopy(meter, locale);
  return (
    <Alert data-testid="budget-hold-alert" variant="warning">
      <TriangleAlert aria-hidden="true" className="size-4" />
      <AlertTitle>{copy.title}</AlertTitle>
      <AlertDescription>{copy.description}</AlertDescription>
      {meter.isPausedByBudget ? (
        <AlertActions>
          {usdCap !== null && usdCap < 10 ? (
            <Button
              disabled={disabled}
              onClick={onRaiseCap}
              size="xs"
              type="button"
              variant="secondary"
            >
              {m.agent_editors_raise_to_10_day({}, { locale })}
            </Button>
          ) : null}
          {onResume ? (
            <Button
              disabled={disabled}
              onClick={onResume}
              size="xs"
              type="button"
              variant="secondary"
            >
              {m.agent_editors_resume({}, { locale })}
            </Button>
          ) : null}
        </AlertActions>
      ) : null}
    </Alert>
  );
}

function BudgetPresetsSection({
  usdCap,
  disabled,
  onSelectUsd,
}: {
  usdCap: number | null;
  disabled: boolean;
  onSelectUsd: (usd: number | null) => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex flex-col gap-2.5 border-t border-line-soft pt-4">
      <FieldHeader>
        <FieldLabel>{m.agent_editors_spend_cap({}, { locale })}</FieldLabel>
        <HelpTip label={m.agent_editors_about_usd_presets({}, { locale })}>
          {m.agent_editors_switching_a_usd_preset_always_keeps_your_token({}, { locale })}
        </HelpTip>
      </FieldHeader>
      <div
        className="flex flex-wrap gap-2"
        role="group"
        aria-label={m.agent_editors_spend_cap_presets({}, { locale })}
      >
        {dailyBudgetPresets(locale).map(preset => {
          const active = usdCap === preset.value;
          return (
            <Button
              aria-pressed={active}
              className={cn(active && "bg-selected text-fg-strong shadow-inset-strong")}
              disabled={disabled}
              key={preset.value ?? "unlimited"}
              onClick={() => onSelectUsd(preset.value)}
              size="sm"
              type="button"
              variant="secondary"
            >
              {preset.label}
            </Button>
          );
        })}
      </div>
    </div>
  );
}

function formatSavedBudgetMessage(draft: DailyBudgetDraft, locale: Locale): string {
  const usdLabel =
    draft.usd === null
      ? m.agent_editors_no_usd_cap({}, { locale })
      : m.agent_editors_value_usd_day({ value: formatUsd(draft.usd, locale) }, { locale });
  const tokenLabel =
    draft.tokens === null
      ? m.agent_editors_no_token_limit({}, { locale })
      : m.agent_editors_value_tokens_day(
          {
            value: draft.tokens.toLocaleString(locale),
          },
          { locale }
        );
  return m.agent_editors_saved_daily_budget_usd_label_token_label(
    {
      usd_label: usdLabel,
      token_label: tokenLabel,
    },
    { locale }
  );
}

function budgetBaseKey(baseline: DailyBudgetDraft): string {
  return `${baseline.usd ?? ""}:${baseline.tokens ?? ""}`;
}

function budgetSaveFailure(
  error: unknown,
  locale: Locale = getLocale()
): { conflict: string | null; saveError: string | null } {
  const message = error instanceof Error ? error.message : "";
  if (isBudgetHistoryUncertainError(error)) {
    return {
      conflict:
        message ||
        m.agent_editors_earlier_usage_rows_from_today_were_unreadable_after({}, { locale }),
      saveError: null,
    };
  }
  return {
    conflict: null,
    saveError: message || m.agent_editors_couldnt_save_daily_budget({}, { locale }),
  };
}

function BudgetErrorAlerts({
  conflictMessage,
  saveError,
  onKeepUnlimited,
}: {
  conflictMessage: string | null;
  saveError: string | null;
  onKeepUnlimited: () => void;
}) {
  const locale = useLocale();

  return (
    <>
      {conflictMessage ? (
        <Alert data-testid="budget-conflict-alert" variant="destructive">
          <CircleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>
            {m.agent_editors_couldnt_enable_a_daily_cap_for_today({}, { locale })}
          </AlertTitle>
          <AlertDescription>{conflictMessage}</AlertDescription>
          <AlertActions>
            <Button onClick={onKeepUnlimited} size="xs" type="button" variant="secondary">
              {m.agent_editors_keep_unlimited_today({}, { locale })}
            </Button>
          </AlertActions>
        </Alert>
      ) : null}
      {saveError ? (
        <Alert data-testid="budget-save-error-alert" variant="destructive">
          <CircleAlert aria-hidden="true" className="size-4" />
          <AlertDescription>{saveError}</AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}

function parseTokenCapInput(raw: string): number | null {
  const cleaned = raw.replace(/[^0-9]/g, "");
  return cleaned === "" ? null : Number(cleaned);
}

function DailyBudgetFormBody({
  instance,
  readOnly,
  saving,
  onSave,
  onResume,
}: CheckInBudgetCardProps) {
  const locale = useLocale();

  const baseline = dailyBudgetDraftFromInstance(instance);
  const baseKey = budgetBaseKey(baseline);
  const [edits, setEdits] = useState<{ baseKey: string; draft: DailyBudgetDraft } | null>(null);
  const [failure, setFailure] = useState<{ conflict: string | null; saveError: string | null }>({
    conflict: null,
    saveError: null,
  });

  const draft = edits?.baseKey === baseKey ? edits.draft : baseline;
  const updateDraft = (updater: (prev: DailyBudgetDraft) => DailyBudgetDraft) =>
    setEdits(current => ({
      baseKey,
      draft: updater(current?.baseKey === baseKey ? current.draft : baseline),
    }));

  const meter = formatDailyBudgetMeter(instance, locale);
  const disabled = readOnly || saving;
  const dirty = !sameDailyBudgetDraft(draft, baseline);
  const hasAnyCap = draft.usd !== null || draft.tokens !== null;
  const tokenValue = draft.tokens === null ? "" : String(draft.tokens);

  const commit = async (nextDraft: DailyBudgetDraft, successMessage: string) => {
    setFailure({ conflict: null, saveError: null });
    try {
      await onSave(buildPairedDailyBudgetPatch(nextDraft));
      setEdits(null);
      toast.success(successMessage);
    } catch (error) {
      setFailure(budgetSaveFailure(error, locale));
    }
  };

  return (
    <EditorCard className="gap-5">
      <div
        className="flex flex-wrap items-center justify-between gap-2"
        data-testid="daily-budget-card"
      >
        <FieldHeader>
          <Coins aria-hidden="true" className="size-4 text-muted-foreground" />
          <h3 className="text-item-title font-medium text-fg-strong">
            {m.agent_editors_daily_budget({}, { locale })}
          </h3>
          <HelpTip label={m.agent_editors_about_daily_budget({}, { locale })}>
            {m.agent_editors_spend_figures_follow_provider_rate_cards_turns_already({}, { locale })}{" "}
            {agentScopeLabel(instance.scope, locale)}.
          </HelpTip>
        </FieldHeader>
        <Button
          disabled={disabled || !hasAnyCap}
          onClick={() =>
            void commit(
              { usd: null, tokens: null },
              m.agent_editors_cleared_daily_spend_and_token_caps({}, { locale })
            )
          }
          size="xs"
          type="button"
          variant="ghost"
        >
          <RotateCcw aria-hidden="true" className="size-3" />
          {m.agent_editors_remove_all_caps({}, { locale })}
        </Button>
      </div>

      <CheckInBudgetMeter instance={instance} />

      <BudgetHoldAlert
        disabled={disabled}
        meter={meter}
        onRaiseCap={() =>
          void commit(
            { ...draft, usd: 10 },
            m.agent_editors_raised_daily_cap_to_10_day({}, { locale })
          )
        }
        onResume={onResume}
        usdCap={draft.usd}
      />

      <BudgetErrorAlerts
        conflictMessage={failure.conflict}
        onKeepUnlimited={() => {
          setFailure({ conflict: null, saveError: null });
          setEdits(null);
        }}
        saveError={failure.saveError}
      />

      <BudgetPresetsSection
        disabled={disabled}
        onSelectUsd={usd => updateDraft(prev => ({ ...prev, usd }))}
        usdCap={draft.usd}
      />

      <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-[minmax(0,1fr)_auto]">
        <Field>
          <FieldHeader>
            <FieldLabel htmlFor="daily-token-cap">
              {m.agent_editors_token_limit({}, { locale })}
            </FieldLabel>
            <HelpTip label={m.agent_editors_about_daily_token_limit({}, { locale })}>
              {m.agent_editors_preserved_across_usd_preset_changes_clear_both_caps({}, { locale })}
            </HelpTip>
          </FieldHeader>
          <Input
            disabled={disabled}
            id="daily-token-cap"
            inputMode="numeric"
            onChange={event =>
              updateDraft(prev => ({
                ...prev,
                tokens: parseTokenCapInput(event.target.value),
              }))
            }
            placeholder={m.agent_editors_no_token_limit({}, { locale })}
            value={tokenValue}
          />
        </Field>
        <Button
          aria-busy={saving || undefined}
          disabled={disabled || !dirty}
          onClick={() => void commit(draft, formatSavedBudgetMessage(draft, locale))}
          size="sm"
          type="button"
        >
          {saving
            ? m.agent_editors_saving({}, { locale })
            : m.agent_editors_save_budget({}, { locale })}
        </Button>
      </div>
    </EditorCard>
  );
}

export function CheckInBudgetCard(props: CheckInBudgetCardProps) {
  return <DailyBudgetFormBody key={props.instance.id} {...props} />;
}
