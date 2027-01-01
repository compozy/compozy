import { type Locale } from "@compozy/i18n";
import * as agentMessages from "@compozy/i18n/messages/agent";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/**
 * S5 / S8c Heartbeat & Schedules editor:
 * Schedules & watches -> Ambient cadence, ActiveDaysPicker & Hours (TimePicker) ->
 * Paired Daily Budget -> Test & Verify (Preview read) -> Advanced permissions ->
 * Collapsible Project health checks (collapsed for User scope, open for projects).
 */
import {
  ChevronDown,
  ChevronRight,
  Clock3,
  Hourglass,
  MessagesSquare,
  Radar,
  Workflow,
  type LucideIcon,
} from "@compozy/ui/icons";
import type { AgentAvatarState } from "@compozy/ui";
import { useState } from "react";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Empty,
  Eyebrow,
  FieldHeader,
  MarkdownEditor,
  Switch,
  toast,
} from "@compozy/ui";

import type { CheckInsEditorModel } from "../../hooks/use-check-ins-editor";
import { scheduleSummary, type CheckInSettings } from "../../lib/agent-check-in-form";
import { agentEditorMark } from "../../lib/agent-editor-mark";
import type { AgentPayload } from "../../types";
import { AgentMark } from "../agent-mark";
import { checkInActionsProblem } from "../../lib/agent-check-in-authority";
import { AuthoritySaveConfirm, CheckInAuthorityNotice } from "./check-in-authority";
import { CheckInRoutine } from "./check-in-routine";
import { CheckInMonthlyBudget } from "./check-in-monthly-budget";
import { CheckInBudgetCard } from "./check-in-budget-card";
import { CheckInBudgetMeter } from "./check-in-budget-meter";
import { CheckInCadenceCard } from "./check-in-cadence-card";
import { CheckInAdvancedPermissions } from "./check-in-changes";
import { CheckInReadPreviewCard } from "./check-in-read-preview-card";
import { CheckInSchedulesSection } from "./check-in-schedules-section";
import { CheckInSources } from "./check-in-sources";
import { CheckInTriageRemediation } from "./check-in-triage-remediation";
import { NextCard, RecentCard } from "./check-ins-activity";
import { ConflictCard } from "./conflict-card";
import { EditorHead } from "./editor-head";
import { FileBlockNotice, ReadOnlyNotice } from "./editor-states";
import { RawFile } from "./raw-file";
import { EditorCard, SettingRow, ToggleRow } from "./rich-controls";
import { UnsavedDock } from "./unsaved-dock";

const LOOKS_AT = (locale: Locale): readonly { id: string; label: string; icon: LucideIcon }[] => [
  {
    id: "session_health",
    get label() {
      return m.agent_editors_sessions_having_trouble({}, { locale });
    },
    icon: MessagesSquare,
  },
  {
    id: "sessions_idle",
    get label() {
      return m.agent_editors_sessions_that_went_quiet({}, { locale });
    },
    icon: Clock3,
  },
  {
    id: "automations_failed",
    get label() {
      return m.agent_editors_automations_that_failed({}, { locale });
    },
    icon: Workflow,
  },
  {
    id: "monitors_fired",
    get label() {
      return m.agent_editors_things_it_was_asked_to_watch({}, { locale });
    },
    icon: Radar,
  },
  {
    id: "work_log",
    get label() {
      return m.agent_editors_work_that_never_got_started({}, { locale });
    },
    icon: Hourglass,
  },
];

