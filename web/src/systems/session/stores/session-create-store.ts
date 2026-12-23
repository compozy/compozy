import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { createStoreLogic } from "@xstate/store";

import {
  isAutoComputerId,
  isRemoteComputerId,
  LOCAL_COMPUTER_ID,
  normalizeComputerId,
  type ComputerId,
} from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import type { TerminalQuote } from "@/systems/terminal/parts";

import type { EntityMode } from "@compozy/ui";

import {
  ADVANCED_DEFAULTS,
  applySessionAgentSelection,
  DEFAULT_SESSION_AGENT_NAME,
  EMPTY_SESSION_CREATE_DRAFT,
  markSessionDraftSent,
  setSessionDraftComputer,
  type SessionCreateDialogDraft,
} from "../lib/session-create-draft";
import {
  ROOT_ENVIRONMENT_TARGET,
  type SessionEnvironmentTarget,
} from "../lib/session-environment-target";
import type { SessionCreatedListener } from "../lib/session-create-target";
import type { CreatedSessionPayload } from "../adapters/session-api";
import type { CreateSessionParams } from "../types";

interface SessionCreateNavigationTarget {
  attempt: number;
  session: CreatedSessionPayload;
}

type SessionCreateOperation =
  | { status: "idle" }
  | { agentName: string; attempt: number; status: "submitting"; workspaceId: string }
  | { status: "navigation-pending"; target: SessionCreateNavigationTarget }
  | { attempt: number; status: "navigating" };

/**
 * A submit held back until the chosen environment exists.
 *
 * It carries the whole request the operator already approved — only the worktree
 * id is still unknown — so resuming it needs nothing from the live draft, which
 * the operator remains free to edit while the checkout is built.
 */
interface SessionCreatePendingSubmit {
  agentName: string;
  workspaceId: string;
  pendingPrompt: string | null;
  /** Quote claimed when this attempt was armed — not the live pending slot. */
  terminalQuote: TerminalQuote | null;
  previousEnvironment: SessionEnvironmentTarget;
  request: CreateSessionParams;
}

export type SessionCreateError =
  | string
  | { code: "destination" | "agent" | "environment" | "create" | "open" };

export function sessionCreateErrorMessage(error: SessionCreateError, locale: Locale): string {
  if (typeof error === "string") return error;
  switch (error.code) {
    case "destination":
      return m.session_actions_choose_a_destination_before_starting_the_session({}, { locale });
    case "agent":
      return m.session_actions_select_an_agent_before_starting_the_session({}, { locale });
    case "environment":
      return m.session_actions_choose_an_available_environment_before_starting_the_session(
        {},
        { locale }
      );
    case "create":
      return m.session_actions_failed_to_create_session({}, { locale });
    case "open":
      return m.session_actions_failed_to_open_the_created_session({}, { locale });
  }
}

interface SessionCreateStoreContext {
  open: boolean;
  restoreFocusOnClose: boolean;
  mode: EntityMode;
  draft: SessionCreateDialogDraft;
  submitError: SessionCreateError | null;
  attempt: number;
  operation: SessionCreateOperation;
  /** Non-null while a worktree is materializing for a submit the operator already asked for. */
  pendingSubmit: SessionCreatePendingSubmit | null;
  /** Prompt already sent from the composer while the fallback waits for agent selection. */
  pendingPrompt: string | null;
  /** The destination the opening surface named; the inline pickers start from it. */
  target: SessionCreateTargetSeed;
  /** True when opened from a computer or project `+`, fixing Run on to that computer (`R14`, `R15`). */
  fixedComputer: boolean;
  /** The opening surface's listener; it ends with this opening of the dialog. */
  onCreated: SessionCreatedListener | null;
}

/** A destination named by the surface that opened creation (a list group's `+`). */
export interface SessionCreateTargetSeed {
  /** Project picker value: a workspace id or `@user`. */
  project: string | null;
  profile: string | null;
  /** Existing checkout named by the remote worktree launch. */
  remoteWorktreeId?: string;
}

