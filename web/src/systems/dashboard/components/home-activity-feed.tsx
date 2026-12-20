import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { AlertTriangle, ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  Empty,
  Eyebrow,
  Panel,
  Pill,
  Section,
  SkeletonRegion,
  Time,
} from "@compozy/ui";

import { homeActivityTone, isQuietActivityEvent } from "../lib/activity-classes";
import type { HomeActivityEvent, HomeSurfaceStatus } from "../types";
import { HOME_ACTIVITY_ROW_CLASS } from "./home-zone-shape";
import { HomeActivityFeedSkeleton } from "./home-zone-skeletons";
import { AgentIdentityLabel } from "@/systems/agent/components/agent-identity-mark";

export interface HomeActivityFeedProps {
  events: HomeActivityEvent[];
  status?: HomeSurfaceStatus;
  errorMessage?: string | null;
  /** Opens the Activity page; absent where there is nowhere to go. */
  onOpenAll?: () => void;
}

const LOUD_EVENT_LIMIT = 8;
const RECENT_WINDOW_MS = 60 * 60 * 1000;

// The separator marks the first loud event older than the recent window. It only
// reads "Earlier today" when that event is still on the local calendar day.
function earlierSeparatorLabel(
  timestamp: string | undefined,
  locale: Locale = getLocale()
): string {
  const at = Date.parse(timestamp ?? "");
  if (Number.isNaN(at)) {
    return m.dashboard_earlier({}, { locale });
  }
  const startOfToday = new Date();
  startOfToday.setHours(0, 0, 0, 0);
  return at < startOfToday.getTime()
    ? m.dashboard_earlier({}, { locale })
    : m.dashboard_earlier_today({}, { locale });
}

function partitionActivity(events: HomeActivityEvent[]): {
  loud: HomeActivityEvent[];
  quiet: HomeActivityEvent[];
} {
  const loud: HomeActivityEvent[] = [];
  const quiet: HomeActivityEvent[] = [];
  for (const event of events) {
    (isQuietActivityEvent(event) ? quiet : loud).push(event);
  }
  return { loud, quiet };
}

function eventTitle(event: HomeActivityEvent): string {
  const summary = event.summary?.trim();
  if (summary) {
    return summary;
  }
  return event.type;
}

function toneFor(event: HomeActivityEvent) {
  const tone = homeActivityTone(event);
  return tone === "neutral" ? undefined : tone;
}

function ActivityRow({ event, quiet }: { event: HomeActivityEvent; quiet?: boolean }) {
  const tone = toneFor(event);
  return (
    <div className={HOME_ACTIVITY_ROW_CLASS} data-slot="home-activity-row">
      <span className="mt-1.5 flex justify-center">
        {tone ? (
          <Pill.Dot tone={tone} />
        ) : (
          <span aria-hidden="true" className="size-1.5 rounded-full bg-faint" />
        )}
      </span>
      <span
        className={
          quiet
            ? "min-w-0 wrap-anywhere text-small-body text-muted-foreground"
            : "min-w-0 wrap-anywhere text-small-body font-medium text-fg-strong"
        }
      >
        {event.agent_name ? (
          <span className="font-medium">
            <AgentIdentityLabel
              agentScope={{ workspace: event.workspace_id || null, profile: event.profile_name }}
              name={event.agent_name}
            />
          </span>
        ) : null}
        {event.agent_name ? " · " : ""}
        <span className={quiet ? undefined : "font-normal text-muted-foreground"}>
          {eventTitle(event)}
        </span>
      </span>
      <span className="text-eyebrow tabular-nums text-subtle">
        <Time iso={event.timestamp} />
      </span>
    </div>
  );
}

/**
 * Zone 5b — the recent event stream. Lifecycle events stay loud; per-call tool
 * traffic and config reads fold behind an explicit disclosure so the feed
 * stays honest without shouting.
 */
export function HomeActivityFeed({
  events,
  status = "ready",
  errorMessage,
  onOpenAll,
}: HomeActivityFeedProps) {
  const locale = useLocale();

  const { loud, quiet } = partitionActivity(events);
  const loudVisible = loud.slice(0, LOUD_EVENT_LIMIT);

  const [now] = useState(Date.now);
  const separatorIndex = loudVisible.findIndex(event => {
    const at = Date.parse(event.timestamp);
    return !Number.isNaN(at) && now - at > RECENT_WINDOW_MS;
  });
  const separatorLabel = earlierSeparatorLabel(loudVisible[separatorIndex]?.timestamp, locale);

  // The feed has not answered yet: its loading shape, never "no recent activity".
  if (status === "loading" && events.length === 0) {
    return (
      <SkeletonRegion label={m.dashboard_loading_activity({}, { locale })}>
        <HomeActivityFeedSkeleton />
      </SkeletonRegion>
    );
  }

  return (
    <Section
      bodyClassName="flex flex-1 flex-col"
      className="flex min-h-full flex-col"
      data-slot="home-activity"
      label={m.dashboard_activity({}, { locale })}
      right={
        onOpenAll ? (
          <Button onClick={onOpenAll} size="sm" type="button" variant="ghost">
            {m.dashboard_see_everything({}, { locale })}
          </Button>
        ) : undefined
      }
    >
      <Panel bodyClassName="flex flex-1 flex-col p-0" className="flex-1 overflow-hidden">
        {status === "error" ? (
          <Empty
            description={errorMessage ?? m.dashboard_try_again_in_a_moment({}, { locale })}
            icon={AlertTriangle}
            title={m.dashboard_couldnt_load_activity({}, { locale })}
          />
        ) : loudVisible.length === 0 && quiet.length === 0 ? (
          <Empty
            description={m.dashboard_events_land_here_as_agents_work({}, { locale })}
            title={m.dashboard_no_recent_activity({}, { locale })}
          />
        ) : (
          <div className="flex flex-1 flex-col divide-y divide-line-soft">
            {loudVisible.map((event, index) => (
              <div key={event.id}>
                {index === separatorIndex && index > 0 ? (
                  <div className="flex items-center gap-2.5 border-b border-line-soft px-4 py-1.5">
                    <Eyebrow className="text-faint">{separatorLabel}</Eyebrow>
                    <span aria-hidden="true" className="h-px flex-1 bg-line-soft" />
                  </div>
                ) : null}
                <ActivityRow event={event} />
              </div>
            ))}
            {quiet.length > 0 ? (
              <Collapsible>
                <CollapsibleTrigger className="group flex w-full items-center gap-2 px-4 py-2.5 text-start text-small-body text-subtle transition-colors duration-base hover:bg-surface-2 hover:text-muted-foreground focus-visible:shadow-focus-inset focus-visible:outline-none">
                  <ChevronRight
                    aria-hidden="true"
                    className="size-3.5 shrink-0 text-subtle app-motion-safe:transition-transform duration-base rtl:rotate-180 group-data-[panel-open]:rotate-90 rtl:group-data-[panel-open]:rotate-90"
                  />
                  {quiet.length === 1
                    ? m.dashboard_one_quiet({}, { locale })
                    : m.dashboard_many_quiet(
                        { count: quiet.length.toLocaleString(locale) },
                        { locale }
                      )}
                  {m.dashboard_tool_calls_and_config_reads({}, { locale })}
                </CollapsibleTrigger>
                <CollapsibleContent>
                  <div className="divide-y divide-line-soft border-t border-line-soft">
                    {quiet.map(event => (
                      <ActivityRow event={event} key={event.id} quiet />
                    ))}
                  </div>
                </CollapsibleContent>
              </Collapsible>
            ) : null}
          </div>
        )}
      </Panel>
    </Section>
  );
}