function WorkspaceHealthCard({
  model,
  disabled,
  agentLabel,
  defaultOpen,
  isProject,
  scopeKey,
}: {
  model: CheckInsEditorModel;
  disabled: boolean;
  agentLabel: string;
  defaultOpen: boolean;
  isProject: boolean;
  scopeKey: string;
}) {
  const locale = useLocale();

  const { settings, document } = model;
  const watched = new Set(settings.looksAt);
  const [toggled, setToggled] = useState<{ scopeKey: string; open: boolean } | null>(null);
  const open = toggled?.scopeKey === scopeKey ? toggled.open : defaultOpen;
  const patch = (next: Partial<CheckInSettings>) => document.setForm({ ...document.form, ...next });
  const toggle = (id: string, on: boolean) =>
    patch({
      looksAt: on ? [...settings.looksAt, id] : settings.looksAt.filter(item => item !== id),
    });

  return (
    <EditorCard className="gap-3">
      <Collapsible onOpenChange={nextOpen => setToggled({ scopeKey, open: nextOpen })} open={open}>
        <CollapsibleTrigger
          render={
            <button
              className="flex w-full cursor-pointer items-center justify-between gap-3 text-left outline-none focus-visible:shadow-focus-ring"
              data-testid="workspace-health-checks-toggle"
              type="button"
            />
          }
        >
          <span className="flex items-center gap-2 text-item-title font-medium text-fg">
            {open ? (
              <ChevronDown aria-hidden="true" className="size-4 text-subtle" />
            ) : (
              <ChevronRight aria-hidden="true" className="size-4 text-subtle" />
            )}
            {m.agent_editors_workspace_health_checks({}, { locale })}
          </span>
          <span className="text-eyebrow text-subtle">
            {settings.looksAt.length}
            {m.agent_editors_of({}, { locale })}
            {LOOKS_AT(locale).length}
            {m.agent_editors_on({}, { locale })}{" "}
            {isProject
              ? m.agent_editors_project({}, { locale })
              : m.agent_editors_user_scope({}, { locale })}
          </span>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <div className="mt-4 flex flex-col gap-6 border-t border-line-soft pt-4">
            <SettingRow
              help={m.agent_editors_built_in_workspace_signals_monitored_during_ambient_check(
                {},
                { locale }
              )}
              helpLabel={m.agent_editors_about_workspace_signals({}, { locale })}
              title={m.agent_editors_what_it_looks_at({}, { locale })}
            >
              <div className="flex flex-col divide-y divide-line-soft">
                {LOOKS_AT(locale).map(item => (
                  <ToggleRow
                    checked={watched.has(item.id)}
                    disabled={disabled}
                    icon={item.icon}
                    key={item.id}
                    label={item.label}
                    onChange={on => toggle(item.id, on)}
                  />
                ))}
              </div>
            </SettingRow>
            <CheckInSources agentLabel={agentLabel} disabled={disabled} model={model} />
            <SettingRow title={m.agent_editors_anything_else_to_keep_an_eye_on({}, { locale })}>
              <MarkdownEditor
                aria-label={m.agent_editors_anything_else_to_keep_an_eye_on({}, { locale })}
                disabled={disabled}
                onValueChange={also => patch({ also })}
                placeholder={m.agent_editors_pull_requests_waiting_on_me_for_more_than(
                  {},
                  { locale }
                )}
                value={settings.also}
              />
            </SettingRow>
          </div>
        </CollapsibleContent>
      </Collapsible>
    </EditorCard>
  );
}

function NotStartedCard({
  agent,
  nowhere,
  onTurnOn,
  onAddToProject,
}: {
  agent: AgentPayload;
  nowhere: boolean;
  onTurnOn: () => void;
  onAddToProject?: () => void;
}) {
  const locale = useLocale();

  const label = agent.label || agent.name;
  const action = nowhere ? onAddToProject : onTurnOn;
  return (
    <EditorCard>
      <Empty
        action={
          action ? (
            <Button onClick={action} type="button">
              {nowhere
                ? m.agent_editors_add_it_to_a_project({}, { locale })
                : m.agent_editors_turn_on_heartbeat({}, { locale })}
            </Button>
          ) : undefined
        }
        description={
          nowhere
            ? m.agent_editors_label_isnt_working_in_a_project_yet_so({ label }, { locale })
            : m.agent_editors_turn_this_on_and_it_looks_around_by({}, { locale })
        }
        fill={false}
        icon={<AgentMark {...agentEditorMark(agent)} quietIdle size={40} state="paused" />}
        title={
          nowhere
            ? m.agent_editors_nowhere_to_check_in_yet({}, { locale })
            : m.agent_editors_no_heartbeats_yet({}, { locale })
        }
      />
    </EditorCard>
  );
}

