import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import type { ComponentProps, ReactNode } from "react";
import { Archive, Repeat2 } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { Pill, cn } from "@compozy/ui";

import { isAutomationTrigger, type AutomationEntity } from "../../lib/automation-entity";
import { automationReadStatusBadge } from "../../lib/automation-read-status";
import { formatAutomationInputValue, projectAutomationTarget } from "../../lib/automation-target";
import type { LoopTargetProjection } from "../../lib/automation-target";
import { tokenizeTemplate } from "../../lib/trigger-template";
import type { AutomationView } from "../../lib/automation-view";
import { useClampOverflow } from "../../hooks/use-clamp-overflow";
import { AutomationValueBadge } from "./automation-value-badge";
import {
  AgentIdentityLabel,
  AgentIdentityMark,
} from "@/systems/agent/components/agent-identity-mark";

type TargetChipProps = Omit<ComponentProps<"span">, "children"> & { children: ReactNode };

function TargetChip({ children, className, ...props }: TargetChipProps) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "flex size-5.5 shrink-0 items-center justify-center rounded-md bg-surface-2 font-mono text-badge font-semibold text-muted-foreground",
        className
      )}
      {...props}
    >
      {children}
    </span>
  );
}

function RuleSub({ children }: { children: ReactNode }) {
  return <span className="mt-1.5 text-eyebrow leading-normal text-subtle">{children}</span>;
}

/** Message clamped to three lines; event templates mark their variables. */
function PromptPreview({ prompt, templated }: { prompt: string; templated: boolean }) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  // The toggle exists only when the clamp hides something (or the full prompt is showing).
  const { observe, overflowing } = useClampOverflow<HTMLDivElement>();
  return (
    <>
      <div className="mt-2 rounded-lg border border-line-soft bg-sunken px-3 py-2.5 font-mono text-form-hint leading-relaxed whitespace-pre-wrap text-fg-2">
        <div
          className={cn(!open && "line-clamp-3")}
          data-expanded={open}
          data-testid="automation-prompt-preview"
          ref={observe}
        >
          {templated
            ? tokenizeTemplate(prompt).map(token =>
                token.type === "var" ? (
                  <AutomationValueBadge key={token.id} tone="variable" value={token.value} />
                ) : (
                  <span key={token.id}>{token.value}</span>
                )
              )
            : prompt}
        </div>
      </div>
      {open || overflowing ? (
        <button
          aria-expanded={open}
          className="mt-1.5 self-start rounded-xs text-form-label font-medium text-muted-foreground transition-colors duration-base ease-out hover:text-fg-strong focus-visible:shadow-focus-ring focus-visible:outline-none"
          data-testid="automation-prompt-toggle"
          onClick={() => setOpen(previous => !previous)}
          type="button"
        >
          {open
            ? m.automation_hide_prompt({}, { locale })
            : m.automation_show_full_prompt({}, { locale })}
        </button>
      ) : null}
    </>
  );
}

// Each row is its own grid, so the source label takes a fixed track: the marks and the values of all
// rows then share their columns.
const MAPPING_ROW =
  "grid grid-cols-[1.125rem_minmax(0,1fr)] items-center gap-x-2 gap-y-1 @md/mapping:grid-cols-[minmax(0,1fr)_1.125rem_minmax(0,1.5fr)_6rem] border-t border-line-soft px-3 py-1.75 first:border-t-0";
const MAPPING_SOURCE = "text-badge text-subtle @max-md/mapping:col-start-2 @md/mapping:text-end";

