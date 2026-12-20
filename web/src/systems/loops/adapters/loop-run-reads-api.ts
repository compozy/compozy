import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { ProfileScopeParams } from "@/systems/profiles";
import { apiClient, apiRequestFailed, defaultApiErrorMessage } from "@/lib/api-client";

import {
  LoopReadError,
  LoopsApiError,
  normalizeOptionalText,
  reasonEnvelope,
} from "./loops-api-errors";
import { LOOP_ROSTER_STATE_FILTERS, isLoopRosterStateFilter } from "./loop-roster-filters";
import { LOOP_TIMELINE_VIEWS, isLoopTimelineView } from "./loop-timeline-filters";
import type {
  LoopBriefing,
  LoopRosterFilter,
  LoopRunRosterPage,
  LoopTimelineFilter,
  LoopTimelinePage,
} from "../types";

type LoopRosterRequestFilter = Omit<LoopRosterFilter, "state"> & { state?: string | null };
type LoopTimelineRequestFilter = Omit<LoopTimelineFilter, "view"> & { view?: string | null };

/**
 * The run read layer: three computed projections over one source (ADR-005).
 *
 * `briefing` is the page's verdict — served, never re-derived here (Safety
 * Invariant 12). `nodes` is the complete node × round roster, including healthy
 * nodes the lifecycle projection deliberately skips. `timeline` is the durable
 * story: its first page is the newest window and carries `head_seq`, which is
 * the fence the live SSE stream resumes from.
 */

/**
 * The one allowlist, applied rather than merely cited.
 *
 * `pending` is an output state, never a filter value, so asking for it earns a
 * `400 invalid_node_state` (peer review B-007, UT-050). The daemon stays the
 * authority — its refusal carries the allowed set and reaches the UI as
 * `LoopReadError.allowedStates` — but sending a value we already know it
 * rejects spends a round trip to learn something this list already knows.
 * `LOOP_ROSTER_STATE_FILTERS` is that list, and it is the same one the MSW
 * resolvers validate against, so the two cannot drift.
 */
function rosterStateFilter(value?: string | null): LoopRosterFilter["state"] {
  const state = normalizeOptionalText(value);
  if (state === undefined) return undefined;
  if (!isLoopRosterStateFilter(state)) {
    throw new LoopReadError(
      m.loops_unsupported_roster_state_filter_state({ state }, { locale: getLocale() }),
      400,
      "invalid_node_state",
      {
        allowed: LOOP_ROSTER_STATE_FILTERS.join(","),
      }
    );
  }
  return state;
}

function timelineViewFilter(value?: string | null): LoopTimelineFilter["view"] {
  const view = normalizeOptionalText(value);
  if (view === undefined) return undefined;
  if (!isLoopTimelineView(view)) {
    throw new LoopReadError(
      m.loops_unsupported_timeline_view_filter_view({ view }, { locale: getLocale() }),
      400,
      "invalid_request",
      {
        allowed: LOOP_TIMELINE_VIEWS.join(","),
      }
    );
  }
  return view;
}

const briefingFailedForLocale = (locale = getLocale()) =>
  m.loops_failed_to_read_this_runs_status({}, { locale });
const rosterFailedForLocale = (locale = getLocale()) =>
  m.loops_failed_to_read_this_runs_steps({}, { locale });
const timelineFailedForLocale = (locale = getLocale()) =>
  m.loops_failed_to_read_this_runs_story({}, { locale });

/**
 * Every read rejection the daemon can structure, kept structured.
 *
 * `respondLoopRunReadError` answers with `{error, code, details}` for all four
 * of its named refusals — including the 404, whose `details.run_id` names the
 * run that was missed. Collapsing that into a prose-only error would throw away
 * the `allowed` state list and the stale-cursor signal the story recovers from,
 * so the code path is the same for every status: parse once, keep the type.
 */
function readError(fallback: string, response: Response, error: unknown): LoopsApiError {
  const message =
    response.status === 404
      ? m.loops_loop_run_not_found({}, { locale: getLocale() })
      : defaultApiErrorMessage(fallback, response, error);
  const { code, details } = reasonEnvelope(error);
  if (code !== "") {
    return new LoopReadError(message, response.status, code, details);
  }
  return new LoopsApiError(message, response.status);
}

/**
 * A read that answered 2xx with no body is still a failed read, and it has to
 * arrive as a `LoopsApiError` like every other one — a bare `Error` would escape
 * the adapters' typed-error boundary and reach the hooks unclassifiable.
 */
function readData<T>(data: T | undefined, response: Response, fallback: string): T {
  if (data === undefined) {
    throw new LoopsApiError(
      m.loops_fallback_empty_response_status(
        { fallback, status: response.status },
        { locale: getLocale() }
      ),
      response.status
    );
  }
  return data;
}

export async function getLoopRunBriefing(
  workspaceId: string,
  runId: string,
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopBriefing> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/briefing",
    {
      params: { path: { workspace_id: workspaceId, run_id: runId }, query: scope },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw readError(briefingFailedForLocale(), response, error);
  }

  return readData(data, response, briefingFailedForLocale());
}

export async function getLoopRunRoster(
  workspaceId: string,
  runId: string,
  filters: LoopRosterRequestFilter = {},
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopRunRosterPage> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/nodes",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId },
        query: {
          ...scope,
          state: rosterStateFilter(filters.state),
          generation: filters.generation,
          cursor: normalizeOptionalText(filters.cursor),
          limit: filters.limit,
        },
      },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw readError(rosterFailedForLocale(), response, error);
  }

  return readData(data, response, rosterFailedForLocale());
}

export async function getLoopRunTimeline(
  workspaceId: string,
  runId: string,
  filters: LoopTimelineRequestFilter = {},
  signal?: AbortSignal,
  scope: ProfileScopeParams = { profile: "default" }
): Promise<LoopTimelinePage> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/loop-runs/{run_id}/timeline",
    {
      params: {
        path: { workspace_id: workspaceId, run_id: runId },
        query: {
          ...scope,
          view: timelineViewFilter(filters.view),
          // Backward paging is the opaque cursor only; it binds
          // {run, view, fixed head, before} so appends never shift a page set.
          cursor: normalizeOptionalText(filters.cursor),
          limit: filters.limit,
          after_sequence: filters.after_sequence,
        },
      },
      signal,
    }
  );

  if (apiRequestFailed(response, error)) {
    throw readError(timelineFailedForLocale(), response, error);
  }

  return readData(data, response, timelineFailedForLocale());
}
