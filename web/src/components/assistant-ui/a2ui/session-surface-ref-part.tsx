import { Button, Card, CardContent, Pill } from "@compozy/ui";
import { use } from "react";

import { SubagentNavigationContext } from "@/systems/session/contexts/session-subagents-context-value";
import type { SurfaceRefPayload } from "@/systems/session/lib/surface-ref-payload";

import { useSessionSurfaceScope } from "./hooks/use-session-surface-scope";

/**
 * A reference to a hosted child session's surface. The parent never copies the
 * child's components; the card only points at the session that owns them.
 */
export function SessionSurfaceRefPart({ data }: { data: SurfaceRefPayload }) {
  const scope = useSessionSurfaceScope();
  const navigation = use(SubagentNavigationContext);
  if (data.deleted) return null;
  const canOpen = Boolean(scope && navigation);

  return (
    <section
      aria-label={`Surface ${data.surface_id} from subagent session ${data.child_session_id}`}
      data-surface-ref={data.surface_id}
    >
      <Card size="sm" className="w-full">
        <CardContent className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-col gap-1">
            <span className="text-caption text-muted-foreground">
              Surface from a subagent session
            </span>
            <span className="text-small-body">
              {data.surface_id} · revision {data.revision}
            </span>
          </div>
          <div className="flex items-center gap-2">
            <Pill form="plain" tone="neutral">
              {data.catalog_id ?? "compozy/ui/v1"}
            </Pill>
            <Button
              disabled={!canOpen}
              onClick={() => {
                if (!scope || !navigation) return;
                navigation.openSession(
                  {
                    sessionId: data.child_session_id,
                    agentName: "",
                    workspaceId: scope.workspaceId,
                    computerId: scope.computerId,
                  },
                  { newWindow: false }
                );
              }}
              size="sm"
              type="button"
              variant="outline"
            >
              Open subagent session
            </Button>
          </div>
        </CardContent>
      </Card>
    </section>
  );
}
