import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
import { CalendarClock, Globe, Hash, Info, KeyRound, Search, ShieldCheck } from "@compozy/ui/icons";
import type { ComponentProps } from "react";

import { Button, MonoId, Pill, PropertyRow, StatusDot, Time, cn } from "@compozy/ui";

import {
  automationCliHint,
  automationDoesWord,
  automationStartWord,
} from "../../lib/automation-detail";
import { isAutomationTrigger, type AutomationEntity } from "../../lib/automation-entity";
import {
  catchUpPolicyLabel,
  describeFailureLimit,
  describeFireLimit,
  describeRetryPlain,
} from "../../lib/automation-formatters";
import { automationReadStatusBadge } from "../../lib/automation-read-status";
import { describeTriggerWhen } from "../../lib/automation-rule";
import { describeSchedule, type SentenceContext } from "../../lib/automation-sentence";
import { projectAutomationTarget } from "../../lib/automation-target";
import { RailSection } from "./automation-rail-section";
import { automationLocationLabel, type AutomationView } from "../../lib/automation-view";
import type { AutomationJob, AutomationTrigger } from "../../types";
import { ingressReachabilityCopy } from "../../lib/ingress-copy";
import { AgentIdentityChip } from "@/systems/agent/components/agent-identity-mark";

const sourceCopyForLocale = (locale = getLocale()) =>
  ({
    dynamic: m.automation_you_created_this({}, { locale }),
    config: m.automation_from_configuration_files({}, { locale }),
    package: m.automation_from_an_installed_package({}, { locale }),
  }) as const satisfies Record<AutomationView["source"], string>;

function DetailsSection({
  entity,
  view,
  loopWorkspaceName,
}: {
  entity: AutomationEntity;
  view: AutomationView;
  loopWorkspaceName: string | null;
}) {
  const locale = useLocale();

  const target = projectAutomationTarget(entity);
  const starts = isAutomationTrigger(entity)
    ? describeTriggerWhen(entity, view.workspaceName ?? null, locale).headline
    : automationStartWord("schedule", locale);
  return (
    <RailSection
      data-testid="automation-rail-details"
      icon={Info}
      title={m.automation_details({}, { locale })}
    >
      <PropertyRow label={m.automation_starts({}, { locale })}>{starts}</PropertyRow>
      <PropertyRow label={m.automation_does({}, { locale })}>
        {automationDoesWord(view.does, locale)}
      </PropertyRow>
      {(view.does === "agent" || view.does === "always-on") && target.kind === "agent" ? (
        <PropertyRow label={m.automation_agent({}, { locale })}>
          <AgentIdentityChip
            name={target.agentName}
            agentScope={{ workspace: entity.workspace_id || null, profile: entity.profile_name }}
          />
        </PropertyRow>
      ) : null}
      {target.kind === "loop" ? (
        <>
          <PropertyRow label={m.automation_loop({}, { locale })}>{target.loopName}</PropertyRow>
          <PropertyRow label={m.automation_loop_project({}, { locale })}>
            {loopWorkspaceName ?? target.workspaceId}
          </PropertyRow>
        </>
      ) : null}
      <PropertyRow label={m.automation_location({}, { locale })}>
        {automationLocationLabel(view, locale)}
      </PropertyRow>
      <PropertyRow label={m.automation_source({}, { locale })}>
        {sourceCopyForLocale(locale)[view.source]}
      </PropertyRow>
    </RailSection>
  );
}

function ScheduleSection({
  job,
  lastReadStatus,
  sentenceContext,
  lastRanAt,
}: {
  job: AutomationJob;
  lastReadStatus: AutomationView["lastReadStatus"];
  sentenceContext: SentenceContext;
  lastRanAt: string | null;
}) {
  const locale = useLocale();

  const policy = job.scheduler?.catch_up_policy ?? job.schedule?.catch_up_policy;
  const effectiveZone = job.schedule?.timezone?.trim() || sentenceContext.timeZone?.trim() || "UTC";
  const effectiveContext = job.schedule?.timezone?.trim()
    ? { ...sentenceContext, timeZone: effectiveZone }
    : sentenceContext;
  const readBadge = automationReadStatusBadge(lastReadStatus, locale);
  return (
    <RailSection
      data-testid="automation-rail-schedule"
      icon={CalendarClock}
      title={m.automation_schedule({}, { locale })}
    >
      <PropertyRow label={m.automation_repeats({}, { locale })}>
        {describeSchedule(job.schedule, effectiveContext, locale)}
      </PropertyRow>
      <PropertyRow label={m.automation_time_zone({}, { locale })}>{effectiveZone}</PropertyRow>
      {job.expires_at ? (
        <PropertyRow label={m.automation_expires({}, { locale })}>
          <Time iso={job.expires_at} />
        </PropertyRow>
      ) : null}
      {readBadge ? (
        <PropertyRow label={m.automation_last_read({}, { locale })}>
          <Pill data-testid="automation-rail-read-status" size="xs" tone={readBadge.tone}>
            {readBadge.label}
          </Pill>
        </PropertyRow>
      ) : null}
      <PropertyRow label={m.automation_missed_runs({}, { locale })}>
        {catchUpPolicyLabel(policy, locale)}
      </PropertyRow>
      <PropertyRow label={m.automation_last_run({}, { locale })}>
        {lastRanAt ? <Time iso={lastRanAt} /> : "—"}
      </PropertyRow>
    </RailSection>
  );
}

