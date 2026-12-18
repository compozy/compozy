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

function DailyBudgetFormBody({
  instance,
  readOnly,
  saving,
  onSave,
  onResume,
}: CheckInBudgetCardProps) {
  const baseline = dailyBudgetDraftFromInstance(instance);
  const [draft, setDraft] = useState<DailyBudgetDraft>(baseline);
  const [conflictMessage, setConflictMessage] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);

  const meter = formatDailyBudgetMeter(instance);
  const dirty = !sameDailyBudgetDraft(draft, baseline);
  const tokenValue = draft.tokens === null ? "" : String(draft.tokens);
  const showHoldAlert = meter.isPausedByBudget || (meter.hasUnpricedUsage && meter.hasUsdCap);

  const commit = async (nextDraft: DailyBudgetDraft, successMessage: string) => {
    setConflictMessage(null);
    setSaveError(null);
    try {
      await onSave(buildPairedDailyBudgetPatch(nextDraft));
      setDraft(nextDraft);
      toast.success(successMessage);
    } catch (error) {
      if (isBudgetHistoryUncertainError(error)) {
        setConflictMessage(
          error instanceof Error && error.message
            ? error.message
            : "Earlier usage rows from today were unreadable after cleanup. Keep it unlimited today and enable the cap tomorrow."
        );
      } else {
        setSaveError(error instanceof Error ? error.message : "Couldn't save daily budget.");
      }
    }
  };

  const handleSave = () => {
    const usdLabel = draft.usd === null ? "No USD cap" : `$${draft.usd}/day`;
    const tokenLabel =
      draft.tokens === null
        ? "No token limit"
        : `${draft.tokens.toLocaleString("en-US")} tokens/day`;
    void commit(draft, `Saved daily budget: ${usdLabel} · ${tokenLabel}`);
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
          disabled={readOnly || saving || (draft.usd === null && draft.tokens === null)}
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

      {showHoldAlert ? (
        <Alert data-testid="budget-hold-alert" variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>
            {meter.isBudgetRecovery
              ? "Paused while verifying today's usage"
              : meter.isPausedByBudget
                ? "Paused on daily budget"
                : "Includes unpriced model usage"}
          </AlertTitle>
          <AlertDescription>
            {meter.isBudgetRecovery
              ? "Today's usage ledger could not be verified. Review today's usage and limits before resuming."
              : meter.isPausedByBudget && meter.hasUnpricedUsage
                ? "Check-ins paused because today includes unpriced model usage under a USD cap. Raise the cap or wait until 00:00."
                : meter.isPausedByBudget
                  ? "Check-ins reached today's daily limit. Raise the cap or wait until 00:00 before resuming."
                  : "One or more turns today used unpriced models, so spend may exceed the estimated USD subtotal shown."}
          </AlertDescription>
          {meter.isPausedByBudget ? (
            <AlertActions>
              {draft.usd !== null && draft.usd < 10 ? (
                <Button
                  disabled={readOnly || saving}
                  onClick={() => void commit({ ...draft, usd: 10 }, "Raised daily cap to $10/day")}
                  size="xs"
                  type="button"
                  variant="secondary"
                >
                  Raise to $10/day
                </Button>
              ) : null}
              {onResume ? (
                <Button
                  disabled={readOnly || saving}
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
      ) : null}

      {conflictMessage ? (
        <Alert data-testid="budget-conflict-alert" variant="destructive">
          <CircleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>Couldn&apos;t enable a daily cap for today</AlertTitle>
          <AlertDescription>{conflictMessage}</AlertDescription>
          <AlertActions>
            <Button
              onClick={() => {
                setConflictMessage(null);
                setDraft(baseline);
              }}
              size="xs"
              type="button"
              variant="secondary"
            >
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

      <div className="flex flex-col gap-2.5 border-t border-line-soft pt-4">
        <FieldHeader>
          <FieldLabel>Spend cap</FieldLabel>
          <HelpTip label="About USD presets">
            Switching a USD preset always keeps your token limit intact.
          </HelpTip>
        </FieldHeader>
        <div className="flex flex-wrap gap-2" role="group" aria-label="Spend cap presets">
          {USD_BUDGET_PRESETS.map(preset => {
            const active = draft.usd === preset.value;
            return (
              <Button
                aria-pressed={active}
                className={cn(active && "bg-selected text-fg-strong shadow-inset-strong")}
                disabled={readOnly || saving}
                key={preset.label}
                onClick={() => setDraft(prev => ({ ...prev, usd: preset.value }))}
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

      <div className="grid grid-cols-1 items-end gap-4 sm:grid-cols-[minmax(0,1fr)_auto]">
        <Field>
          <FieldHeader>
            <FieldLabel htmlFor="daily-token-cap">Token limit</FieldLabel>
            <HelpTip label="About daily token limit">
              Preserved across USD preset changes. Clear both caps with Remove all caps.
            </HelpTip>
          </FieldHeader>
          <Input
            disabled={readOnly || saving}
            id="daily-token-cap"
            inputMode="numeric"
            onChange={event => {
              const cleaned = event.target.value.replace(/[^0-9]/g, "");
              setDraft(prev => ({
                ...prev,
                tokens: cleaned === "" ? null : Number(cleaned),
              }));
            }}
            placeholder="No token limit"
            value={tokenValue}
          />
        </Field>
        <Button
          aria-busy={saving || undefined}
          disabled={readOnly || saving || !dirty}
          onClick={handleSave}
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
  const syncKey = `${props.instance.id}:${props.instance.daily_budget?.usd ?? ""}:${props.instance.daily_budget?.tokens ?? ""}`;
  return <DailyBudgetFormBody key={syncKey} {...props} />;
}