/** `←` reads a field off the event; `=` is a value fixed when the automation was made. */
function LoopInputs({ target }: { target: LoopTargetProjection }) {
  const locale = useLocale();

  const mapped = Object.entries(target.inputMapping);
  const statics = Object.entries(target.inputs);
  if (mapped.length === 0 && statics.length === 0) return null;
  return (
    <div
      className="@container/mapping mt-2 overflow-hidden rounded-lg bg-sunken"
      data-testid="automation-loop-inputs"
    >
      {mapped.map(([key, path]) => (
        <div className={MAPPING_ROW} key={`map-${key}`}>
          <span className="font-mono text-form-hint text-fg @max-md/mapping:col-span-full">
            {key}
          </span>
          <span aria-hidden="true" className="text-center text-small-body text-faint">
            ←
          </span>
          <span className="min-w-0">
            <AutomationValueBadge fill value={path} />
          </span>
          <span className={MAPPING_SOURCE}>{m.automation_from_the_event({}, { locale })}</span>
        </div>
      ))}
      {statics.map(([key, value]) => (
        <div className={MAPPING_ROW} key={`static-${key}`}>
          <span className="font-mono text-form-hint text-fg @max-md/mapping:col-span-full">
            {key}
          </span>
          <span aria-hidden="true" className="text-center text-small-body text-faint">
            =
          </span>
          <span className="min-w-0">
            <AutomationValueBadge fill value={formatAutomationInputValue(value)} />
          </span>
          <span className={MAPPING_SOURCE}>{m.automation_always({}, { locale })}</span>
        </div>
      ))}
    </div>
  );
}

const ownerKindWordsForLocale = (locale = getLocale()): Readonly<Record<string, string>> => ({
  human: m.automation_person({}, { locale }),
  agent_session: m.automation_agent_session({}, { locale }),
  automation: m.automation_automation({}, { locale }),
  extension: m.automation_extension({}, { locale }),
  pool: m.automation_agent_pool({}, { locale }),
});

function RetiredTargetDoes({
  entity,
  retiredNote,
}: {
  entity: AutomationEntity;
  retiredNote?: string;
}) {
  const locale = useLocale();

  const task = isAutomationTrigger(entity) ? null : entity.task;
  const owner = task?.owner;
  const ownerLabel = owner?.kind
    ? (ownerKindWordsForLocale(locale)[owner.kind] ?? owner.kind)
    : null;
  return (
    <>
      <span className="flex min-w-0 items-center gap-2">
        <TargetChip>
          <Archive className="size-3" />
        </TargetChip>
        <b className="text-form-input font-medium text-fg-strong">
          {m.automation_retired_task_target({}, { locale })}
        </b>
      </span>
      {task ? (
        <dl
          className="mt-2 grid grid-cols-[56px_minmax(0,1fr)] gap-x-3 gap-y-1 text-small-body"
          data-testid="automation-task-details"
        >
          <dt className="text-subtle">{m.automation_title({}, { locale })}</dt>
          <dd className="min-w-0 text-fg">{task.title?.trim() || entity.name}</dd>
          <dt className="text-subtle">{m.automation_for({}, { locale })}</dt>
          <dd className="min-w-0 text-fg">
            {owner ? (
              <>
                {ownerLabel ? `${ownerLabel} ` : ""}
                <span className="font-mono text-mono-id text-muted-foreground">{owner.ref}</span>
              </>
            ) : (
              m.automation_unassigned({}, { locale })
            )}
          </dd>
        </dl>
      ) : null}
      <RuleSub>
        {retiredNote ?? m.automation_retired_task_target_no_longer_runs_switch_to_2({}, { locale })}
      </RuleSub>
    </>
  );
}

function LoopDoes({
  target,
  workspaceName,
  missing,
}: {
  target: LoopTargetProjection;
  workspaceName: string | null;
  missing: boolean;
}) {
  const locale = useLocale();

  const workspaceLabel = workspaceName ?? target.workspaceId;
  return (
    <>
      <span className="flex min-w-0 items-center gap-2">
        <TargetChip>
          <Repeat2 className="size-3" />
        </TargetChip>
        <b className="min-w-0 wrap-anywhere text-form-input font-medium text-fg-strong">
          {m.automation_start_the_loop_2({}, { locale })}{" "}
          {missing ? (
            <span data-testid="automation-loop-name">{target.loopName}</span>
          ) : (
            <Link
              className="rounded-xs underline underline-offset-2 transition-colors duration-base ease-out hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
              data-testid="automation-loop-link"
              params={{ name: target.loopName }}
              search={target.workspaceId ? { workspace: target.workspaceId } : {}}
              to="/loops/$name"
            >
              {target.loopName}
            </Link>
          )}
        </b>
      </span>
      <RuleSub>
        {missing
          ? m.automation_this_loop_no_longer_exists({}, { locale })
          : m.automation_starts_a_loop_run_in_workspacelabel_with_these(
              { workspaceLabel },
              { locale }
            )}
      </RuleSub>
      <LoopInputs target={target} />
    </>
  );
}

