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
  USD_BUDGET_PRESETS,
  buildPairedDailyBudgetPatch,
  dailyBudgetDraftFromInstance,
  formatDailyBudgetMeter,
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

function budgetHoldCopy(meter: DailyBudgetMeterView): { title: string; description: string } {
  if (meter.isBudgetRecovery) {
    return {
      title: "Paused while verifying today's usage",
      description:
        "Today's usage ledger could not be verified. Review today's usage and limits before resuming.",
    };
  }
  if (meter.isPausedByBudget && meter.hasUnpricedUsage) {
    return {
      title: "Paused on daily budget",
      description:
        "Check-ins paused because today includes unpriced model usage under a USD cap. Raise the cap or wait until 00:00.",
    };
  }
  if (meter.isPausedByBudget) {
    return {
      title: "Paused on daily budget",
      description:
        "Check-ins reached today's daily limit. Raise the cap or wait until 00:00 before resuming.",
    };
  }
  return {
    title: "Includes unpriced model usage",
    description:
      "One or more turns today used unpriced models, so spend may exceed the estimated USD subtotal shown.",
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
  const showHoldAlert = meter.isPausedByBudget || (meter.hasUnpricedUsage && meter.hasUsdCap);
  if (!showHoldAlert) return null;
  const copy = budgetHoldCopy(meter);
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
              Raise to $10/day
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
              Resume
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
  return (
    <div className="flex flex-col gap-2.5 border-t border-line-soft pt-4">
      <FieldHeader>
        <FieldLabel>Spend cap</FieldLabel>
        <HelpTip label="About USD presets">
          Switching a USD preset always keeps your token limit intact.
        </HelpTip>
      </FieldHeader>
      <div className="flex flex-wrap gap-2" role="group" aria-label="Spend cap presets">
        {USD_BUDGET_PRESETS.map(preset => {
          const active = usdCap === preset.value;
          return (
            <Button
              aria-pressed={active}
              className={cn(active && "bg-selected text-fg-strong shadow-inset-strong")}
              disabled={disabled}
              key={preset.label}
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

function formatSavedBudgetMessage(draft: DailyBudgetDraft): string {
  const usdLabel = draft.usd === null ? "No USD cap" : `$${draft.usd}/day`;
  const tokenLabel =
    draft.tokens === null ? "No token limit" : `${draft.tokens.toLocaleString("en-US")} tokens/day`;
  return `Saved daily budget: ${usdLabel} · ${tokenLabel}`;
}

function budgetBaseKey(baseline: DailyBudgetDraft): string {
  return `${baseline.usd ?? ""}:${baseline.tokens ?? ""}`;
}

function budgetSaveFailure(error: unknown): { conflict: string | null; saveError: string | null } {
  const message = error instanceof Error ? error.message : "";
  if (isBudgetHistoryUncertainError(error)) {
    return {
      conflict:
        message ||
        "Earlier usage rows from today were unreadable after cleanup. Keep it unlimited today and enable the cap tomorrow.",
      saveError: null,
    };
  }
  return {
    conflict: null,
    saveError: message || "Couldn't save daily budget.",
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
  return (
    <>
      {conflictMessage ? (
        <Alert data-testid="budget-conflict-alert" variant="destructive">
          <CircleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>Couldn&apos;t enable a daily cap for today</AlertTitle>
          <AlertDescription>{conflictMessage}</AlertDescription>
          <AlertActions>
            <Button onClick={onKeepUnlimited} size="xs" type="button" variant="secondary">
              Keep unlimited today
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

  const meter = formatDailyBudgetMeter(instance);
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
      setFailure(budgetSaveFailure(error));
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
          <h3 className="text-item-title font-medium text-fg-strong">Daily budget</h3>
          <HelpTip label="About daily budget">
            Spend figures follow provider rate cards. Turns already running when a cap is hit finish
            before checks pause. USD and token limits save together for{" "}
            {agentScopeLabel(instance.scope)}.
          </HelpTip>
        </FieldHeader>
        <Button
          disabled={disabled || !hasAnyCap}
          onClick={() =>
            void commit({ usd: null, tokens: null }, "Cleared daily spend and token caps")
          }
          size="xs"
          type="button"
          variant="ghost"
        >
          <RotateCcw aria-hidden="true" className="size-3" />
          Remove all caps
        </Button>
      </div>

      <CheckInBudgetMeter instance={instance} />

      <BudgetHoldAlert
        disabled={disabled}
        meter={meter}
        onRaiseCap={() => void commit({ ...draft, usd: 10 }, "Raised daily cap to $10/day")}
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
            <FieldLabel htmlFor="daily-token-cap">Token limit</FieldLabel>
            <HelpTip label="About daily token limit">
              Preserved across USD preset changes. Clear both caps with Remove all caps.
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
            placeholder="No token limit"
            value={tokenValue}
          />
        </Field>
        <Button
          aria-busy={saving || undefined}
          disabled={disabled || !dirty}
          onClick={() => void commit(draft, formatSavedBudgetMessage(draft))}
          size="sm"
          type="button"
        >
          {saving ? "Saving…" : "Save budget"}
        </Button>
      </div>
    </EditorCard>
  );
}

export function CheckInBudgetCard(props: CheckInBudgetCardProps) {
  return <DailyBudgetFormBody key={props.instance.id} {...props} />;
}
