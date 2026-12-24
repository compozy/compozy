import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S7's right column: what happens next, how today went, and Try it now. */
import { Check, MessageCircle, Moon, Play, TriangleAlert, X } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  CommandEmpty,
  CommandItem,
  CommandList,
  CommandSelect,
  CommandSelectGroup,
  CommandSelectShell,
  CommandSelectTrigger,
  Eyebrow,
  Pill,
  Spinner,
  Timeline,
  TimelineEvent,
} from "@compozy/ui";

import { FailedSources, ProposalCaseLinks, QuietError, QuietGroupRow } from "@/systems/cases";

import type { CheckInsEditorModel } from "../../hooks/use-check-ins-editor";
import type { TryCheck } from "../../hooks/use-agent-instance-checks";
import { gapLabel } from "../../lib/agent-check-in-activity";
import {
  checkInSourceOutcome,
  checkInSourceTitle,
  type CheckInSource,
} from "../../lib/agent-check-in-sources";
import { dayCells, type NextCheckIn } from "../../lib/agent-check-in-form";
import { agentScopeLabel } from "../../lib/agent-instance";
import type {
  AgentHeartbeatSourceCatalog,
  AgentInstancePayload,
  AgentInstanceSourceOutcome,
} from "../../types";
import { CheckInHistoryToolCalls } from "../check-in-tool-calls";
import { CheckInSourceStatus } from "./check-in-source-row";
import { DayStrip, DayStripKey, EditorCard } from "./rich-controls";

function PlacePicker({
  place,
  places,
  onChange,
}: {
  place: AgentInstancePayload;
  places: readonly AgentInstancePayload[];
  onChange: (next: string) => void;
}) {
  const locale = useLocale();

  const [open, setOpen] = useState(false);
  return (
    <CommandSelect onOpenChange={setOpen} open={open}>
      <CommandSelectTrigger
        aria-label={m.agent_editors_project({}, { locale })}
        className="h-7 w-auto max-w-44 gap-1 border-0 bg-transparent px-2 hover:bg-hover"
        label={agentScopeLabel(place.scope, locale)}
        selected
      />
      <CommandSelectShell
        align="end"
        inputPlaceholder={m.agent_editors_find_a_project({}, { locale })}
      >
        <CommandList>
          <CommandEmpty>{m.agent_editors_no_project_found({}, { locale })}</CommandEmpty>
          <CommandSelectGroup>
            {places.map(item => (
              <CommandItem
                key={item.id}
                onSelect={() => {
                  onChange(item.id);
                  setOpen(false);
                }}
                value={agentScopeLabel(item.scope, locale)}
              >
                {agentScopeLabel(item.scope, locale)}
              </CommandItem>
            ))}
          </CommandSelectGroup>
        </CommandList>
      </CommandSelectShell>
    </CommandSelect>
  );
}

function Banner({ children, onClose }: { children: React.ReactNode; onClose: () => void }) {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-2 rounded-md bg-sunken p-3 text-small-body text-fg-2">
      {children}
      <Button
        aria-label={m.agent_editors_close({}, { locale })}
        onClick={onClose}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <X aria-hidden="true" />
      </Button>
    </div>
  );
}

function thingsHeading(count: number, locale: Locale = getLocale()) {
  if (count === 0) return m.agent_editors_nothing_to_look_into_right_now({}, { locale });
  return (
    count === 1 ? m.agent_editors_would_check_count_one : m.agent_editors_would_check_count_many
  )({ count: count.toLocaleString(locale) }, { locale });
}

/** S5: what each source's read returned, in the same words as its row. */
function TrySources({
  outcomes,
  sources,
  catalog,
}: {
  outcomes: readonly AgentInstanceSourceOutcome[];
  sources: readonly CheckInSource[];
  catalog: AgentHeartbeatSourceCatalog | null;
}) {
  const locale = useLocale();

  if (outcomes.length === 0) return null;
  return (
    <ul aria-label={m.agent_editors_sources({}, { locale })} className="flex flex-col gap-1">
      {outcomes.map(outcome => {
        const source = sources.find(item => item.id === outcome.id) ?? { id: outcome.id };
        return (
          <li className="flex items-center justify-between gap-2" key={outcome.id}>
            <span className="min-w-0 truncate text-small-body text-fg-2">
              {checkInSourceTitle(source, catalog)}
            </span>
            <CheckInSourceStatus status={checkInSourceOutcome(source, outcome, locale)} />
          </li>
        );
      })}
    </ul>
  );
}