function pose(model: CheckInsEditorModel, state: AgentAvatarState): AgentAvatarState {
  if (model.standing === "failed") return "failed";
  return model.on && model.standing !== "paused" ? state : "paused";
}

export interface AgentCheckInsViewProps {
  agent: AgentPayload;
  state: AgentAvatarState;
  model: CheckInsEditorModel;
  onAddToProject?: () => void;
}

function CheckInsConflict({ label, model }: { label: string; model: CheckInsEditorModel }) {
  const locale = useLocale();

  const { document, settings } = model;
  const { conflict, raw } = document;
  if (!conflict) return null;
  return (
    <ConflictCard
      agentLabel={label}
      mine={
        <p>
          {raw === null
            ? scheduleSummary(settings, true, locale)
            : m.agent_editors_your_edits_to_the_file({}, { locale })}
        </p>
      }
      onKeepMine={() => void document.save()}
      onUseTheirs={() => {
        document.chooseTheirs();
        toast.message(m.agent_editors_using_label_s_version({ label }, { locale }));
      }}
      theirs={
        <p>
          {conflict.block
            ? m.agent_editors_changes_the_file_in_a_way_this_page({}, { locale })
            : scheduleSummary(conflict.form, true, locale)}
        </p>
      }
      title={m.agent_editors_label_changed_its_schedule_while_you_were_editing(
        { label },
        { locale }
      )}
    />
  );
}

function CheckInInstanceControls({ model }: { model: CheckInsEditorModel }) {
  const { instance, readOnly } = model;
  if (!instance) return null;
  return (
    <>
      <CheckInRoutine
        data={model.controls.data}
        failed={model.controls.failed}
        onRetry={model.controls.retry}
        onChange={model.openRoleSettings}
        onRelease={model.controls.release}
        releasing={model.controls.releasing}
        readOnly={readOnly}
      />
      <CheckInBudgetCard
        instance={instance}
        onResume={model.resumeBlocked ? undefined : model.resume}
        onSave={model.saveDailyBudget}
        readOnly={readOnly}
        saving={model.savingDailyBudget}
      />
      <CheckInMonthlyBudget
        key={[instance.id, instance.monthly_budget?.tokens, instance.monthly_budget?.usd].join("/")}
        instance={instance}
        readOnly={readOnly}
        onSave={model.controls.save}
        onResume={model.resumeMonthly}
        saving={model.controls.saving}
      />
      <CheckInReadPreviewCard
        onCheckGates={() => void model.tryCheck.tryIt()}
        onRunCheck={() => void model.tryCheck.runForReal()}
        readOnly={readOnly}
        readPreview={model.readPreview}
      />
    </>
  );
}

function healthScope({ instance, settings }: CheckInsEditorModel) {
  const isProject = Boolean(instance?.workspace_id);
  return {
    isProject,
    defaultOpen: isProject || settings.sources.length > 0,
    scopeKey: `${instance?.id ?? "none"}:${isProject ? "project" : "user"}`,
  };
}

function CheckInsMainColumn({
  model,
  agentLabel,
}: {
  model: CheckInsEditorModel;
  agentLabel: string;
}) {
  const { document, readOnly, on, instance, settings } = model;
  const { block, problem, raw } = document;
  const formDisabled = !on || readOnly || raw !== null;
  return (
    <div className="flex min-w-0 flex-col gap-5">
      {instance ? (
        <CheckInSchedulesSection
          defaultTimezone={settings.timezone}
          onPreviewJob={job =>
            void model.readPreview.run({
              label: job.name,
              instruction: job.prompt || undefined,
              required_reads: job.required_reads,
            })
          }
          readOnly={readOnly}
          readTools={model.authority.readTools}
          schedules={model.schedules}
        />
      ) : null}

      {block ? (
        <FileBlockNotice block={block} />
      ) : (
        <CheckInCadenceCard disabled={formDisabled} model={model} />
      )}

      <CheckInInstanceControls model={model} />
      {block ? null : <CheckInAdvancedPermissions disabled={formDisabled} model={model} />}

      {block ? null : (
        <WorkspaceHealthCard
          model={model}
          agentLabel={agentLabel}
          disabled={formDisabled}
          {...healthScope(model)}
        />
      )}

      <RawFile
        defaultOpen={block !== null || Boolean(problem)}
        error={problem}
        onChange={document.setRaw}
        readOnly={readOnly}
        value={document.source}
      />
    </div>
  );
}

