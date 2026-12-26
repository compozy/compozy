import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useEffect, useEffectEvent } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useStore } from "@xstate/store-react";

import { createStreamEventSource } from "@/lib/ticketed-event-source";
import { createQueryLiveRefreshCoordinator } from "@/lib/query-live-refresh-coordinator";
import { loopsKeys } from "@/systems/loops";
import { notificationKeys } from "@/systems/notifications";
import { PROFILE_AGGREGATE, type ProfileScopeParams } from "@/systems/profiles";

import { buildHomeLogsStreamUrl } from "../adapters/overview-api";
import { isWorkLifecycleEvent } from "../lib/activity-classes";
import { homeActivityEventSchema } from "../lib/home-activity-schema";
import { dashboardKeys } from "../lib/query-keys";
import { HOME_ACTIVITY_LIMIT, homeActivityOptions } from "../lib/query-options";
import { OVERVIEW_REFETCH_INTERVAL } from "../lib/query-policy";
import type { HomeActivityEvent, HomeActivityFilter } from "../types";
import { homeLiveRefreshLogic } from "./home-live-refresh-store";

const PULSE_INVALIDATE_MIN_INTERVAL_MS = 60_000;

interface HomeLiveEventSource {
  close: () => void;
  onmessage: ((event: MessageEvent) => void) | null;
  onerror: ((event: Event) => void) | null;
  onopen: ((event: Event) => void) | null;
}

type HomeLiveEventSourceFactory = (url: string) => HomeLiveEventSource;

interface UseHomeLiveOptions {
  workspaceId?: string;
  /**
   * The lens the home surface is reading. Required rather than defaulted: a
   * stream that guesses its scope would quietly feed one profile's events into
   * another's list.
   */
  scope: ProfileScopeParams;
  enabled?: boolean;
  eventSourceFactory?: HomeLiveEventSourceFactory;
  onError?: (error: unknown) => void;
}

function lensKeyOf(scope: ProfileScopeParams): string {
  return "all_profiles" in scope ? PROFILE_AGGREGATE : scope.profile;
}

/** The exact filter the activity query uses, so the stream writes into the
 * entry the list is reading rather than a sibling of it. */
function activityFilterFor(workspaceId: string, lensKey: string): HomeActivityFilter {
  return {
    workspace_id: workspaceId || undefined,
    ...(lensKey === PROFILE_AGGREGATE ? { all_profiles: true } : { profile: lensKey }),
  };
}

function defaultEventSourceFactory(url: string): HomeLiveEventSource {
  return createStreamEventSource(url, { transport: "websocket" });
}

type QueryClient = ReturnType<typeof useQueryClient>;

function prependHomeActivityEvent(
  queryClient: QueryClient,
  filters: HomeActivityFilter,
  event: HomeActivityEvent
) {
  const key = homeActivityOptions(filters).queryKey;
  queryClient.setQueryData<HomeActivityEvent[]>(key, current => {
    if (!current) {
      return current;
    }
    if (current.some(existing => existing.id === event.id)) {
      return current;
    }
    return [event, ...current].slice(0, HOME_ACTIVITY_LIMIT);
  });
}

function invalidateWorkAggregates(
  coordinator: ReturnType<typeof createQueryLiveRefreshCoordinator>
): void {
  coordinator.refresh(dashboardKeys.overviewRoot());
  coordinator.refresh(dashboardKeys.summariesRoot());
  coordinator.refresh(dashboardKeys.attentionNodesRoot());
  coordinator.refresh(loopsKeys.runsRoot());
  coordinator.refresh(loopsKeys.requestsRoot());
  coordinator.refresh(notificationKeys.attentionRoot());
}

/**
 * One logs EventSource keeps the home dashboard live: every event lands in the
 * activity cache; session and Loop lifecycle events refresh attention, run, and
 * outcome aggregates immediately, coalescing in-flight changes per query into
 * one trailing read; everything else refreshes the overview at most once per
 * minute (the pulse heatmap moves slowly by design). The stream starts at its
 * newest event, so each open reads the list again for the events before it, and
 * a reconnect also reads the aggregates.
 */
export function useHomeLive({
  workspaceId = "",
  scope,
  enabled = true,
  eventSourceFactory: customEventSourceFactory,
  onError,
}: UseHomeLiveOptions) {
  const queryClient = useQueryClient();
  const lensKey = lensKeyOf(scope);
  const url = buildHomeLogsStreamUrl(workspaceId, scope);
  const refreshStore = useStore(homeLiveRefreshLogic);
  const notifyError = useEffectEvent((error: unknown, fallback: string) => {
    if (onError) {
      onError(error);
      return;
    }
    console.error(fallback, error);
  });

  useEffect(() => {
    if (
      !enabled ||
      typeof window === "undefined" ||
      (!customEventSourceFactory && typeof EventSource === "undefined")
    ) {
      return undefined;
    }

    const source = (customEventSourceFactory ?? defaultEventSourceFactory)(url);
    const coordinator = createQueryLiveRefreshCoordinator(queryClient, OVERVIEW_REFETCH_INTERVAL);
    let active = true;
    let opened = false;
    const activityFilter = activityFilterFor(workspaceId, lensKey);
    // The url identifies workspace and lens together, so a frame still in flight
    // from the source a switch just replaced is fenced out by its own scope.
    refreshStore.trigger.scopeActivated({ scope: url });

    source.onopen = () => {
      if (!active) return;
      coordinator.refresh(homeActivityOptions(activityFilter).queryKey);
      if (opened) invalidateWorkAggregates(coordinator);
      opened = true;
    };
    source.onmessage = (event: MessageEvent) => {
      if (!active || typeof event.data !== "string") {
        return;
      }
      try {
        const payload = JSON.parse(event.data) as HomeActivityEvent;
        const validation = homeActivityEventSchema.safeParse(payload);
        if (!validation.success) {
          notifyError(validation.error, "Rejected malformed home activity stream payload");
          return;
        }
        prependHomeActivityEvent(queryClient, activityFilter, payload);
        refreshStore.trigger.activityReceived({
          at: Date.now(),
          invalidateOverview: () => coordinator.refresh(dashboardKeys.overviewRoot()),
          invalidateWorkAggregates: () => invalidateWorkAggregates(coordinator),
          lifecycle: isWorkLifecycleEvent(payload),
          minimumIntervalMs: PULSE_INVALIDATE_MIN_INTERVAL_MS,
          scope: url,
        });
      } catch (error) {
        notifyError(error, "Failed to parse home activity stream payload");
      }
    };
    source.onerror = (event: Event) => {
      notifyError(event, m.dashboard_home_activity_stream_failed({}, { locale: getLocale() }));
    };

    return () => {
      active = false;
      source.onopen = null;
      source.onmessage = null;
      source.onerror = null;
      source.close();
      refreshStore.trigger.scopeDeactivated({ scope: url });
    };
    // `url` is the stream's identity: changing lens or workspace rebuilds it,
    // which tears the previous source down before the next one opens.
  }, [customEventSourceFactory, enabled, lensKey, queryClient, refreshStore, url, workspaceId]);
}

export type { HomeLiveEventSource, HomeLiveEventSourceFactory, UseHomeLiveOptions };
