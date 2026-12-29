import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, Button, Field, FieldLabel, Input } from "@compozy/ui";
import type { MonthlyLimits } from "../../adapters/agent-check-in-controls";
import { formatUsd } from "../../lib/agent-daily-budget";
import type { AgentInstancePayload } from "../../types";
import { EditorCard } from "./rich-controls";

export function CheckInMonthlyBudget({
  instance,
  readOnly,
  onResume,
  onSave,
  saving,
}: {
  instance: AgentInstancePayload;
  readOnly: boolean;
  onResume: () => void;
  onSave: (limits: MonthlyLimits) => void;
  saving: boolean;
}) {
  const locale = useLocale();
  const local = instance.monthly_budget;
  const shared = instance.global_monthly_budget;
  const paused = local?.paused || (shared?.paused && !local?.resumed);
  const disabled = readOnly || saving;
  return (
    <EditorCard className="gap-4">
      <div className="flex flex-col gap-1">
        <h3 className="text-item-title font-medium text-fg-strong">
          {m.agent_editors_routine_month({}, { locale })}
        </h3>
        <p className="text-small-body text-subtle">
          {m.agent_editors_routine_month_hint({}, { locale })}
        </p>
      </div>
      <MonthlyUsage local={local} />
      {paused ? (
        <Alert>
          <AlertDescription>
            {local?.paused
              ? m.agent_editors_routine_paused({}, { locale })
              : m.agent_editors_routine_shared_paused({}, { locale })}
            {instance.state === "active" ? (
              <Button
                type="button"
                disabled={disabled}
                size="sm"
                variant="secondary"
                onClick={onResume}
              >
                {m.agent_editors_routine_resume({}, { locale })}
              </Button>
            ) : null}
          </AlertDescription>
        </Alert>
      ) : null}
      <MonthlyLimitsForm local={local} disabled={disabled} saving={saving} onSave={onSave} />
    </EditorCard>
  );
}

type LocalBudget = AgentInstancePayload["monthly_budget"];

function MonthlyUsage({ local }: { local: LocalBudget }) {
  const locale = useLocale();
  return local && (local.tokens > 0 || local.usd > 0) ? (
    <p className="text-body text-fg">
      {(local.has_unpriced_usage
        ? m.agent_editors_routine_incomplete
        : m.agent_editors_routine_usage)(
        {
          amount: formatUsd(local.used_usd, locale),
          tokens: local.used_tokens.toLocaleString(locale),
        },
        { locale }
      )}
    </p>
  ) : null;
}

function MonthlyLimitsForm({
  local,
  disabled,
  saving,
  onSave,
}: {
  local: LocalBudget;
  disabled: boolean;
  saving: boolean;
  onSave: (limits: MonthlyLimits) => void;
}) {
  const locale = useLocale();
  return (
    <form
      className="flex flex-wrap items-end gap-3"
      onSubmit={event => {
        event.preventDefault();
        if (disabled) return;
        const data = new FormData(event.currentTarget);
        const tokens = Number(data.get("tokens"));
        const usd = Number(data.get("usd"));
        if (Number.isSafeInteger(tokens) && tokens >= 0 && Number.isFinite(usd) && usd >= 0)
          onSave({ tokens, usd });
      }}
    >
      <Field className="min-w-32 flex-1">
        <FieldLabel htmlFor="monthly-usd">{m.agent_editors_routine_usd({}, { locale })}</FieldLabel>
        <Input
          id="monthly-usd"
          name="usd"
          type="number"
          inputMode="decimal"
          step="any"
          min={0}
          placeholder="0"
          defaultValue={local?.usd || ""}
          disabled={disabled}
        />
      </Field>
      <Field className="min-w-32 flex-1">
        <FieldLabel htmlFor="monthly-tokens">
          {m.agent_editors_routine_tokens({}, { locale })}
        </FieldLabel>
        <Input
          id="monthly-tokens"
          name="tokens"
          type="number"
          inputMode="numeric"
          step={1}
          min={0}
          max={Number.MAX_SAFE_INTEGER}
          placeholder="0"
          defaultValue={local?.tokens || ""}
          disabled={disabled}
        />
      </Field>
      <Button type="submit" disabled={disabled} variant="secondary">
        {saving
          ? m.agent_editors_saving({}, { locale })
          : m.agent_editors_routine_save({}, { locale })}
      </Button>
    </form>
  );
}
