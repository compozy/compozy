import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { SessionDeriveCommittedError } from "../adapters/session-derive-api";
import { sessionDetailOptions } from "../lib/query-options";
import {
  openDerivedChild,
  type SessionDerivePlacement,
  type SessionDerivePlacementHandlers,
} from "./use-session-derive";

export interface UseSessionDeriveCommittedChildInput {
  workspaceId: string;
  computerId?: ComputerId;
  placement: SessionDerivePlacement;
  handlers: SessionDerivePlacementHandlers;
  onClose: () => void;
}

/**
 * A continue or fork refused after the new session was already created keeps
 * that session reachable: the dialog offers to open it where the operator chose.
 * The id comes from the daemon's error and is kept for the rest of the dialog:
 * a later refusal (an edited request reusing the key is an idempotency
 * conflict that names no child) or a form edit never hides it. The child is
 * read before it opens.
 */
export function useSessionDeriveCommittedChild({
  workspaceId,
  computerId,
  placement,
  handlers,
  onClose,
}: UseSessionDeriveCommittedChildInput) {
  const queryClient = useQueryClient();
  const [childSessionId, setChildSessionId] = useState<string | null>(null);
  const [isOpening, setIsOpening] = useState(false);
  const [openError, setOpenError] = useState<string | null>(null);

  /** Records the child a failed submit names; the first committed child stays. */
  const noteFailure = (error: Error) => {
    if (error instanceof SessionDeriveCommittedError) {
      setChildSessionId(current => current ?? error.childSessionId);
    }
  };

  const open = async () => {
    if (!childSessionId || isOpening) return;
    setIsOpening(true);
    setOpenError(null);
    const failure = await fetchAndOpenChild(() =>
      queryClient
        .fetchQuery(sessionDetailOptions(workspaceId, childSessionId, computerId))
        .then(child => {
          onClose();
          openDerivedChild(child, placement, handlers);
        })
    );
    setIsOpening(false);
    if (failure) setOpenError(failure);
  };

  return { childSessionId, isOpening, openError, open, noteFailure };
}

/** Runs the open and reports its failure as a message; null when it opened. */
async function fetchAndOpenChild(run: () => Promise<void>): Promise<string | null> {
  try {
    await run();
    return null;
  } catch (cause) {
    return cause instanceof Error
      ? cause.message
      : m.session_actions_couldnt_open_the_new_session({}, { locale: getLocale() });
  }
}

export type SessionDeriveCommittedChildModel = ReturnType<typeof useSessionDeriveCommittedChild>;