interface AutomationRuleDoesProps {
  entity: AutomationEntity;
  view: AutomationView;
  loopWorkspaceName: string | null;
  /** The Loop is gone from its project's catalog. */
  loopMissing: boolean;
}

function alwaysOnJobSummary(
  job: Extract<AutomationEntity, { schedule?: unknown }>,
  locale = getLocale()
): string {
  const deliveryLabel =
    job.delivery_mode === "act"
      ? m.automation_jobs_act({}, { locale })
      : job.delivery_mode === "report_always"
        ? m.automation_always_brief({}, { locale })
        : m.automation_quiet_check({}, { locale });
  const requiredCount = job.required_reads?.length ?? 0;
  return [
    deliveryLabel,
    job.respect_quiet_window === false
      ? m.automation_runs_during_quiet_hours({}, { locale })
      : null,
    requiredCount > 0
      ? m.automation_requiredcount_required_value(
          {
            requiredCount,
            value:
              requiredCount === 1
                ? m.automation_read({}, { locale })
                : m.automation_reads({}, { locale }),
          },
          { locale }
        )
      : null,
  ]
    .filter(Boolean)
    .join(" · ");
}

function agentRuleSubtitle(
  view: AutomationView,
  job: Extract<AutomationEntity, { schedule?: unknown }> | null,
  locale = getLocale()
): string {
  if (view.does === "always-on" && job) return alwaysOnJobSummary(job, locale);
  if (view.start !== "schedule") {
    const noun =
      view.start === "webhook"
        ? m.automation_request({}, { locale })
        : m.automation_event({}, { locale });
    return m.automation_the_message_is_filled_in_from_each_noun({ noun }, { locale });
  }
  return m.automation_the_agent_gets_this_message_word_for_word({}, { locale });
}

/**
 * Does splits on the immutable target kind: an agent receives a message, a
 * Loop receives labeled inputs and owns the run from there, and a preserved
 * retired task target stays readable without offering edits or runs.
 */
export function AutomationRuleDoes({
  entity,
  view,
  loopWorkspaceName,
  loopMissing,
}: AutomationRuleDoesProps) {
  const locale = useLocale();

  if (view.does === "retired") {
    return <RetiredTargetDoes entity={entity} retiredNote={view.retiredNote} />;
  }
  const target = projectAutomationTarget(entity);

  if (target.kind === "loop") {
    return <LoopDoes target={target} workspaceName={loopWorkspaceName} missing={loopMissing} />;
  }

  const templated = view.start !== "schedule";
  const alwaysOn = view.does === "always-on";
  const job = isAutomationTrigger(entity) ? null : entity;
  const readBadge = job ? automationReadStatusBadge(job.last_read_status, locale) : null;
  const agentScope = { workspace: entity.workspace_id || null, profile: entity.profile_name };

  return (
    <>
      <span className="flex min-w-0 flex-wrap items-center gap-2">
        <AgentIdentityMark agentScope={agentScope} name={target.agentName} quietIdle size={20} />
        <span className="min-w-0 wrap-anywhere text-form-input text-fg">
          {alwaysOn && job?.delivery_mode !== "act"
            ? m.automation_check_with({}, { locale })
            : m.automation_ask_2({}, { locale })}
          <b className="font-medium text-fg-strong">
            <AgentIdentityLabel agentScope={agentScope} name={target.agentName} />
          </b>
        </span>
        {readBadge ? (
          <Pill data-testid="automation-detail-read-status" size="xs" tone={readBadge.tone}>
            {readBadge.label}
          </Pill>
        ) : null}
      </span>
      <RuleSub>{agentRuleSubtitle(view, job, locale)}</RuleSub>
      {target.prompt.trim() === "" ? null : (
        <PromptPreview prompt={target.prompt} templated={templated} />
      )}
    </>
  );
}
