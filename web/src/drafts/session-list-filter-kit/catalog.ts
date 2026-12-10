/**
 * The draft's stand-in for the daemon's `listSessions`: it applies the Filter to the fixtures and
 * reads each match's ancestors, as `ancestor_scope=thread` does. The rows then go through the
 * production page reader, which marks ancestor-only rows as list context.
 */
import { sessionCatalogPageRows } from "@/systems/session/lib/session-catalog-ancestors";
import type { SessionListFilterState } from "@/systems/session/lib/session-list-filter";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import type { SessionPayload } from "@/systems/session/types";

import { kindOf, providerOf } from "./fixtures";

export interface RailData {
  active: readonly SessionPayload[];
  archived: readonly SessionPayload[];
  /** Parents outside the archive that hold archived rows. */
  archiveContext: readonly SessionPayload[];
}

function facetHit(values: readonly string[], match: "is" | "is_not", hit: boolean) {
  return values.length === 0 || (match === "is_not" ? !hit : hit);
}

function matches(session: SessionPayload, filters: SessionListFilterState): boolean {
  const kind = kindOf(session);
  if (kind === "automation") return filters.automation;
  const { type, agent, model, project } = filters;
  const wireKind = kind === "always-on" ? "always_on" : kind;
  const provider = providerOf(session);
  const modelId = session.runtime.effective?.model ?? "";
  return (
    (!type || facetHit(type.values, type.match, type.values.includes(wireKind))) &&
    (!agent || facetHit(agent.values, agent.match, agent.values.includes(session.agent_name))) &&
    (!model ||
      facetHit(
        model.values,
        model.match,
        model.values.includes(`${provider}/*`) || model.values.includes(`${provider}/${modelId}`)
      )) &&
    (!project ||
      facetHit(project.values, project.match, project.values.includes(session.workspace_id ?? "")))
  );
}

/** One page of the list: its matching rows and the ancestors that hold them. */
export function listRows(
  data: RailData,
  shelf: SessionListShelf,
  filters: SessionListFilterState
): SessionPayload[] {
  const population = shelf === "archive" ? data.archived : data.active;
  const sessions = population.filter(session => matches(session, filters));
  const byId = new Map(
    [...data.active, ...data.archiveContext, ...population].map(session => [session.id, session])
  );
  const listed = new Set(sessions.map(session => session.id));
  const ancestors = new Map<string, SessionPayload>();
  for (const session of sessions) {
    let parent = byId.get(session.lineage?.parent_session_id ?? "");
    while (parent && !listed.has(parent.id) && !ancestors.has(parent.id)) {
      ancestors.set(parent.id, parent);
      parent = byId.get(parent.lineage?.parent_session_id ?? "");
    }
  }
  return sessionCatalogPageRows({ sessions, ancestors: [...ancestors.values()] });
}
