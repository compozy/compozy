import { Button } from "@compozy/ui";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveChildren, type MoveChild } from "../hooks/use-session-move-children";
import type { SessionPayload } from "../types";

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

export function SessionMoveChildren({
  source,
  computerId,
  refresh,
}: {
  source: SessionPayload;
  computerId: ComputerId;
  refresh: () => Promise<unknown>;
}) {
  const { children, close, fetching, failed } = useSessionMoveChildren(source, computerId, refresh);
  const [confirming, setConfirming] = useState<string | null>(null);
  return (
    <div className="flex flex-col gap-2">
      {children.map(child => {
        const side = child.kind === "side";
        const key = child.kind + child.id;
        const confirm = confirming === key;
        const confirmation = side ? "Stop and close" : "Confirm stop";
        return (
          <div className="flex items-center gap-2" key={key} role="group" aria-label={child.title}>
            <ChildLabel child={child} />
            <Button
              disabled={fetching || close.isPending}
              onClick={() => {
                if (!confirm) {
                  setConfirming(key);
                  return;
                }
                setConfirming(null);
                close.mutate(child);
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
      <ChildListStatus failed={failed} fetching={fetching} empty={children.length === 0} />
      {close.error ? (
        <p role="alert" className="text-small-body text-destructive">
          {close.error.message}
        </p>
      ) : null}
    </div>
  );
}
