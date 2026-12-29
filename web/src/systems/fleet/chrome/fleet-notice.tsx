/** What the map shows while it loads, when it cannot load and when no session runs. */
import * as m from "@compozy/i18n/messages/fleet";
import { useLocale } from "@compozy/i18n/react";
import { MessagesSquare, Plus, RefreshCw, TriangleAlert } from "@compozy/ui/icons";

import { Button, Empty, Skeleton, cn } from "@compozy/ui";

import { PLATE } from "./plate";

/** Quiet floors where the places will stand. Shares of the map. */
const FLOORS = [
  { left: "14%", top: "20%", width: "36%", height: "46%" },
  { left: "56%", top: "12%", width: "28%", height: "34%" },
  { left: "54%", top: "56%", width: "24%", height: "30%" },
];

export function FleetLoading() {
  const locale = useLocale();
  return (
    <div
      aria-label={m.fleet_loading({}, { locale })}
      className="absolute inset-0"
      data-testid="fleet-loading"
      role="status"
    >
      {FLOORS.map(({ left, top, width, height }) => (
        <div className="absolute" key={left + top} style={{ left, top, width, height }}>
          <Skeleton className="size-full rounded-none [clip-path:polygon(50%_0,100%_50%,50%_100%,0_50%)]" />
        </div>
      ))}
    </div>
  );
}

export function FleetFailed({ onRetry }: { onRetry: () => void }) {
  const locale = useLocale();
  return (
    <div className="absolute inset-0" data-testid="fleet-failed">
      <Empty
        action={
          <Button onClick={onRetry} size="sm" type="button" variant="secondary">
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
            {m.fleet_try_again({}, { locale })}
          </Button>
        }
        icon={TriangleAlert}
        title={m.fleet_load_failed({}, { locale })}
      />
    </div>
  );
}

export function FleetEmpty({ onNew }: { onNew: () => void }) {
  const locale = useLocale();
  return (
    <div
      className="absolute inset-x-0 top-14 flex justify-center px-4"
      data-fv-chrome=""
      data-testid="fleet-empty"
    >
      <div className={cn(PLATE, "flex items-center gap-3 py-2 pr-2 pl-3.5")}>
        <MessagesSquare aria-hidden="true" className="size-4 text-muted-foreground" />
        <span className="text-body text-fg">{m.fleet_empty({}, { locale })}</span>
        <Button onClick={onNew} size="sm" type="button">
          <Plus aria-hidden="true" data-icon="inline-start" />
          {m.fleet_new_session({}, { locale })}
        </Button>
      </div>
    </div>
  );
}