const NO_TARGET_SEED: SessionCreateTargetSeed = { project: null, profile: null };

type SessionCreateStoreEvents = {
  accountScopeEvicted: {};
  agentSelected: { agentName: string; workspaceId: string };
  computerSelected: { computerId: ComputerId };
  /** The submit is waiting on the environment; the dialog stays open and editable. */
  environmentAwaited: SessionCreatePendingSubmit;
  /** The environment stopped being pending — ready, failed, or canceled. */
  environmentSettled: {};
  fallbackPromptStaged: { prompt: string };
  dialogOpened: {
    agentName: string;
    workspaceId: string;
    computerId?: ComputerId;
    /** Fix Run on to `computerId` instead of resolving Auto (`R14`, `R15`). */
    fixedComputer?: boolean;
    /** Optional composer prompt supplied by the surface that opened creation. */
    pendingPrompt?: string;
    /** Preselects where the session will run; omitted opens at the workspace root. */
    environment?: SessionEnvironmentTarget;
    /** Files the new session into this folder; omitted creates it in the workspace root. */
    folderId?: string;
    /** Starts the inline destination pickers on this project and profile. */
    target?: Partial<SessionCreateTargetSeed>;
    onCreated?: SessionCreatedListener;
  };
  dialogOpenChanged: { open: boolean };
  modeSelected: { mode: EntityMode };
  navigationCompleted: { attempt: number };
  navigationFailed: { attempt: number; message: SessionCreateError };
  navigationRequested: { attempt: number; execute: () => Promise<void> };
  environmentSelected: { environment: SessionEnvironmentTarget };
  environmentRestored: { environment: SessionEnvironmentTarget };
  sessionNameChanged: { sessionName: string };
  submissionFailed: { attempt: number; message: SessionCreateError };
  submissionRequested: {
    agentName: string;
    execute: () => Promise<CreatedSessionPayload>;
    navigate: (session: CreatedSessionPayload) => Promise<void>;
    workspaceId: string;
  };
  sessionCreated: { attempt: number; session: CreatedSessionPayload };
  /**
   * Palette prompt fallback: same single-flight submitting state as the dialog,
   * without opening it or asking the dialog to navigate.
   */
  fallbackRequested: { agentName: string; workspaceId: string };
  fallbackCompleted: { attempt: number };
  validationFailed: { message: SessionCreateError };
};

export const sessionCreateStoreLogic = createStoreLogic<
  SessionCreateStoreContext,
  SessionCreateStoreEvents
