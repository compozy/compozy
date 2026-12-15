import { Button } from "@compozy/ui";
import { useState } from "react";

import type { MoveChild } from "@/systems/session/lib/session-move-view";

function childAction(child: MoveChild) {
  switch (child.kind) {
    case "side":
      return "Close side chat";
    case "subagent":
      return "Stop subagent";
    case "session":
      return child.unverified ? "Retry stop" : "Stop session";
  }
}

function ChildLabel({ child }: { child: MoveChild }) {
  return (
    <div className="min-w-0 flex-1 text-small-body">
      <p className="truncate" title={child.title}>
        {child.title}
      </p>
      {child.kind === "session" && child.unverified ? (
        <p className="text-muted-foreground">Couldn’t verify that this session stopped.</p>
      ) : null}
    </div>
  );
}

function ChildListStatus({
  failed,
  fetching,
  empty,
}: {
  failed: boolean;
  fetching: boolean;
  empty: boolean;
}) {
  if (failed) {
    return (
      <p role="alert" className="text-small-body text-muted-foreground">
        Couldn’t load all child sessions. Try again.
      </p>
    );
  }
  if (fetching || !empty) return null;
  return (
    <p className="text-small-body text-muted-foreground">
      Check the source computer for child sessions that are still stopping, then try again.
    </p>
  );
}

export function SessionMoveChildrenView({
  items,
  fetching,
  failed,
  pending,
  error,
  onClose,
}: {
  items: readonly MoveChild[];
  fetching: boolean;
  failed: boolean;
  pending: boolean;
  error: string | null;
  onClose: (child: MoveChild) => void;
}) {
  const [confirming, setConfirming] = useState<string | null>(null);
  return (
    <div className="flex flex-col gap-2">
      {items.map(child => {
        const side = child.kind === "side";
        const key = child.kind + child.id;
        const confirm = confirming === key;
        const confirmation = side ? "Stop and close" : "Confirm stop";
        return (
          <div className="flex items-center gap-2" key={key} role="group" aria-label={child.title}>
            <ChildLabel child={child} />
            <Button
              disabled={fetching || pending}
              onClick={() => {
                if (!confirm) {
                  setConfirming(key);
                  return;
                }
                setConfirming(null);
                onClose(child);
              }}
              size="sm"
              type="button"
              variant="outline"
            >
              {confirm ? confirmation : childAction(child)}
            </Button>
          </div>
        );
      })}
      <ChildListStatus failed={failed} fetching={fetching} empty={items.length === 0} />
      {error ? (
        <p role="alert" className="text-small-body text-destructive">
          {error}
        </p>
      ) : null}
    </div>
  );
}
