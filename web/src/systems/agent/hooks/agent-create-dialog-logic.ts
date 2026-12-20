import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
import { createStoreLogic } from "@xstate/store";

import { notifyUser } from "@/lib/user-feedback";

import type { AgentCreateDialogDraft } from "../lib/agent-create-draft";
import type { AgentPayload } from "../types";

/** What a submit produced; `startError` keeps the screen open on an agent that couldn't start. */
export interface AgentCreateOutcome {
  agent: AgentPayload;
  /** The route the created agent lands on; on-demand agents open their page. */
  landing: "agent" | "sessions";
  workspace?: string;
  startError?: string;
}

/** A duplicate keeps its source's profile: the source is read there and the copy lands there. */
type AgentCreateMode =
  | { kind: "create" }
  | { kind: "duplicate"; source: AgentPayload; profile?: string };

interface AgentCreateFlowBase {
  draft: AgentCreateDialogDraft;
  nextAttempt: number;
}

type AgentCreateFlow =
  | (AgentCreateFlowBase & { status: "closed" })
  | (AgentCreateFlowBase &
      AgentCreateMode &
      (
        | { status: "editing" }
        | { status: "submitting"; attempt: number }
        | { status: "failed"; error: string }
        | {
            status: "start-failed";
            attempt: number;
            agentName: string;
            landing: AgentCreateOutcome["landing"];
            workspace?: string;
            error: string;
          }
        | {
            status: "navigation-pending";
            attempt: number;
            agentName: string;
            landing: AgentCreateOutcome["landing"];
            workspace?: string;
          }
        | { status: "navigating"; attempt: number; agentName: string }
      ));

type AgentCreateDialogEvents = {
  createOpened: { draft: AgentCreateDialogDraft };
  dialogDismissed: { draft: AgentCreateDialogDraft };
  draftChanged: { draft: AgentCreateDialogDraft };
  duplicateOpened: { draft: AgentCreateDialogDraft; source: AgentPayload; profile?: string };
  navigationCompleted: { attempt: number; draft: AgentCreateDialogDraft };
  navigationFailed: { attempt: number; error: string };
  navigationRequested: {
    attempt: number;
    draft: AgentCreateDialogDraft;
    execute: () => Promise<void>;
  };
  submissionFailed: { attempt: number; error: string };
  submissionRejected: { error: string };
  submissionRequested: {
    execute: () => Promise<AgentCreateOutcome>;
    failureMessage: string;
  };
  submissionSucceeded: {
    agentName: string;
    attempt: number;
    landing: AgentCreateOutcome["landing"];
    workspace?: string;
    startError?: string;
  };
  startFailureAcknowledged: Record<never, never>;
};

export interface AgentCreateDialogLogicInput {
  initialDraft: AgentCreateDialogDraft;
}

function editingFlow(
  draft: AgentCreateDialogDraft,
  nextAttempt: number,
  mode: AgentCreateMode
): Extract<AgentCreateFlow, { status: "editing" }> {
  return { ...mode, draft, nextAttempt, status: "editing" };
}

function failedFlow(
  context: Exclude<AgentCreateFlow, { status: "closed" }>,
  error: string
): Extract<AgentCreateFlow, { status: "failed" }> {
  const base = {
    draft: context.draft,
    error,
    nextAttempt: context.nextAttempt,
    status: "failed" as const,
  };
  return context.kind === "duplicate"
    ? { ...base, kind: "duplicate", source: context.source, profile: context.profile }
    : { ...base, kind: "create" };
}

export const agentCreateDialogLogic = createStoreLogic<
  AgentCreateFlow,
  AgentCreateDialogEvents,
  Record<never, never>,
  AgentCreateDialogLogicInput
>({
  context: input => ({
    draft: input.initialDraft,
    nextAttempt: 0,
    status: "closed",
  }),
  on: {
    createOpened: (context, event) =>
      editingFlow(event.draft, context.nextAttempt, { kind: "create" }),
    duplicateOpened: (context, event) =>
      editingFlow(event.draft, context.nextAttempt, {
        kind: "duplicate",
        source: event.source,
        profile: event.profile,
      }),
    dialogDismissed: (context, event) => ({
      draft: event.draft,
      nextAttempt: context.nextAttempt,
      status: "closed",
    }),
    draftChanged: (context, event) => {
      if (context.status !== "editing" && context.status !== "failed") return;
      const flow = editingFlow(event.draft, context.nextAttempt, context);
      return flow;
    },
    submissionRejected: (context, event) => {
      if (context.status !== "editing" && context.status !== "failed") return;
      return failedFlow(context, event.error);
    },
    submissionRequested: (context, event, enqueue) => {
      if (context.status !== "editing" && context.status !== "failed") return;
      const attempt = context.nextAttempt + 1;
      enqueue.effect(({ trigger }) => {
        void (async () => {
          try {
            const { agent, landing, startError, workspace } = await event.execute();
            trigger.submissionSucceeded({
              agentName: agent.name,
              attempt,
              landing,
              startError,
              workspace,
            });
          } catch (cause) {
            trigger.submissionFailed({
              attempt,
              error: errorMessage(cause, event.failureMessage),
            });
          }
        })();
      });
      return { ...context, attempt, nextAttempt: attempt, status: "submitting" };
    },
    submissionSucceeded: (context, event) => {
      if (context.status !== "submitting" || context.attempt !== event.attempt) return;
      const { agentName, landing, startError, workspace } = event;
      if (startError)
        return {
          ...context,
          agentName,
          landing,
          ...(workspace ? { workspace } : {}),
          error: startError,
          status: "start-failed",
        };
      return {
        ...context,
        agentName,
        landing,
        ...(workspace ? { workspace } : {}),
        status: "navigation-pending",
      };
    },
    startFailureAcknowledged: context => {
      if (context.status !== "start-failed") return;
      const { error: _error, ...rest } = context;
      return { ...rest, landing: "agent" as const, status: "navigation-pending" as const };
    },
    submissionFailed: (context, event, enqueue) => {
      if (context.status !== "submitting" || context.attempt !== event.attempt) return;
      enqueue.effect(() => notifyUser({ message: event.error, tone: "error" }));
      return failedFlow(context, event.error);
    },
    navigationRequested: (context, event, enqueue) => {
      if (context.status !== "navigation-pending" || context.attempt !== event.attempt) return;
      enqueue.effect(({ trigger }) => {
        void (async () => {
          try {
            await event.execute();
            trigger.navigationCompleted({ attempt: event.attempt, draft: event.draft });
          } catch (error) {
            trigger.navigationFailed({
              attempt: event.attempt,
              error: errorMessage(
                error,
                m.agent_failed_to_open_the_created_agent({}, { locale: getLocale() })
              ),
            });
          }
        })();
      });
      return { ...context, status: "navigating" };
    },
    navigationCompleted: (context, event) => {
      if (context.status !== "navigating" || context.attempt !== event.attempt) return;
      return {
        draft: event.draft,
        nextAttempt: context.nextAttempt,
        status: "closed",
      };
    },
    navigationFailed: (context, event, enqueue) => {
      if (context.status !== "navigating" || context.attempt !== event.attempt) return;
      enqueue.effect(() => notifyUser({ message: event.error, tone: "error" }));
      return {
        draft: context.draft,
        nextAttempt: context.nextAttempt,
        status: "closed",
      };
    },
  },
});

export function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message.trim().length > 0 ? error.message : fallback;
}

export type AgentCreateDialogStore = ReturnType<typeof agentCreateDialogLogic.createStore>;

export type { AgentCreateFlow, AgentCreateMode };
