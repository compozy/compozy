/** What the map shows while it loads, when it cannot load and when no session runs. */
import { MessagesSquare, Plus, RefreshCw, TriangleAlert } from "@compozy/ui/icons";

import { Button, Empty, Skeleton } from "@compozy/ui";

/** Quiet floors where the places will stand. Shares of the map. */
const FLOORS = [
  { left: "14%", top: "20%", width: "36%", height: "46%" },
  { left: "56%", top: "12%", width: "28%", height: "34%" },
  { left: "54%", top: "56%", width: "24%", height: "30%" },
];

export function FleetLoading() {
  return (
    <div
      aria-label="Loading the map"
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
  return (
    <div className="absolute inset-0" data-testid="fleet-failed">
      <Empty
        action={
          <Button onClick={onRetry} size="sm" type="button" variant="secondary">
            <RefreshCw aria-hidden="true" data-icon="inline-start" />
            Try again
          </Button>
        }
        icon={TriangleAlert}
        title="The map did not load"
      />
    </div>
  );
}

export function FleetEmpty({ onNew }: { onNew: () => void }) {
  return (
    <div
      className="absolute inset-x-0 top-14 flex justify-center px-4"
      data-fv-chrome=""
      data-testid="fleet-empty"
    >
      <div className="flex items-center gap-3 rounded-lg bg-elevated py-2 pr-2 pl-3.5 shadow-[0_1px_4px_rgb(0_0_0/0.25)]">
        <MessagesSquare aria-hidden="true" className="size-4 text-muted-foreground" />
        <span className="text-body text-fg">No sessions run now</span>
        <Button onClick={onNew} size="sm" type="button">
          <Plus aria-hidden="true" data-icon="inline-start" />
          New session
        </Button>
      </div>
    </div>
  );
}
