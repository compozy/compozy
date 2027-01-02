import { useMemo, type ReactNode } from "react";

import {
  SessionRuntimeRenderContext,
  type SessionRuntimeRenderContextValue,
} from "./session-runtime-render-context-value";
import type { SessionInteractionRecord } from "../types";

const noop = () => {};
const noDurableMessageIds: ReadonlySet<string> = new Set();
const noExpiredInteractions: ReadonlyMap<string, SessionInteractionRecord> = new Map();
const noResolvedInteractions: ReadonlyMap<string, SessionInteractionRecord> = new Map();

export function SessionRuntimeRenderProvider({
  children,
  durableMessageIds = noDurableMessageIds,
  expiredInteractions = noExpiredInteractions,
  resolvedInteractions = noResolvedInteractions,
  resetRuntime = noop,
  sendDetachedPrompt,
  hasOpenDecision,
  hasPendingInputs,
  rewindBlocked = false,
  sessionRunning = false,
  sessionInstanceId,
  sessionProfileName,
  sessionArchived,
  sessionQuestionTurnId,
  sessionRestart,
  sessionResolved,
  sessionId,
  workspaceId,
}: Partial<
  Pick<
    SessionRuntimeRenderContextValue,
    "durableMessageIds" | "expiredInteractions" | "resolvedInteractions"
  >
> &
  Omit<
    SessionRuntimeRenderContextValue,
    "durableMessageIds" | "expiredInteractions" | "resolvedInteractions"
  > & {
    children: ReactNode;
  }) {
  const contextValue = useMemo(
    () => ({
      durableMessageIds,
      expiredInteractions,
      resolvedInteractions,
      resetRuntime,
      sendDetachedPrompt,
      hasOpenDecision,
      hasPendingInputs,
      rewindBlocked,
      sessionRunning,
      sessionInstanceId,
      sessionProfileName,
      sessionArchived,
      sessionQuestionTurnId,
      sessionRestart,
      sessionResolved,
      sessionId,
      workspaceId,
    }),
    [
      durableMessageIds,
      expiredInteractions,
      resolvedInteractions,
      resetRuntime,
      sendDetachedPrompt,
      hasOpenDecision,
      hasPendingInputs,
      rewindBlocked,
      sessionRunning,
      sessionInstanceId,
      sessionProfileName,
      sessionArchived,
      sessionQuestionTurnId,
      sessionRestart,
      sessionResolved,
      sessionId,
      workspaceId,
    ]
  );
  return <SessionRuntimeRenderContext value={contextValue}>{children}</SessionRuntimeRenderContext>;
}
