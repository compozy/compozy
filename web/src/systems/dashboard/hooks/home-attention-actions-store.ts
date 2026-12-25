import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { createStoreLogic, type EnqueueObject, type TriggerObject } from "@xstate/store";

import { notifyUser } from "@/lib/user-feedback";

export type HomeAttentionResolvedKind = "requeued";

export type HomeAttentionOperation =
  | { requestId: number; status: "pending" }
  | { requestId: number; status: "resolved"; resolved: HomeAttentionResolvedKind };

export interface HomeAttentionActionsContext {
  nextRequestId: number;
  operations: Record<string, HomeAttentionOperation>;
}

interface HomeAttentionExecution {
  execute: () => Promise<unknown>;
  refresh: () => Promise<unknown>;
}

type HomeAttentionActionsEventPayloadMap = {
  retryRequested: HomeAttentionExecution & { id: string };
  refreshFailed: { message: string };
  rowOperationFailed: { error: string; id: string; requestId: number };
  rowResolved: {
    id: string;
    kind: HomeAttentionResolvedKind;
    refresh: () => Promise<unknown>;
    requestId: number;
  };
};

type HomeAttentionActionsEnqueue = EnqueueObject<
  HomeAttentionActionsContext,
  never,
  HomeAttentionActionsEventPayloadMap
>;

type HomeAttentionActionsTrigger = TriggerObject<HomeAttentionActionsEventPayloadMap>;

export function createHomeAttentionActionsLogic() {
  return createStoreLogic<HomeAttentionActionsContext, HomeAttentionActionsEventPayloadMap>({
    context: { nextRequestId: 0, operations: {} },
    on: {
      retryRequested: (context, event, enqueue) => startOperation(context, event, enqueue),
      refreshFailed: (context, event, enqueue) => {
        enqueue.effect(() => notifyUser({ message: event.message, tone: "error" }));
        return context;
      },
      rowOperationFailed: (context, event, enqueue) => {
        if (!matchingOperation(context, event)) return;
        enqueue.effect(() => notifyUser({ message: event.error, tone: "error" }));
        return { ...context, operations: withoutOperation(context, event.id) };
      },
      rowResolved: (context, event, enqueue) => {
        const operation = matchingOperation(context, event);
        if (!operation) return;
        enqueueRefresh(enqueue, event.refresh);
        return {
          ...context,
          operations: {
            ...context.operations,
            [event.id]: {
              requestId: operation.requestId,
              status: "resolved",
              resolved: event.kind,
            },
          },
        };
      },
    },
  });
}

function startOperation(
  context: HomeAttentionActionsContext,
  event: HomeAttentionExecution & { id: string },
  enqueue: HomeAttentionActionsEnqueue
): HomeAttentionActionsContext | undefined {
  const { id } = event;
  if (!id || context.operations[id]?.status === "pending") return;
  const requestId = context.nextRequestId + 1;
  enqueue.effect(({ trigger }) => {
    void (async () => {
      await executeOperation(trigger, event, id, requestId);
    })();
  });
  return {
    ...context,
    nextRequestId: requestId,
    operations: {
      ...context.operations,
      [id]: { requestId, status: "pending" },
    },
  };
}

async function executeOperation(
  trigger: HomeAttentionActionsTrigger,
  execution: HomeAttentionExecution,
  id: string,
  requestId: number
): Promise<void> {
  try {
    await execution.execute();
    trigger.rowResolved({
      id,
      kind: "requeued",
      refresh: execution.refresh,
      requestId,
    });
  } catch (error) {
    trigger.rowOperationFailed({
      error: errorMessage(
        error,
        m.dashboard_failed_to_retry_loop_step({}, { locale: getLocale() })
      ),
      id,
      requestId,
    });
  }
}

function enqueueRefresh(enqueue: HomeAttentionActionsEnqueue, refresh: () => Promise<unknown>) {
  enqueue.effect(({ trigger }) => {
    void (async () => {
      try {
        await refresh();
      } catch (error) {
        trigger.refreshFailed({
          message: errorMessage(
            error,
            m.dashboard_failed_to_refresh_dashboard({}, { locale: getLocale() })
          ),
        });
      }
    })();
  });
}

function matchingOperation(
  context: HomeAttentionActionsContext,
  event: { id: string; requestId: number }
): HomeAttentionOperation | undefined {
  const operation = context.operations[event.id];
  return operation?.requestId === event.requestId ? operation : undefined;
}

function withoutOperation(
  context: HomeAttentionActionsContext,
  id: string
): Record<string, HomeAttentionOperation> {
  const { [id]: removed, ...operations } = context.operations;
  return removed ? operations : context.operations;
}

function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message.trim() ? error.message : fallback;
}
