/**
 * The parts of `useAutomationForm` that the production sections of this draft read. The real hook
 * also asks the daemon for Loops, identities and the time zone, which a draft cannot do.
 */
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import type { AutomationFormModel } from "@/systems/automation/hooks/use-automation-form";
import {
  retryDraftForStrategy,
  type AutomationDeliveryMode,
} from "@/systems/automation/lib/automation-drafts";
import { scheduleForMode } from "@/systems/automation/lib/automation-form-edits";
import type { AutomationFormDraft } from "@/systems/automation/lib/automation-form-draft";
import { automationOptionsSummary } from "@/systems/automation/lib/automation-form-readiness";
import {
  scheduleReadout,
  setScheduleTime,
  toggleScheduleDay,
} from "@/systems/automation/lib/automation-form-schedule";
import { toRfc3339 } from "@/systems/automation/lib/cron-engine";

export const TIME_ZONE = "America/Sao_Paulo";

export function useDraftForm(initial: AutomationFormDraft) {
  const locale = useLocale();
  const [draft, setDraft] = useState(initial);
  const [daysCleared, setDaysCleared] = useState(false);
  const [now] = useState(Date.now);
  const patch = (next: Partial<AutomationFormDraft>) =>
    setDraft(current => ({ ...current, ...next }));
  const patchSchedule = (next: Partial<AutomationFormDraft["schedule"]>) =>
    setDraft(current => ({ ...current, schedule: { ...current.schedule, ...next } }));
  const cron = (expr: string) => {
    setDaysCleared(false);
    patchSchedule({ mode: "cron", expr });
  };

  const form = {
    now,
    timeZone: TIME_ZONE,
    effectiveTimeZone: draft.schedule.timezone?.trim() || TIME_ZONE,
    does: draft.target_kind === "agent_instance" ? "always-on" : "agent",
    daysCleared,
    readout: scheduleReadout(
      draft.schedule,
      now,
      { daysCleared, timeZone: draft.schedule.timezone?.trim() || TIME_ZONE },
      locale
    ),
    retry: retryDraftForStrategy(draft.retry?.strategy ?? "none", draft.retry ?? undefined),
    optionsSummary: automationOptionsSummary(draft, locale),
    onName: (name: string) => patch({ name }),
    onStart: () => undefined,
    onPromptChange: (prompt: string) => patch({ prompt }),
    onDeliveryMode: (delivery_mode: AutomationDeliveryMode) => patch({ delivery_mode }),
    onScheduleMode: (mode: AutomationFormDraft["schedule"]["mode"]) =>
      patch({ schedule: scheduleForMode(draft.schedule, mode) }),
    onQuickPick: cron,
    onCronExpr: cron,
    onToggleDay: (day: number) => {
      const next = toggleScheduleDay(draft.schedule.expr ?? "", day, daysCleared);
      setDaysCleared(next.cleared);
      patchSchedule({ mode: "cron", expr: next.expr });
    },
    onTime: (value: string) => {
      const expr = setScheduleTime(draft.schedule.expr ?? "", value);
      if (expr !== null) patchSchedule({ mode: "cron", expr });
    },
    onEveryInterval: (interval: string) => patchSchedule({ mode: "every", interval }),
    onAtTime: (time: string) => patchSchedule({ mode: "at", time }),
    onScheduleTimezone: (timezone: string | undefined) => patchSchedule({ timezone }),
    onRespectQuietWindow: (respect_quiet_window: boolean) => patch({ respect_quiet_window }),
    onExpiresAt: (expires_at: string | null) => patch({ expires_at }),
    onRequiredReadsChange: (required_reads: AutomationFormDraft["required_reads"]) =>
      patch({ required_reads }),
    onRetryChange: (retry: AutomationFormDraft["retry"]) => patch({ retry }),
    onFireLimitChange: (fire_limit: AutomationFormDraft["fire_limit"]) => patch({ fire_limit }),
    onFailureLimitChange: (failure_limit: number) => patch({ failure_limit }),
    onEnabledChange: (enabled: boolean) => patch({ enabled }),
    onCatchUpPolicyChange: (catch_up_policy: AutomationFormDraft["schedule"]["catch_up_policy"]) =>
      patchSchedule({ catch_up_policy }),
    onMisfireGraceChange: (misfire_grace_seconds: number | undefined) =>
      patchSchedule({ misfire_grace_seconds }),
  } as unknown as AutomationFormModel;

  return { draft, form };
}

export const isoAgo = (minutes: number) => toRfc3339(new Date(Date.now() - minutes * 60_000));