function TryResult({
  state,
  sources,
  catalog,
  onRunForReal,
  onClose,
}: {
  state: Exclude<TryCheck, { phase: "idle" }>;
  sources: readonly CheckInSource[];
  catalog: AgentHeartbeatSourceCatalog | null;
  onRunForReal: () => void;
  onClose: () => void;
}) {
  const locale = useLocale();

  if (state.phase === "running") {
    return (
      <div
        className="flex items-center gap-2 rounded-md bg-sunken p-3 text-small-body text-muted-foreground"
        role="status"
      >
        <Spinner className="size-3.5" />
        {m.agent_editors_looking_around({}, { locale })}
      </div>
    );
  }
  if (state.phase === "unavailable") {
    return (
      <Banner onClose={onClose}>
        <span className="min-w-0 flex-1">
          {m.agent_editors_this_cant_run_here_yet({}, { locale })}
        </span>
      </Banner>
    );
  }
  if (state.phase === "stopped") {
    return (
      <div className="flex flex-col gap-2">
        <Banner onClose={onClose}>
          <span className="min-w-0 flex-1">{state.sentence}</span>
        </Banner>
        <TrySources catalog={catalog} outcomes={state.sources ?? []} sources={sources} />
      </div>
    );
  }
  if (state.phase === "sent") {
    return (
      <Banner onClose={onClose}>
        <Check aria-hidden="true" className="size-3.5 shrink-0 text-success" />
        <span className="min-w-0 flex-1">{state.sentence}</span>
      </Banner>
    );
  }
  return (
    <div className="flex flex-col gap-3 rounded-md bg-sunken p-3">
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 text-small-body font-medium text-fg">
          {thingsHeading(state.digest.length, locale)}
        </span>
        <Button
          aria-label={m.agent_editors_close({}, { locale })}
          onClick={onClose}
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" />
        </Button>
      </div>
      <TrySources catalog={catalog} outcomes={state.sources} sources={sources} />
      {state.digest.length > 0 ? (
        <ul className="flex list-disc flex-col gap-1 ps-4 text-small-body text-fg-2">
          {state.digest.map(item => (
            <li key={item.key}>{item.summary}</li>
          ))}
        </ul>
      ) : null}
      <p className="text-eyebrow text-subtle">
        {m.agent_editors_that_was_only_a_try_nothing_was_sent({}, { locale })}
      </p>
      <Button onClick={onRunForReal} size="sm" type="button" variant="secondary">
        {m.agent_editors_run_it_for_real({}, { locale })}
      </Button>
    </div>
  );
}

function stoppedReason(
  { standing, failedInARow, pauseCopy, instance }: CheckInsEditorModel,
  locale: Locale = getLocale()
) {
  if (standing === "failed") {
    const count =
      failedInARow > 0
        ? m.agent_editors_failed_in_a_row_heartbeats({ failed_in_a_row: failedInARow }, { locale })
        : m.agent_editors_too_many_heartbeats({}, { locale });
    return m.agent_editors_count_in_a_row_failed_so_it_stopped({ count }, { locale });
  }
  const manual = m.agent_editors_you_paused_it_it_waits_until_you_start({}, { locale });
  return instance?.pause_reason === "manual" ? manual : (pauseCopy ?? manual);
}

function StoppedStatement({ model }: { model: CheckInsEditorModel }) {
  const locale = useLocale();

  const failed = model.standing === "failed";
  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-0.5">
        <span className="text-display-2xl font-medium text-fg">
          {failed
            ? m.agent_editors_stopped({}, { locale })
            : m.agent_editors_paused({}, { locale })}
        </span>
        <span className="text-small-body text-muted-foreground">
          {stoppedReason(model, locale)}
        </span>
      </div>
      <Button
        className="self-start"
        disabled={model.resumeBlocked}
        onClick={model.resume}
        size="sm"
        type="button"
      >
        {failed
          ? m.agent_editors_start_again({}, { locale })
          : m.agent_editors_resume({}, { locale })}
      </Button>
    </div>
  );
}

function StandingStatement({
  model,
  next,
}: {
  model: CheckInsEditorModel;
  next: NextCheckIn | null;
}) {
  const locale = useLocale();

  if (model.standing === "paused" || model.standing === "failed") {
    return <StoppedStatement model={model} />;
  }
  return (
    <div className="flex flex-col gap-0.5">
      <span className="text-display-2xl font-medium text-fg tabular-nums">
        {next
          ? m.agent_editors_day_at_time({ day: next.day, time: next.time }, { locale })
          : m.agent_editors_none_planned({}, { locale })}
      </span>
      <span className="text-small-body text-muted-foreground">
        {next
          ? (next.distance ?? m.agent_editors_when_its_hours_start({}, { locale }))
          : m.agent_editors_heartbeat_is_off({}, { locale })}
      </span>
    </div>
  );
}