>({
  context: {
    open: false,
    restoreFocusOnClose: true,
    mode: "simple",
    draft: EMPTY_SESSION_CREATE_DRAFT,
    submitError: null,
    attempt: 0,
    operation: { status: "idle" },
    pendingSubmit: null,
    pendingPrompt: null,
    target: NO_TARGET_SEED,
    fixedComputer: false,
    onCreated: null,
  },
  on: {
    dialogOpened: (context, event) => {
      if (context.operation.status === "submitting") return;
      const agentName = event.agentName.trim() || DEFAULT_SESSION_AGENT_NAME;
      return {
        ...context,
        open: true,
        restoreFocusOnClose: true,
        pendingSubmit: null,
        pendingPrompt: event.pendingPrompt ?? null,
        fixedComputer: event.fixedComputer === true,
        onCreated: event.onCreated ?? null,
        target: {
          project: event.target?.project?.trim() || null,
          profile: event.target?.profile?.trim() || null,
          ...(event.target?.remoteWorktreeId
            ? { remoteWorktreeId: event.target.remoteWorktreeId }
            : {}),
        },
        // A preselected environment lives in Advanced, so opening there is the
        // only way the operator can see what was chosen for them.
        mode: event.environment ? "advanced" : "simple",
        draft: {
          ...applySessionAgentSelection(
            { ...context.draft, sent: false },
            agentName,
            event.workspaceId
          ),
          computerId: normalizeComputerId(event.computerId),
          sent: false,
          // An opening that names its project starts at that project's root unless it names a
          // worktree too; an earlier opening's worktree may belong to another repository.
          ...(event.environment
            ? { environment: event.environment }
            : event.target?.project?.trim()
              ? { environment: ROOT_ENVIRONMENT_TARGET }
              : {}),
          folderId: event.folderId?.trim() ?? "",
        },
        operation: { status: "idle" },
        submitError: null,
      };
    },
    dialogOpenChanged: (context, event) => {
      if (context.operation.status === "submitting") return;
      return {
        ...context,
        open: event.open,
        restoreFocusOnClose: true,
        operation: event.open ? { status: "idle" } : context.operation,
        pendingSubmit: null,
        pendingPrompt: event.open ? context.pendingPrompt : null,
        onCreated: event.open ? context.onCreated : null,
        submitError: event.open ? context.submitError : null,
      };
    },
    modeSelected: (context, event) => ({
      ...context,
      mode: event.mode,
      draft: event.mode === "advanced" ? context.draft : { ...context.draft, ...ADVANCED_DEFAULTS },
      submitError: null,
    }),
    agentSelected: (context, event) => ({
      ...context,
      draft: {
        ...applySessionAgentSelection(
          context.draft,
          event.agentName.trim() || DEFAULT_SESSION_AGENT_NAME,
          event.workspaceId
        ),
        sessionName: context.draft.sessionName,
        folderId: context.draft.folderId,
      },
      submitError: null,
    }),
    accountScopeEvicted: context => {
      if (!isRemoteComputerId(context.draft.computerId)) return;
      return {
        ...context,
        open: false,
        draft: EMPTY_SESSION_CREATE_DRAFT,
        operation: { status: "idle" },
        pendingSubmit: null,
        submitError: null,
        onCreated: null,
      };
    },
    computerSelected: (context, event) => {
      if (context.operation.status !== "idle" || context.draft.sent) return;
      const nextDraft = setSessionDraftComputer(context.draft, event.computerId);
      if (nextDraft === context.draft) return;
      return {
        ...context,
        draft: nextDraft,
        fixedComputer: false,
        pendingSubmit: null,
        submitError: null,
      };
    },
    sessionNameChanged: (context, event) => ({
      ...context,
      draft: { ...context.draft, sessionName: event.sessionName },
    }),
    fallbackPromptStaged: (context, event) => ({
      ...context,
      pendingPrompt: event.prompt,
    }),
    environmentSelected: (context, event) => ({
      ...context,
      draft: { ...context.draft, environment: event.environment },
      // Changing where the session runs retracts the submit that was waiting on
      // the previous choice.
      pendingSubmit: null,
      submitError: null,
    }),
    environmentRestored: (context, event) => ({
      ...context,
      draft: { ...context.draft, environment: event.environment },
      pendingSubmit: null,
      submitError: null,
    }),
    environmentAwaited: (context, event) =>
      context.operation.status === "idle"
        ? { ...context, pendingSubmit: event, submitError: null }
        : undefined,
    environmentSettled: context =>
      context.pendingSubmit === null ? undefined : { ...context, pendingSubmit: null },
    validationFailed: (context, event) => ({
      ...context,
      submitError: event.message,
    }),
    submissionRequested: (context, event, enqueue) => {
      if (context.operation.status !== "idle") return;
      const attempt = context.attempt + 1;
      enqueue.effect(({ trigger }) => {
        void (async () => {
          try {
            const session = await event.execute();
            trigger.sessionCreated({ attempt, session });
            trigger.navigationRequested({ attempt, execute: () => event.navigate(session) });
          } catch (cause) {
            trigger.submissionFailed({
              attempt,
              message: errorMessage(cause, { code: "create" }),
            });
          }
        })();
      });
      return {
        ...context,
        draft: markSessionDraftSent(context.draft),
        attempt,
        operation: {
          agentName: event.agentName,
          attempt,
          status: "submitting",
          workspaceId: event.workspaceId,
        },
        pendingSubmit: null,
        submitError: null,
      };
    },
    submissionFailed: (context, event, enqueue) => {
      if (
        context.operation.status !== "submitting" ||
        context.operation.attempt !== event.attempt
      ) {
        return;
      }
      enqueue.effect(() =>
        notifyUser({
          message: sessionCreateErrorMessage(event.message, getLocale()),
          tone: "error",
        })
      );
      return {
        ...context,
        operation: { status: "idle" },
        pendingSubmit: null,
        submitError: event.message,
      };
    },
    sessionCreated: (context, event, enqueue) => {
      if (
        context.operation.status !== "submitting" ||
        context.operation.attempt !== event.attempt
      ) {
        return;
      }
      const { onCreated, draft } = context;
      if (onCreated) {
        // Auto placement names its computer in the answer; without one the daemon used this one.
        const requested = isAutoComputerId(draft.computerId) ? LOCAL_COMPUTER_ID : draft.computerId;
        const computerId = normalizeComputerId(event.session.computer_id ?? requested);
        enqueue.effect(() => onCreated(event.session, computerId));
      }
      return {
        ...context,
        open: false,
        restoreFocusOnClose: false,
        mode: "simple",
        draft: EMPTY_SESSION_CREATE_DRAFT,
        operation: {
          status: "navigation-pending",
          target: { attempt: event.attempt, session: event.session },
        },
        pendingSubmit: null,
        pendingPrompt: null,
        onCreated: null,
      };
    },
    fallbackRequested: (context, event) => {
      if (context.operation.status !== "idle") return;
      const attempt = context.attempt + 1;
      return {
        ...context,
        draft: markSessionDraftSent(context.draft),
        attempt,
        operation: {
          agentName: event.agentName,
          attempt,
          status: "submitting",
          workspaceId: event.workspaceId,
        },
        pendingSubmit: null,
        submitError: null,
      };
    },
    fallbackCompleted: (context, event) => {
      if (
        context.operation.status !== "submitting" ||
        context.operation.attempt !== event.attempt
      ) {
        return;
      }
      return { ...context, operation: { status: "idle" }, pendingPrompt: null };
    },
    navigationRequested: (context, event, enqueue) => {
      if (
        context.operation.status !== "navigation-pending" ||
        context.operation.target.attempt !== event.attempt
      ) {
        return;
      }
      enqueue.effect(({ trigger }) => {
        void (async () => {
          try {
            await event.execute();
            trigger.navigationCompleted({ attempt: event.attempt });
          } catch (cause) {
            trigger.navigationFailed({
              attempt: event.attempt,
              message: errorMessage(cause, { code: "open" }),
            });
          }
        })();
      });
      return { ...context, operation: { attempt: event.attempt, status: "navigating" } };
    },
    navigationCompleted: (context, event) =>
      context.operation.status === "navigating" && context.operation.attempt === event.attempt
        ? { ...context, operation: { status: "idle" } }
        : undefined,
    navigationFailed: (context, event, enqueue) => {
      if (
        context.operation.status !== "navigating" ||
        context.operation.attempt !== event.attempt
      ) {
        return;
      }
      enqueue.effect(() =>
        notifyUser({
          message: sessionCreateErrorMessage(event.message, getLocale()),
          tone: "error",
        })
      );
      return { ...context, operation: { status: "idle" }, submitError: event.message };
    },
  },
});

export type SessionCreateStore = ReturnType<typeof sessionCreateStoreLogic.createStore>;

export function createSessionCreateStore(): SessionCreateStore {
  return sessionCreateStoreLogic.createStore();
}

function errorMessage(error: unknown, fallback: SessionCreateError): SessionCreateError {
  return error instanceof Error && error.message.trim() !== "" ? error.message : fallback;
}
