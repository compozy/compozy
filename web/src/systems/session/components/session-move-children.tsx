import { Button } from "@compozy/ui";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveChildren } from "../hooks/use-session-move-children";
import type { SessionPayload } from "../types";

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
        const action = side ? "Close side chat" : "Stop subagent";
        const confirmation = side ? "Stop and close" : "Confirm stop";
        return (
          <div className="flex items-center gap-2" key={key} role="group" aria-label={child.title}>
            <span className="min-w-0 flex-1 truncate text-small-body" title={child.title}>
              {child.title}
            </span>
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
              {confirm ? confirmation : action}
            </Button>
          </div>
        );
      })}
      {failed ? (
        <p role="alert" className="text-small-body text-muted-foreground">
          Couldn’t load all side chats and subagents.
        </p>
      ) : null}
      {close.error ? (
        <p role="alert" className="text-small-body text-destructive">
          {close.error.message}
        </p>
      ) : null}
    </div>
  );
}