export function NextCard({ model }: { model: CheckInsEditorModel }) {
  const locale = useLocale();

  const { standing, settings, next, activity, nowHour, instance, places, tryCheck } = model;
  const running = standing === "running" || standing === "slowed";
  const past = activity?.past ?? [];
  const { cells, done, total } = dayCells(settings, past, nowHour, running);
  const told = past.filter(item => item.cell === "told").length;
  return (
    <EditorCard className="gap-5">
      <div className="-my-1 flex items-center justify-between gap-2">
        <Eyebrow>
          {running
            ? m.agent_editors_next_heartbeat({}, { locale })
            : m.agent_editors_heartbeat({}, { locale })}
        </Eyebrow>
        {instance ? (
          <PlacePicker onChange={model.setPlace} place={instance} places={places} />
        ) : null}
      </div>
      <StandingStatement model={model} next={running ? next : null} />
      {model.slowedBy !== null ? (
        <p className="flex gap-2 rounded-md bg-sunken p-3 text-small-body text-fg-2">
          <Moon aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-muted-foreground" />
          {m.agent_editors_nothing_has_changed_for_a_while_so_its(
            { gap_label: String(gapLabel(model.slowedBy, locale)) },
            { locale }
          )}
        </p>
      ) : null}
      <div className="flex flex-col gap-2.5">
        <div className="flex items-baseline justify-between gap-2 text-small-body text-muted-foreground tabular-nums">
          <span>
            <span className="font-medium text-fg">{done}</span>
            {m.agent_editors_of({}, { locale })}
            {total}
            {m.agent_editors_today({}, { locale })}
          </span>
          {told > 0 ? (
            <span>
              {told}
              {m.agent_editors_worth_telling_you({}, { locale })}
            </span>
          ) : null}
        </div>
        <DayStrip
          cells={cells}
          label={m.agent_editors_done_of_total_heartbeats_done_today({ done, total }, { locale })}
        />
        <div className="flex flex-wrap gap-x-3 gap-y-1">
          {standing === "failed" ? (
            <DayStripKey cell="failed">{m.agent_editors_failed({}, { locale })}</DayStripKey>
          ) : (
            <>
              <DayStripKey cell="quiet">{m.agent_editors_all_quiet({}, { locale })}</DayStripKey>
              <DayStripKey cell="told">{m.agent_editors_told_you({}, { locale })}</DayStripKey>
              {running ? (
                <DayStripKey cell="next">{m.agent_editors_next_9({}, { locale })}</DayStripKey>
              ) : null}
            </>
          )}
        </div>
      </div>
      {tryCheck.state.phase === "idle" ? (
        <Button
          onClick={() => void tryCheck.tryIt()}
          type="button"
          variant={running ? "default" : "secondary"}
        >
          <Play aria-hidden="true" />
          {m.agent_editors_try_it_now({}, { locale })}
        </Button>
      ) : (
        <TryResult
          catalog={model.catalog}
          onClose={tryCheck.reset}
          onRunForReal={() => void tryCheck.runForReal()}
          sources={settings.sources}
          state={tryCheck.state}
        />
      )}
    </EditorCard>
  );
}

export function RecentCard({
  activity,
  quiet,
  now,
}: {
  activity: CheckInsEditorModel["activity"];
  quiet: CheckInsEditorModel["quiet"];
  now: number;
}) {
  const locale = useLocale();
  // With no instance or no route there is no activity, and nothing to group.
  const read = activity === null ? undefined : quiet.read;
  const groups = read?.groups ?? [];
  const nothing = activity?.recent.length === 0 && groups.length === 0;

  return (
    <EditorCard className="gap-4">
      <h2 className="text-item-title font-medium text-fg">
        {m.agent_editors_today_so_far({}, { locale })}
      </h2>
      {activity === null ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_editors_heartbeats_will_show_up_here_once_they_start({}, { locale })}
        </p>
      ) : null}
      {activity !== null && quiet.failed ? <QuietError onRetry={quiet.retry} /> : null}
      {read ? (
        <FailedSources
          failures={read.source_failures}
          now={now}
          scope={quiet.scope}
          since={quiet.since}
        />
      ) : null}
      {nothing ? (
        <p className="text-small-body text-muted-foreground">
          {m.agent_editors_nothing_yet_today({}, { locale })}
        </p>
      ) : null}
      {activity && activity.recent.length > 0 ? (
        <Timeline ariaLabel={m.agent_editors_recent_heartbeats({}, { locale })}>
          {activity.recent.map(item => (
            <TimelineEvent
              description={item.description}
              icon={item.failed ? TriangleAlert : item.told ? MessageCircle : undefined}
              key={item.key}
              meta={
                item.toolCalls || item.tools || item.cases ? (
                  <>
                    {item.cases ? <ProposalCaseLinks cases={item.cases} /> : null}
                    {item.tools ? <Pill size="xs">{item.tools}</Pill> : null}
                    {item.toolCalls ? <CheckInHistoryToolCalls calls={item.toolCalls} /> : null}
                  </>
                ) : undefined
              }
              time={item.time}
              title={item.title}
              tone={item.failed ? "destructive" : "neutral"}
            />
          ))}
        </Timeline>
      ) : null}
      {groups.length > 0 ? (
        <ul className="m-0 list-none p-0">
          {groups.map(group => (
            <li key={group.id}>
              <QuietGroupRow
                agent={read?.agents.find(
                  agent => agent.agent_instance_id === group.agent_instance_id
                )}
                group={group}
                now={now}
                scope={quiet.scope}
                since={quiet.since}
              />
            </li>
          ))}
        </ul>
      ) : null}
    </EditorCard>
  );
}