function PublicLinkSections({ trigger }: { trigger: AutomationTrigger }) {
  const locale = useLocale();

  const ingress = trigger.ingress;
  const reachability = ingress?.reachability ?? "off";
  const copy = ingressReachabilityCopy(reachability, locale);
  const broken = reachability === "broken";
  const url = ingress?.url?.trim();
  return (
    <>
      <RailSection
        data-testid="automation-rail-public-link"
        icon={Globe}
        title={m.automation_public_link({}, { locale })}
      >
        <PropertyRow label={m.automation_status({}, { locale })} valueTitle={copy.detail}>
          <StatusDot
            size="sm"
            tone={broken ? "destructive" : reachability === "live" ? "success" : "faint"}
          />
          <span
            className={broken ? "text-destructive" : undefined}
            data-tone={broken ? "destructive" : "neutral"}
          >
            {copy.label}
          </span>
        </PropertyRow>
        <PropertyRow label={m.automation_confirmed({}, { locale })}>
          {ingress?.confirmed_at ? <Time iso={ingress.confirmed_at} /> : "—"}
        </PropertyRow>
        <PropertyRow label={m.automation_public_address({}, { locale })} mono valueTitle={url}>
          {url || "—"}
        </PropertyRow>
      </RailSection>
      <RailSection
        data-testid="automation-rail-security"
        icon={KeyRound}
        title={m.automation_security({}, { locale })}
      >
        <PropertyRow label={m.automation_signing_secret({}, { locale })}>
          {trigger.webhook_secret_present
            ? m.automation_set({}, { locale })
            : m.automation_not_set({}, { locale })}
        </PropertyRow>
        {trigger.webhook_id ? (
          <PropertyRow label={m.automation_webhook_id({}, { locale })}>
            <MonoId
              copy
              copyLabel={m.automation_copy_webhook_id({}, { locale })}
              value={trigger.webhook_id}
            />
          </PropertyRow>
        ) : null}
      </RailSection>
    </>
  );
}

interface AutomationRailProps extends Omit<ComponentProps<"aside">, "children"> {
  entity: AutomationEntity;
  view: AutomationView;
  sentenceContext: SentenceContext;
  loopWorkspaceName: string | null;
  lastRanAt: string | null;
  onInspect: () => void;
}

/**
 * The facts rail as one card: what it is, when it runs (or where it can be
 * reached), how hard it tries and who it is — with the machine read one click
 * away in Inspect and the CLI hint beside it.
 */
export function AutomationRail({
  entity,
  view,
  sentenceContext,
  loopWorkspaceName,
  lastRanAt,
  onInspect,
  className,
  ...props
}: AutomationRailProps) {
  const locale = useLocale();

  return (
    <aside
      className={cn("flex flex-col gap-2", className)}
      data-testid="automation-rail"
      {...props}
    >
      <div className="overflow-hidden rounded-lg bg-card shadow-card">
        {isAutomationTrigger(entity) && entity.event === "webhook" ? (
          <PublicLinkSections trigger={entity} />
        ) : null}
        <DetailsSection entity={entity} loopWorkspaceName={loopWorkspaceName} view={view} />
        {isAutomationTrigger(entity) ? null : (
          <ScheduleSection
            job={entity}
            lastReadStatus={view.lastReadStatus}
            lastRanAt={lastRanAt}
            sentenceContext={sentenceContext}
          />
        )}
        <RailSection
          data-testid="automation-rail-reliability"
          icon={ShieldCheck}
          title={m.automation_reliability({}, { locale })}
        >
          <PropertyRow label={m.automation_retries_2({}, { locale })}>
            {describeRetryPlain(entity.retry, locale)}
          </PropertyRow>
          <PropertyRow label={m.automation_run_limit({}, { locale })}>
            {describeFireLimit(entity.fire_limit, locale)}
          </PropertyRow>
          {isAutomationTrigger(entity) ? null : (
            <PropertyRow label={m.automation_failure_limit_pauses({}, { locale })}>
              {describeFailureLimit(entity.failure_limit, locale)}
            </PropertyRow>
          )}
        </RailSection>
        <RailSection
          data-testid="automation-rail-identity"
          icon={Hash}
          title={m.automation_identity({}, { locale })}
        >
          <PropertyRow label={m.automation_created({}, { locale })}>
            <Time iso={entity.created_at} />
          </PropertyRow>
          <PropertyRow label={m.automation_id({}, { locale })}>
            <MonoId
              copy
              copyLabel={m.automation_copy_automation_id({}, { locale })}
              value={entity.id}
            />
          </PropertyRow>
        </RailSection>
      </div>
      <div className="flex items-center justify-between gap-2 px-1 pt-0.5">
        <Button
          data-testid="automation-inspect-btn"
          onClick={onInspect}
          size="xs"
          type="button"
          variant="ghost"
        >
          <Search />
          {m.automation_inspect({}, { locale })}
        </Button>
        <span
          className="min-w-0 wrap-anywhere select-text font-mono text-badge text-subtle"
          data-testid="automation-rail-cli"
        >
          {automationCliHint(entity)}
        </span>
      </div>
    </aside>
  );
}
