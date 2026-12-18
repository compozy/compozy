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

const SOURCE_COPY = {
  dynamic: "You created this",
  config: "From configuration files",
  package: "From an installed package",
} as const satisfies Record<AutomationView["source"], string>;

function DetailsSection({
  entity,
  view,
  loopWorkspaceName,
}: {
  entity: AutomationEntity;
  view: AutomationView;
  loopWorkspaceName: string | null;
}) {
  const target = projectAutomationTarget(entity);
  const starts = isAutomationTrigger(entity)
    ? describeTriggerWhen(entity, view.workspaceName ?? null).headline
    : automationStartWord("schedule");
  return (
    <RailSection data-testid="automation-rail-details" icon={Info} title="Details">
      <PropertyRow label="Starts">{starts}</PropertyRow>
      <PropertyRow label="Does">{automationDoesWord(view.does)}</PropertyRow>
      {(view.does === "agent" || view.does === "always-on") && target.kind === "agent" ? (
        <PropertyRow label="Agent">
          <AgentIdentityChip
            name={target.agentName}
            agentScope={{ workspace: entity.workspace_id || null, profile: entity.profile_name }}
          />
        </PropertyRow>
      ) : null}
      {target.kind === "loop" ? (
        <>
          <PropertyRow label="Loop">{target.loopName}</PropertyRow>
          <PropertyRow label="Loop project">{loopWorkspaceName ?? target.workspaceId}</PropertyRow>
        </>
      ) : null}
      <PropertyRow label="Location">{automationLocationLabel(view)}</PropertyRow>
      <PropertyRow label="Source">{SOURCE_COPY[view.source]}</PropertyRow>
    </RailSection>
  );
}

function ScheduleSection({
  job,
  sentenceContext,
  lastRanAt,
}: {
  job: AutomationJob;
  sentenceContext: SentenceContext;
  lastRanAt: string | null;
}) {
  const policy = job.scheduler?.catch_up_policy ?? job.schedule?.catch_up_policy;
  const effectiveZone = job.schedule?.timezone?.trim() || sentenceContext.timeZone?.trim() || "UTC";
  const effectiveContext = job.schedule?.timezone?.trim()
    ? { ...sentenceContext, timeZone: effectiveZone }
    : sentenceContext;
  const readBadge = automationReadStatusBadge(job.last_read_status);
  return (
    <RailSection data-testid="automation-rail-schedule" icon={CalendarClock} title="Schedule">
      <PropertyRow label="Repeats">{describeSchedule(job.schedule, effectiveContext)}</PropertyRow>
      <PropertyRow label="Time zone">{effectiveZone}</PropertyRow>
      {job.expires_at ? (
        <PropertyRow label="Expires">
          <Time iso={job.expires_at} />
        </PropertyRow>
      ) : null}
      {readBadge ? (
        <PropertyRow label="Last read">
          <Pill data-testid="automation-rail-read-status" size="xs" tone={readBadge.tone}>
            {readBadge.label}
          </Pill>
        </PropertyRow>
      ) : null}
      <PropertyRow label="Missed runs">{catchUpPolicyLabel(policy)}</PropertyRow>
      <PropertyRow label="Last run">{lastRanAt ? <Time iso={lastRanAt} /> : "—"}</PropertyRow>
    </RailSection>
  );
}

function PublicLinkSections({ trigger }: { trigger: AutomationTrigger }) {
  const ingress = trigger.ingress;
  const reachability = ingress?.reachability ?? "off";
  const copy = ingressReachabilityCopy(reachability);
  const broken = reachability === "broken";
  const url = ingress?.url?.trim();
  return (
    <>
      <RailSection data-testid="automation-rail-public-link" icon={Globe} title="Public link">
        <PropertyRow label="Status" valueTitle={copy.detail}>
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
        <PropertyRow label="Confirmed">
          {ingress?.confirmed_at ? <Time iso={ingress.confirmed_at} /> : "—"}
        </PropertyRow>
        <PropertyRow label="Public address" mono valueTitle={url}>
          {url || "—"}
        </PropertyRow>
      </RailSection>
      <RailSection data-testid="automation-rail-security" icon={KeyRound} title="Security">
        <PropertyRow label="Signing secret">
          {trigger.webhook_secret_present ? "Set" : "Not set"}
        </PropertyRow>
        {trigger.webhook_id ? (
          <PropertyRow label="Webhook id">
            <MonoId copy copyLabel="Copy webhook id" value={trigger.webhook_id} />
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
          <ScheduleSection job={entity} lastRanAt={lastRanAt} sentenceContext={sentenceContext} />
        )}
        <RailSection
          data-testid="automation-rail-reliability"
          icon={ShieldCheck}
          title="Reliability"
        >
          <PropertyRow label="Retries">{describeRetryPlain(entity.retry)}</PropertyRow>
          <PropertyRow label="Run limit">{describeFireLimit(entity.fire_limit)}</PropertyRow>
        </RailSection>
        <RailSection data-testid="automation-rail-identity" icon={Hash} title="Identity">
          <PropertyRow label="Created">
            <Time iso={entity.created_at} />
          </PropertyRow>
          <PropertyRow label="Id">
            <MonoId copy copyLabel="Copy automation id" value={entity.id} />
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
          Inspect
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
