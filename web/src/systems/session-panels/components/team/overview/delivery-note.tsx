import { Button } from "@compozy/ui";
import { BellOff } from "@compozy/ui/icons";

import type { TeamDelivery } from "../../../lib/team-run/overview-types";
import type { TeamNav } from "../../../lib/team-run/types";

/** Notifications that did not reach a session. It asks for no action, so it stays quiet. */
export function DeliveryNote({ delivery, nav }: { delivery?: TeamDelivery; nav: TeamNav }) {
  if (!delivery) return null;
  return (
    <div
      className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1"
      data-testid="team-delivery"
    >
      <Button onClick={() => nav.openTab("messages")} size="sm" type="button" variant="ghost">
        <BellOff aria-hidden="true" className="size-4" />
        {delivery.text}
      </Button>
      {delivery.detail ? (
        <span className="text-meta wrap-anywhere text-muted-foreground">{delivery.detail}</span>
      ) : null}
    </div>
  );
}