function CheckInsSide({ agent, model, onAddToProject }: Omit<AgentCheckInsViewProps, "state">) {
  const locale = useLocale();

  const { never, nowhere, instance } = model;
  return (
    <div className="@4xl/editor:sticky @4xl/editor:top-4 flex min-w-0 flex-col gap-4">
      {never || nowhere ? (
        <NotStartedCard
          agent={agent}
          nowhere={nowhere}
          onAddToProject={onAddToProject}
          onTurnOn={() => model.turnOn(true)}
        />
      ) : (
        <>
          <NextCard model={model} />
          {instance ? (
            <EditorCard className="gap-3">
              <FieldHeader>
                <Eyebrow>{m.agent_editors_daily_budget({}, { locale })}</Eyebrow>
              </FieldHeader>
              <CheckInBudgetMeter compact instance={instance} />
            </EditorCard>
          ) : null}
          <RecentCard activity={model.activity} now={model.now.getTime()} quiet={model.quiet} />
        </>
      )}
    </div>
  );
}

export function AgentCheckInsView({ agent, state, model, onAddToProject }: AgentCheckInsViewProps) {
  const locale = useLocale();

  const { document, settings, readOnly, on, paused, nowhere, instance } = model;
  const label = agent.label || agent.name;
  const active = on && !paused;
  return (
    <div className="@container/editor flex min-w-0 flex-col gap-6 py-2">
      <EditorHead
        agent={agent}
        help={{
          label: agentMessages.agent_about_heartbeat({}, { locale }),
          text: agentMessages.agent_heartbeat_meaning({}, { locale }),
        }}
        state={pose(model, state)}
        subtitle={
          paused
            ? m.agent_editors_waiting_for_you({}, { locale })
            : scheduleSummary(settings, on, locale)
        }
        title={m.agent_editors_heartbeat({}, { locale })}
      >
        <div className="flex items-center gap-2.5 text-body text-fg">
          {active ? m.agent_editors_on_9({}, { locale }) : m.agent_editors_off({}, { locale })}
          <Switch
            aria-label={m.agent_editors_heartbeat({}, { locale })}
            checked={active}
            disabled={nowhere || paused}
            onCheckedChange={model.turnOn}
          />
        </div>
      </EditorHead>
      {readOnly ? <ReadOnlyNotice agent={agent} /> : null}
      {instance?.triage_remediation ? (
        <CheckInTriageRemediation
          onOpenRuntimeSettings={model.openRuntimeSettings}
          readOnly={readOnly}
          remediation={instance.triage_remediation}
        />
      ) : null}
      <CheckInAuthorityNotice model={model} />
      <CheckInsConflict label={label} model={model} />
      <div className="grid grid-cols-1 items-start gap-4 @4xl/editor:grid-cols-[minmax(0,1fr)_23rem] @4xl/editor:gap-5">
        <CheckInsMainColumn agentLabel={label} model={model} />
        <CheckInsSide agent={agent} model={model} onAddToProject={onAddToProject} />
      </div>
      {readOnly ? null : (
        <UnsavedDock
          blocked={
            document.problem
              ? m.agent_editors_fix_the_file_first({}, { locale })
              : document.raw === null
                ? checkInActionsProblem(settings.authority.actions, locale)
                : undefined
          }
          count={document.changes}
          onDiscard={() => {
            document.discard();
            model.setLimit(false);
          }}
          onSave={() => void document.save()}
          saving={document.saving}
        />
      )}
      <AuthoritySaveConfirm model={model} />
    </div>
  );
}
