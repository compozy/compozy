import { Alert, AlertDescription, AlertTitle, Button, Card, CardContent, Pill } from "@compozy/ui";
import * as m from "@compozy/i18n/messages/session_surfaces";
import { useLocale } from "@compozy/i18n/react";
import { useSelector, useStore } from "@xstate/store-react";
import { use, useRef } from "react";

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
import {
  surfaceActionLogic,
  surfaceActionSignature,
  type SurfaceActionState,
} from "./surface-action-store";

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

/**
 * One projected A2UI surface. A deleted surface renders nothing so a tombstone
 * never leaves a stale card behind; a truncated or rootless surface renders a
 * small marker instead of raw payload.
 */
export function SessionSurfacePart({ data }: { data: SurfacePayload }) {
  const locale = useLocale();
  if (data.deleted) return null;
  if (data.truncated) {
    return (
      <Card size="sm">
        <CardContent>
          <p className="text-transcript-caption text-muted-foreground">
            {m.session_surfaces_surface_truncated(
              { surface_id: data.surface_id, revision: data.revision },
              { locale }
            )}
          </p>
        </CardContent>
      </Card>
    );
  }
  // The instance names one creation of the surface id. A surface deleted and
  // recreated under the same id starts a new instance, so the renderer and its
  // local form values are rebuilt instead of kept.
  return <SurfaceCard key={`${data.surface_id}:${data.instance ?? ""}`} data={data} />;
}

/**
 * One live surface, retained across revisions so input focus stays in place.
 */
function SurfaceCard({ data }: { data: SurfacePayload }) {
  const locale = useLocale();
  const scope = useSessionSurfaceScope();
  const readOnly = use(SessionThreadReadOnlyContext);
  const store = useStore(surfaceActionLogic);
  const action = useSelector(store, snapshot => snapshot.context.action);
  const pendingAction = useRef(false);
  const canDispatch = Boolean(scope) && !readOnly;
  if (!data.components?.some(component => component.id === "root")) {
    return (
      <Card size="sm">
        <CardContent>
          <p className="text-transcript-caption text-muted-foreground">
            {m.session_surfaces_surface_no_root_component(
              { surface_id: data.surface_id },
              { locale }
            )}
          </p>
        </CardContent>
      </Card>
    );
  }

  const dispatch = (event: SurfaceActionEvent) => {
    if (!scope || !canDispatch || pendingAction.current) return;
    pendingAction.current = true;
    // A retry after an unknown outcome must reuse the exact submission, key and
    // timestamp included; a new identity would let the daemon admit it twice.
    const signature = surfaceActionSignature(event, data.revision);
    const retained = store.getSnapshot().context;
    const submission =
      retained.signature === signature && retained.submission
        ? retained.submission
        : newSubmission(data.surface_id, data.revision, event);
    store.trigger.actionDispatched({ name: event.name, signature, submission });
    void submitSurfaceAction(
      scope.workspaceId,
      scope.sessionId,
      data.surface_id,
      submission,
      undefined,
      scope.computerId
    )
      .then(result => {
        store.trigger.actionAccepted({
          name: event.name,
          queueEntryId: result.queue_entry_id ?? null,
          position: result.queue_position ?? null,
        });
      })
      .catch((error: unknown) => {
        if (error instanceof SessionApiError && error.status === 409) {
          // The surface changed: the retained identity can never succeed.
          store.trigger.actionExpired({ name: event.name });
          return;
        }
        store.trigger.actionFailed({
          name: event.name,
          message:
            error instanceof Error
              ? error.message
              : m.session_surfaces_surface_action_failed_default({}, { locale }),
        });
      })
      .finally(() => {
        pendingAction.current = false;
      });
  };

  const cancelQueued = () => {
    if (!scope || !canDispatch || action.kind !== "queued" || !action.queueEntryId) return;
    const queueEntryId = action.queueEntryId;
    void cancelQueuedSessionPrompt(
      scope.workspaceId,
      scope.sessionId,
      queueEntryId,
      undefined,
      scope.computerId
    )
      .then(() => store.trigger.actionReset({ queueEntryId }))
      .catch((error: unknown) => {
        // The failure belongs to the cancelled queue entry. A newer action may
        // own the store already, so the ownership check keeps that action's
        // queued state instead of replacing it with this error.
        store.trigger.actionFailed({
          name: action.name,
          message:
            error instanceof Error
              ? error.message
              : m.session_surfaces_surface_cancel_failed_default({}, { locale }),
          queueEntryId,
        });
      });
  };

  return (
    <section
      aria-label={m.session_surfaces_surface_card_label(
        { surface_id: data.surface_id },
        { locale }
      )}
      data-surface-id={data.surface_id}
    >
      <Card size="sm" className="w-full">
        <CardContent className="flex flex-col gap-3">
          <div className="flex items-center justify-between gap-2">
            <Pill form="plain" tone="neutral">
              {data.catalog_id ?? "compozy/ui/v1"}
            </Pill>
            <span className="text-transcript-caption text-muted-foreground" aria-live="polite">
              {m.session_surfaces_surface_revision({ revision: data.revision }, { locale })}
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
  action: SurfaceActionState;
  onCancelQueued: () => void;
}) {
  const locale = useLocale();
  switch (action.kind) {
    case "pending":
      return (
        <p aria-live="polite" className="text-transcript-caption text-muted-foreground">
          {m.session_surfaces_surface_sending_action({ action: action.name }, { locale })}
        </p>
      );
    case "accepted":
      return (
        <p aria-live="polite" className="text-transcript-caption text-muted-foreground">
          {m.session_surfaces_surface_action_sent({ action: action.name }, { locale })}
        </p>
      );
    case "queued":
      return (
        <div
          aria-live="polite"
          className="flex flex-wrap items-center gap-2 text-transcript-caption"
        >
          <span className="text-muted-foreground">
            {action.position > 1
              ? m.session_surfaces_surface_action_queued_at_position(
                  { action: action.name, position: action.position },
                  { locale }
                )
              : m.session_surfaces_surface_action_queued({ action: action.name }, { locale })}
          </span>
          {action.queueEntryId ? (
            <Button onClick={onCancelQueued} size="sm" type="button" variant="link">
              {m.session_surfaces_surface_cancel_queued_action({}, { locale })}
            </Button>
          ) : null}
        </div>
      );
    case "expired":
      return (
        <p aria-live="polite" className="text-transcript-caption text-muted-foreground">
          {m.session_surfaces_surface_action_expired({}, { locale })}
        </p>
      );
    case "error":
      return (
        <Alert role="alert" variant="destructive">
          <AlertTitle>{m.session_surfaces_surface_action_failed_title({}, { locale })}</AlertTitle>
          <AlertDescription>{action.message}</AlertDescription>
        </Alert>
      );
    default:
      return null;
  }
}
