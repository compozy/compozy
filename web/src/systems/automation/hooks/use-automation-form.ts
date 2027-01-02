import { useLocale } from "@compozy/i18n/react";
import type { FormEvent } from "react";
import { useEffect, useState } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import {
  loopTargetWorkspaceId,
  retryDraftForStrategy,
  type AutomationDeliveryMode,
} from "../lib/automation-drafts";
import { useAutomationTimeZone } from "./use-automation-time-zone";
import { useThenRun } from "./use-linked-actions";
import {
  automationFormDoes,
  automationFormScope,
  automationFormEventDef,
  automationFormSentenceDraft,
  setAutomationFormDoes,
  setAutomationFormEvent,
  patchAutomationFormTemplate,
  setAutomationFormStart,
  setAutomationFormTemplate,
  type AutomationCondition,
  type AutomationFormDraft,
} from "../lib/automation-form-draft";
import {
  setAutomationFormCheck,
  setAutomationFormCheckKind,
  setAutomationFormComputer,
} from "../lib/automation-form-computer";
import { automationFormRules } from "../lib/automation-form-conditions";
import {
  setAutomationConditionOperator,
  setAutomationFormRules,
} from "../lib/automation-form-filter";
import type { AutomationCheckChoice } from "../lib/automation-precheck";
import { editorEventIdFor, type EditorEventCardId } from "../lib/automation-form-events";
import {
  automationFormReady,
  automationOptionsSummary,
  incompleteConditionRows,
} from "../lib/automation-form-readiness";
import {
  automationFormDestination,
  canSwitchDoes,
  canSwitchStart,
  optionsOpenByDefault,
  resolveWorkspaceOptions,
  savedScheduleOf,
  scheduleForMode,
} from "../lib/automation-form-edits";
import {
  scheduleReadout,
  setScheduleTime,
  toggleScheduleDay,
} from "../lib/automation-form-schedule";
import { incompleteRuleRows, type FilterRuleRow } from "../lib/automation-filter-rules";
import { readyTriggerOf, type ReadyTriggerId } from "../lib/automation-trigger-templates";
import {
  automationSentenceIsIncomplete,
  describeAutomation,
  type AutomationFormDoes,
  type AutomationStart,
} from "../lib/automation-sentence";
import { isValidCron, localInputToDate, parseDuration } from "../lib/cron-engine";
import { composeEventId, parseEventSelection } from "../lib/trigger-event-id";
import type { WorkspaceOption } from "../lib/trigger-preview";
import type {
  AutomationCatchUpPolicy,
  AutomationFireLimit,
  AutomationPrecheck,
  AutomationRetry,
  AutomationScheduleMode,
  CreateAutomationJobRequest,
} from "../types";
import {
  type LoopAutomationStartKind,
  type LoopTargetDraft,
  useLoopTargetCatalog,
} from "@/systems/loops";
import { useAgentIdentityResolverView } from "@/systems/agent/hooks/use-agent-identity-view";

const SECOND_MS = 1_000;
const MINUTE_MS = 60_000;

const EMPTY_LOOP_TARGET: LoopTargetDraft = { loop_name: "", inputs: {}, input_mapping: {} };

const LOOP_START_KIND: Record<AutomationStart, LoopAutomationStartKind> = {
  schedule: "schedule",
  event: "trigger",
  webhook: "webhook",
};

export interface UseAutomationFormParams {
  activeWorkspaceId?: string | null;
  profile?: string;
  draft: AutomationFormDraft;
  isPending: boolean;
  /** Set when a Loop page seeded the editor: Does stays on that Loop. */
  lockedLoop?: string;
  mode: "create" | "edit";
  onChange: (draft: AutomationFormDraft) => void;
  onSubmit: () => void;
  workspaces?: ReadonlyArray<WorkspaceOption>;
}

function delayToBoundary(now: number, boundary: number): number {
  const remainder = now % boundary;
  return remainder === 0 ? boundary : boundary - remainder;
}

