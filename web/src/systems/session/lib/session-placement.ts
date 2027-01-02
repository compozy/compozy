import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";

import { placementReasonText } from "@/systems/computers/lib/placement-reason";

import type { SessionPayload } from "../types";

const SHORT_COMMIT_LENGTH = 7;

export interface SessionPlacementView {
  label: string;
  reason: string;
  /** The starting commit and the fetch warning. Null without both. */
  details: string | null;
  /** The full starting commit. */
  detailsTitle: string | undefined;
}

/**
 * Why Auto selected the computer of this session. The daemon stores the reason at the create, so it
 * does not change with the load. Null for a session that Auto did not place.
 */
export function sessionPlacementView(
  placement: SessionPayload["placement"],
  locale: Locale
): SessionPlacementView | null {
  if (!placement) return null;
  const details: string[] = [];
  if (placement.starting_commit) {
    const commit = placement.starting_commit.slice(0, SHORT_COMMIT_LENGTH);
    details.push(m.session_inspector_starting_commit({ commit }, { locale }));
  }
  if (placement.fetch_warning) details.push(m.session_inspector_fetch_warning({}, { locale }));
  return {
    label: m.session_inspector_runs_here_because({}, { locale }),
    reason: placementReasonText(
      {
        reason: placement.reason,
        cause: placement.cause,
        message: placement.message,
        agents: { occupied: placement.occupied, limit: placement.limit },
        sourceName: placement.from_computer,
      },
      locale
    ),
    details: details.length > 0 ? details.join(" · ") : null,
    detailsTitle: placement.starting_commit,
  };
}
