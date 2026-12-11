import { Alert, AlertDescription, AlertTitle, Button, Card, CardContent, Pill } from "@compozy/ui";
import { use, useRef, useState } from "react";

import { cancelQueuedSessionPrompt } from "@/systems/session/adapters/session-input-api";
import {
  submitSurfaceAction,
  type SurfaceActionSubmission,
} from "@/systems/session/adapters/surface-action-api";
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import type { SurfacePayload } from "@/systems/session/lib/surface-payload";

import { SessionThreadReadOnlyContext } from "../session-thread-read-only-context";
import { OfficialSurface, type SurfaceActionEvent } from "./official-surface";
import { useSessionSurfaceScope } from "./hooks/use-session-surface-scope";

interface RetainedSubmission {
  signature: string;
  submission: SurfaceActionSubmission;
}

function actionSignature(event: SurfaceActionEvent, revision: number): string {
  return JSON.stringify([
    event.name,
    event.componentId,
    event.context,
    event.userMessage ?? null,
    revision,
  ]);
}

function newSubmission(
  surfaceId: string,
  revision: number,
  event: SurfaceActionEvent
): SurfaceActionSubmission {
  return {
    action: {
      version: "1.0",
      action: {
        name: event.name,
        surfaceId,
        sourceComponentId: event.componentId,
        timestamp: new Date().toISOString(),
        context: event.context,
        ...(event.userMessage ? { userMessage: event.userMessage } : {}),
      },
    },
    expected_revision: revision,
    idempotency_key: `surface-${surfaceId}-${crypto.randomUUID()}`,
  };
}

type ActionState =
  | { kind: "idle" }
  | { kind: "pending"; name: string }
  | { kind: "queued"; name: string; queueEntryId: string; position: number }
  | { kind: "accepted"; name: string }
  | { kind: "expired"; name: string }
  | { kind: "error"; name: string; message: string };

/**
 * One projected A2UI surface. A deleted surface renders nothing so a tombstone
 * never leaves a stale card behind; a truncated or rootless surface renders a
 * small marker instead of raw payload.
 */
export function SessionSurfacePart({ data }: { data: SurfacePayload }) {
  if (data.deleted) return null;
  if (data.truncated) {
    return (
      <Card size="sm">
        <CardContent>
          <p className="text-caption text-muted-foreground">
            Surface {data.surface_id} is too large to display (revision {data.revision}).
          </p>
        </CardContent>
      </Card>
    );
  }
  return <SurfaceCard key={data.surface_id} data={data} />;
}

/**
 * One live surface, retained across revisions so input focus stays in place.
 */
function SurfaceCard({ data }: { data: SurfacePayload }) {
  const scope = useSessionSurfaceScope();
  const readOnly = use(SessionThreadReadOnlyContext);
  const [action, setAction] = useState<ActionState>({ kind: "idle" });
  const pendingAction = useRef(false);
  const lastSubmission = useRef<RetainedSubmission | null>(null);
  const canDispatch = Boolean(scope) && !readOnly;
  if (!data.components?.some(component => component.id === "root")) {
    return (
      <Card size="sm">
        <CardContent>
          <p className="text-caption text-muted-foreground">
            Surface {data.surface_id} has no root component.
          </p>
        </CardContent>
      </Card>
    );
  }

  const dispatch = (event: SurfaceActionEvent) => {
    if (!scope || !canDispatch || pendingAction.current) return;
    pendingAction.current = true;
    setAction({ kind: "pending", name: event.name });
    // A retry after an unknown outcome must reuse the exact submission, key and
    // timestamp included; a new identity would let the daemon admit it twice.
    const signature = actionSignature(event, data.revision);
    const retained = lastSubmission.current;
    const submission =
      retained?.signature === signature
        ? retained.submission
        : newSubmission(data.surface_id, data.revision, event);
    lastSubmission.current = { signature, submission };
    void submitSurfaceAction(
      scope.workspaceId,
      scope.sessionId,
      data.surface_id,
      submission,
      undefined,
      scope.computerId
    )
      .then(result => {
        lastSubmission.current = null;
        if (result.status === "queued") {
          setAction({
            kind: "queued",
            name: event.name,
            queueEntryId: result.queue_entry_id ?? "",
            position: result.queue_position,
          });
        } else {
          setAction({ kind: "accepted", name: event.name });
        }
      })
      .catch((error: unknown) => {
        if (error instanceof SessionApiError && error.status === 409) {
          // The surface changed: the retained identity can never succeed.
          lastSubmission.current = null;
          setAction({ kind: "expired", name: event.name });
          return;
        }
        setAction({
          kind: "error",
          name: event.name,
          message: error instanceof Error ? error.message : "The action could not be queued.",
        });
      })
      .finally(() => {
        pendingAction.current = false;
      });
  };

  const cancelQueued = () => {
    if (!scope || !canDispatch || action.kind !== "queued" || !action.queueEntryId) return;
    void cancelQueuedSessionPrompt(
      scope.workspaceId,
      scope.sessionId,
      action.queueEntryId,
      undefined,
      scope.computerId
    )
      .then(() => setAction({ kind: "idle" }))
      .catch((error: unknown) => {
        setAction({
          kind: "error",
          name: action.name,
          message: error instanceof Error ? error.message : "The action could not be canceled.",
        });
      });
  };

  return (
    <section aria-label={`Surface ${data.surface_id}`} data-surface-id={data.surface_id}>
      <Card size="sm" className="w-full">
        <CardContent className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <Pill form="plain" tone="neutral">
              {data.catalog_id ?? "compozy/ui/v1"}
            </Pill>
            <span className="text-caption text-muted-foreground" aria-live="polite">
              revision {data.revision}
            </span>
          </div>
          <OfficialSurface
            data={data}
            disabled={!canDispatch || action.kind === "pending"}
            onAction={dispatch}
          />
          <ActionFeedback action={action} onCancelQueued={cancelQueued} />
        </CardContent>
      </Card>
    </section>
  );
}

function ActionFeedback({
  action,
  onCancelQueued,
}: {
  action: ActionState;
  onCancelQueued: () => void;
}) {
  switch (action.kind) {
    case "pending":
      return (
        <p aria-live="polite" className="text-caption text-muted-foreground">
          Sending {action.name}…
        </p>
      );
    case "accepted":
      return (
        <p aria-live="polite" className="text-caption text-muted-foreground">
          {action.name} sent to the session.
        </p>
      );
    case "queued":
      return (
        <div aria-live="polite" className="flex flex-wrap items-center gap-2 text-caption">
          <span className="text-muted-foreground">
            {action.name} queued{action.position > 1 ? ` at position ${action.position}` : ""}.
          </span>
          {action.queueEntryId ? (
            <Button onClick={onCancelQueued} size="sm" type="button" variant="link">
              Cancel
            </Button>
          ) : null}
        </div>
      );
    case "expired":
      return (
        <p aria-live="polite" className="text-caption text-muted-foreground">
          That action expired: the surface changed. Use the current card.
        </p>
      );
    case "error":
      return (
        <Alert role="alert" variant="destructive">
          <AlertTitle>Action not queued</AlertTitle>
          <AlertDescription>{action.message}</AlertDescription>
        </Alert>
      );
    default:
      return null;
  }
}