/** When the relative labels ("next in 14h") next change, or `null` when nothing ticks. */
function scheduleClockDelay(draft: AutomationFormDraft, now: number): number | null {
  if (draft.start !== "schedule") return null;
  const schedule = draft.schedule;
  if (schedule.mode === "cron") {
    return isValidCron(schedule.expr ?? "") ? delayToBoundary(now, MINUTE_MS) : null;
  }
  if (schedule.mode === "every") {
    return parseDuration(schedule.interval ?? "") ? delayToBoundary(now, SECOND_MS) : null;
  }
  const date = localInputToDate(schedule.time ?? "");
  return date && date.getTime() > now ? delayToBoundary(now, SECOND_MS) : null;
}

/** The clock relative labels read, refreshed when "next in 14h" would next change. */
function useScheduleClock(draft: AutomationFormDraft) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const delay = scheduleClockDelay(draft, Date.now());
    if (delay === null) return;
    const timer = window.setTimeout(() => setNow(Date.now()), delay);
    return () => window.clearTimeout(timer);
  }, [draft, now]);
  return { now, touch: () => setNow(Date.now()) };
}

/** The Loop target, its workspace and whether that Loop allows this start. */
function useFormLoopTarget(
  draft: AutomationFormDraft,
  activeWorkspaceId: string | null | undefined,
  does: AutomationFormDoes
) {
  const effectiveScope = automationFormScope(draft);
  const loopWorkspaceId = loopTargetWorkspaceId(
    { ...draft, scope: effectiveScope },
    activeWorkspaceId
  );
  const loopTarget: LoopTargetDraft = draft.loop_target ?? EMPTY_LOOP_TARGET;
  const loopCatalog = useLoopTargetCatalog(
    loopWorkspaceId,
    does === "loop" ? loopTarget.loop_name : "",
    LOOP_START_KIND[draft.start]
  );
  return { effectiveScope, loopCatalog, loopTarget, loopWorkspaceId };
}

