import { parseStreamPayload } from "@compozy/client-core";

import type {
  FacetQuery,
  SessionListChange,
  SessionListOptions,
  SessionListOrder,
  SessionListQuery,
} from "./sessions";

type QueryParams = Record<string, string | readonly string[]>;

const LIST_PAGE_LIMIT = 50;

/** A request of a subagent, or of a session that is set aside for later, also needs an answer. */
const WAITING_FILTER = {
  badge: "waiting-for-auth,waiting-for-input",
  subagents: "include",
  later: "include",
};

/** What the desktop list shows: child sessions with their parents, and no automation runs. */
const CATALOG_FILTER = {
  subagents: "exclude",
  exclude_automation: "true",
  include_ancestors: "true",
};

/** The badges of the sessions that need the user or work now. */
const ACTIVE_BADGES = "needs-attention,waiting-for-auth,waiting-for-input,failed,running";

/** The main sessions of the always-on agents, as the shelf of the desktop asks for them. */
const ALWAYS_ON_FILTER = { kind: "always_on", exclude_instance_main: "false" };

function facetParams(name: string, matchName: string, facet: FacetQuery | undefined): QueryParams {
  if (!facet?.values.length) return {};
  return {
    [name]: facet.values,
    ...(facet.match === "is_not" ? { [matchName]: "is_not" } : {}),
  };
}

function queryParams(query: SessionListQuery): QueryParams {
  const { text, labelIds, excludedLabelIds, withoutLabelGroupIds } = query;
  return {
    // Words also find archived sessions and sessions in Later, as on the desktop.
    ...(text ? { q: text, archive: "include", later: "include" } : {}),
    ...facetParams("workspace_ids", "workspace_match", query.projects),
    ...facetParams("kind", "kind_match", query.kinds),
    ...facetParams("agents", "agents_match", query.agents),
    ...facetParams("model", "model_match", query.models),
    ...(labelIds?.length ? { label: labelIds } : {}),
    ...(excludedLabelIds?.length ? { exclude_label: excludedLabelIds } : {}),
    ...(withoutLabelGroupIds?.length ? { without_label_group: withoutLabelGroupIds } : {}),
    ...(query.unlabeled ? { unlabeled: "true" } : {}),
    // Words find a subagent by its name, and the type decides about subagents by itself.
    ...(text || query.kinds?.values.length ? { subagents: "include" } : {}),
    ...(query.automation ? { exclude_automation: "false" } : {}),
    // A match keeps its parents, whatever their own state.
    ancestor_scope: "thread",
  };
}

function orderParams(order: SessionListOrder | undefined): QueryParams {
  if (!order) return { sort: "attention" };
  return "sort" in order
    ? { sort: order.sort }
    : { sort: "label", label_sort_group: order.labelGroupId };
}

/** The parameters of one page of `GET /api/sessions`. */
export function sessionListParams(options: SessionListOptions): QueryParams {
  const { cursor, limit = LIST_PAGE_LIMIT, waiting, pinned, active, alwaysOn } = options;
  return {
    all_workspaces: "true",
    // The computer filters by profile, so the pages and the counts have only its sessions.
    ...(options.profile ? { profile: options.profile } : { all_profiles: "true" }),
    ...orderParams(options.order),
    skip_total: "true",
    include_labels: "true",
    ...(waiting ? WAITING_FILTER : CATALOG_FILTER),
    ...(pinned ? { pinned: "only" } : {}),
    ...(active ? { badge: ACTIVE_BADGES } : {}),
    ...(alwaysOn ? ALWAYS_ON_FILTER : {}),
    ...(options.query ? queryParams(options.query) : {}),
    limit: String(limit),
    ...(cursor ? { cursor } : {}),
  };
}

/** Catalog events that change a list row. Notices of other features do not. */
const LIST_EVENTS = new Set(["session_catalog_changed", "session_attention_changed"]);
/** An always-on agent paused, woke up, or has another number of proposals. */
const ALWAYS_ON_EVENT = "agent_instance.updated";
/** The kind of a change that only concerns the named session. An attention event has no kind. */
const SESSION_CHANGE_KIND = "upserted";

interface CatalogChange {
  kind?: string;
  session_id?: string;
  source_session_id?: string;
  /** A computer with an earlier release does not send it. */
  activity_only?: boolean;
}

/** What one event of the catalog stream says about the list. Null when it changes no row. */
export function sessionListChange({
  event,
  data,
}: {
  event: string;
  data: string;
}): { value: SessionListChange } | null {
  if (event === ALWAYS_ON_EVENT) {
    const main = parseStreamPayload<{ main_session_id?: string }>(data)?.main_session_id;
    return main ? { value: { sessionIds: [main], alwaysOn: true } } : null;
  }
  if (!LIST_EVENTS.has(event)) return null;
  const change = parseStreamPayload<CatalogChange>(data);
  // A change of the label catalog or of the folders names no session.
  const sessionIds = [change?.session_id, change?.source_session_id].flatMap(id =>
    id ? [id] : []
  );
  const kind = change?.kind ?? SESSION_CHANGE_KIND;
  return {
    value: {
      sessionIds,
      ...(kind !== SESSION_CHANGE_KIND ? { wholeList: true } : {}),
      ...(change?.activity_only ? { activityOnly: true } : {}),
    },
  };
}
