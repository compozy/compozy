import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import { PropertyRow } from "@compozy/ui";

import { placementReasonText, type PlacementReason } from "@/systems/computers";

import type { SessionPayload } from "../types";

/** In these reasons "this computer" is the one that made the choice, not the one that runs the session. */
const REASONS_ABOUT_ANOTHER_COMPUTER = new Set([
  "local_full",
  "local_pressure",
  "local_on_battery",
  "local_low_disk",
  "local_execution_disabled",
]);

const SHORT_COMMIT_LENGTH = 7;

/**
 * Why Auto selected the computer of this session. The daemon stores the reason at the create, so it
 * does not change with the load. The second line says from which commit the session started.
 */
export function SessionInspectorPlacement({
  placement,
}: {
  placement: NonNullable<SessionPayload["placement"]> & Pick<PlacementReason, "cause">;
}) {
  const locale = useLocale();

  const reason = placementReasonText(
    {
      reason: placement.reason,
      cause: placement.cause,
      message: placement.message,
      agents: { occupied: placement.occupied, limit: placement.limit },
    },
    locale
  );
  const details = [
    REASONS_ABOUT_ANOTHER_COMPUTER.has(placement.reason) && placement.from_computer
      ? m.session_inspector_chosen_on({ computer: placement.from_computer }, { locale })
      : null,
    placement.starting_commit
      ? m.session_inspector_starting_commit(
          { commit: placement.starting_commit.slice(0, SHORT_COMMIT_LENGTH) },
          { locale }
        )
      : null,
    placement.fetch_warning ? m.session_inspector_fetch_warning({}, { locale }) : null,
  ].filter(detail => detail !== null);

  return (
    <PropertyRow
      className="items-start"
      data-testid="ledger-placement"
      editor={
        <span className="flex min-w-0 flex-col items-end gap-0.5 text-end">
          <span className="text-form-input font-medium wrap-anywhere text-fg">{reason}</span>
          {details.length > 0 ? (
            <span
              className="text-eyebrow wrap-anywhere text-muted-foreground"
              data-testid="ledger-placement-details"
              title={placement.starting_commit}
            >
              {details.join(" · ")}
            </span>
          ) : null}
        </span>
      }
      label={m.session_inspector_runs_here_because({}, { locale })}
    />
  );
}