/** View-model for the one automation form: derived sentence, readiness and every patch. */
export function useAutomationForm({
  activeWorkspaceId,
  draft,
  profile,
  isPending,
  lockedLoop,
  mode,
  onChange,
  onSubmit,
  workspaces,
}: UseAutomationFormParams) {
  const locale = useLocale();

  const [daysCleared, setDaysCleared] = useState(false);
  const [agentTouched, setAgentTouched] = useState(false);
  // An edit may keep a schedule that the form would refuse, such as a one-time run in the past.
  const [savedSchedule] = useState(() => savedScheduleOf(draft, mode));
  // Test now runs the saved check, so the form must know when the draft differs from it.
  const [savedCheck] = useState(() => (mode === "edit" ? (draft.precheck ?? null) : null));
  const clock = useScheduleClock(draft);
  const now = clock.now;

  const resolvedWorkspaces = resolveWorkspaceOptions(workspaces, activeWorkspaceId);
  const workspaceName = (id: string) => resolvedWorkspaces.find(item => item.id === id)?.name;

  const computerId = normalizeComputerId(draft.computerId);
  const timeZone = useAutomationTimeZone(computerId);
  const effectiveTimeZone = draft.schedule.timezone?.trim() || timeZone;
  const identityOf = useAgentIdentityResolverView({
    workspace: draft.workspace_id || null,
    profile,
  });
  const does = automationFormDoes(draft);
  const isWebhook = draft.start === "webhook";
  const { effectiveScope, loopCatalog, loopTarget, loopWorkspaceId } = useFormLoopTarget(
    draft,
    activeWorkspaceId,
    does
  );

  const thenRun = useThenRun(draft, {
    workspaceId: effectiveScope === "workspace" ? (draft.workspace_id ?? "") : "",
    profile,
  });

  const sentence = describeAutomation(
    automationFormSentenceDraft(draft, { daysCleared }),
    {
      timeZone: effectiveTimeZone,
      workspaceName,
      agentLabel: name => identityOf(name).label,
    },
    locale
  );
  const ready =
    !automationSentenceIsIncomplete(sentence) &&
    automationFormReady(
      draft,
      {
        actionMissing: thenRun?.block === "missing",
        daysCleared,
        loopCompatible: loopCatalog.status === "compatible",
        mode,
        now,
        savedSchedule,
      },
      locale
    );
  const readout =
    draft.start === "schedule"
      ? scheduleReadout(draft.schedule, now, { daysCleared, timeZone: effectiveTimeZone }, locale)
      : null;
  const eventDef = automationFormEventDef(draft, locale);
  const selection = parseEventSelection(draft.event, locale);

  const patch = (next: Partial<AutomationFormDraft>) => onChange({ ...draft, ...next });
  const patchSchedule = (next: Partial<AutomationFormDraft["schedule"]>) => {
    clock.touch();
    patch({ schedule: { ...draft.schedule, ...next } });
  };

  const handleStart = (start: AutomationStart) => {
    if (canSwitchStart(mode, draft.start, start))
      onChange(setAutomationFormStart(draft, start, locale));
  };

  const handleDoes = (next: AutomationFormDoes) => {
    if (canSwitchDoes(draft, { mode, lockedLoop, current: does }, next)) {
      onChange(setAutomationFormDoes(draft, next, loopWorkspaceId));
    }
  };

  const handleScheduleMode = (next: AutomationScheduleMode) => {
    clock.touch();
    patch({ schedule: scheduleForMode(draft.schedule, next) });
  };

  const handleCronExpr = (expr: string) => {
    setDaysCleared(false);
    patchSchedule({ mode: "cron", expr });
  };

  const handleToggleDay = (day: number) => {
    const next = toggleScheduleDay(draft.schedule.expr ?? "", day, daysCleared);
    setDaysCleared(next.cleared);
    patchSchedule({ mode: "cron", expr: next.expr });
  };

  const handleTime = (value: string) => {
    const expr = setScheduleTime(draft.schedule.expr ?? "", value);
    if (expr !== null) patchSchedule({ mode: "cron", expr });
  };

  const handleEventCard = (card: EditorEventCardId) => {
    onChange(setAutomationFormEvent(draft, editorEventIdFor(card, selection, locale), locale));
  };

  const handleSubmit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    if (!ready || isPending) return;
    onSubmit();
  };

  const retry = retryDraftForStrategy(draft.retry?.strategy ?? "none", draft.retry ?? undefined);

  return {
    now,
    /** The global automation time zone for the target computer. */
    timeZone,
    /** Effective schedule timezone (job override if set, else global automation time zone). */
    effectiveTimeZone,
    does,
    isWebhook,
    effectiveScope,
    /** The profile that owns (or will own) the automation; `undefined` is the acting profile. */
    profile,
    /** Project the automation lives in, or `null` for User. */
    destination: automationFormDestination(effectiveScope, draft.workspace_id, workspaceName),
    sentence,
    ready,
    readout,
    daysCleared,
    eventDef,
    selection,
    loopCatalog,
    loopTarget,
    loopWorkspaceId,
    resolvedWorkspaces,
    retry,
    optionsSummary: automationOptionsSummary(draft, locale),
    conditionProblems: incompleteConditionRows(draft.conditions),
    ruleProblems: incompleteRuleRows(automationFormRules(draft)),
    savedCheck,
    /** The actions of the agent, or `null` when this schedule cannot run one. */
    thenRun,
    /** The ready trigger that the draft uses. */
    readyTrigger: draft.start === "event" ? readyTriggerOf(draft) : null,
    agentMissing: agentTouched && draft.agent_name.trim() === "",
    optionsDefaultOpen: optionsOpenByDefault(draft, mode, retry.strategy),

    onName: (name: string) => patch({ name }),
    onComputerChange: (nextComputerId: ComputerId) => {
      if (mode !== "create") return;
      onChange(setAutomationFormComputer(draft, nextComputerId));
    },
    onStart: handleStart,
    onDoes: handleDoes,

    onScheduleMode: handleScheduleMode,
    onQuickPick: handleCronExpr,
    onCronExpr: handleCronExpr,
    onToggleDay: handleToggleDay,
    onTime: handleTime,
    onEveryInterval: (interval: string) => patchSchedule({ mode: "every", interval }),
    onAtTime: (time: string) => patchSchedule({ mode: "at", time }),
    onScheduleTimezone: (timezone: string | undefined) =>
      patchSchedule({ timezone: timezone?.trim() || undefined }),
    onExpiresAt: (expiresAt: string | null) => patch({ expires_at: expiresAt }),
    onDeliveryMode: (deliveryMode: AutomationDeliveryMode) =>
      patch({ delivery_mode: deliveryMode }),
    onRespectQuietWindow: (respect: boolean) => patch({ respect_quiet_window: respect }),
    onRequiredReadsChange: (reads: NonNullable<CreateAutomationJobRequest["required_reads"]>) =>
      patch({ required_reads: reads }),

    onEventCard: handleEventCard,
    onHookName: (hookName: string) =>
      patch({ event: composeEventId({ family: "hook", hookName }) }),
    onExtension: (extExt: string, extEvent: string) =>
      patch({ event: composeEventId({ family: "ext", extExt, extEvent }) }),
    onEndpointSlug: (endpoint_slug: string) => patch({ endpoint_slug }),
    onWebhookId: (webhook_id: string) => patch({ webhook_id }),
    onWebhookSecret: (webhook_secret_value: string) => patch({ webhook_secret_value }),
    onConditionsChange: (conditions: AutomationCondition[]) => patch({ conditions }),
    onReadyTrigger: (id: ReadyTriggerId) => onChange(setAutomationFormTemplate(draft, id, locale)),
    onTemplateConfig: (config: Readonly<Record<string, unknown>>) =>
      onChange(patchAutomationFormTemplate(draft, config)),
    onRulesChange: (rules: FilterRuleRow[]) => onChange(setAutomationFormRules(draft, rules)),
    onConditionOperator: (id: string, op: string) =>
      onChange(setAutomationConditionOperator(draft, id, op)),
    onCheckChange: (precheck: AutomationPrecheck) =>
      onChange(setAutomationFormCheck(draft, precheck)),
    onCheckKind: (kind: AutomationCheckChoice) => onChange(setAutomationFormCheckKind(draft, kind)),

    onAgentChange: (agent_name: string) => {
      setAgentTouched(true);
      // An action is of one agent in one place, so another agent or place starts without one.
      patch({ agent_name, action_id: undefined });
    },
    onPromptChange: (prompt: string) => patch({ prompt }),
    /** Moves the trigger to the scope of the always-on instance it names; `""` is Global. */
    onInstanceScope: (workspaceId: string) =>
      patch(
        workspaceId
          ? {
              scope: "workspace",
              workspace_id: workspaceId,
              target_instance_scope: "",
              action_id: undefined,
            }
          : { scope: "global", target_instance_scope: "", action_id: undefined }
      ),
    /** An empty ID removes the action. */
    onActionChange: (action_id: string) => patch({ action_id }),
    onLoopTargetChange: (next: LoopTargetDraft) =>
      patch({ loop_target: { ...next, workspace_id: loopWorkspaceId } }),

    onRetryChange: (next: AutomationRetry) => patch({ retry: next }),
    onFireLimitChange: (next: AutomationFireLimit) => patch({ fire_limit: next }),
    onFailureLimitChange: (failedRuns: number) => patch({ failure_limit: failedRuns }),
    onEnabledChange: (enabled: boolean) => patch({ enabled }),
    onCatchUpPolicyChange: (policy: AutomationCatchUpPolicy | undefined) =>
      patchSchedule({ catch_up_policy: policy }),
    onMisfireGraceChange: (seconds: number | undefined) =>
      patchSchedule({ misfire_grace_seconds: seconds }),

    handleSubmit,
  };
}

export type AutomationFormModel = ReturnType<typeof useAutomationForm>;
