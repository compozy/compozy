import { useRef, useState } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { SessionRewindDialogViewProps } from "../components/session-rewind-dialog-view";
import {
  buildRewindDialogViewProps,
  resolveDialogSnapshot,
  type FilePaginationState,
  type OwnedErrorController,
  type RewindDialogControllerParams,
  type UnresolvedController,
  type UnresolvedRewindAttempt,
} from "../lib/session-rewind-dialog-actions";
import type { RewindMode, SessionRewindErrorState } from "../lib/session-rewind-types";
import { useRecoverCheckoutRewind, useSessionRewindPreview } from "./use-session-checkpoints";
import { useSessionRewind } from "./use-session-rewind";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

export type { RewindDialogControllerParams as UseSessionRewindDialogControllerParams };
export type { UnresolvedRewindAttempt };

/** Tracks error ownership so a stale async response never clears or overwrites a newer request's error. */
function useOwnedRewindError(): OwnedErrorController {
  const ownerSeqRef = useRef(0);
  const [owned, setOwned] = useState<{ owner: number; state: SessionRewindErrorState } | null>(
    null
  );
  return {
    error: owned?.state ?? null,
    claimOwner: () => {
      ownerSeqRef.current += 1;
      return ownerSeqRef.current;
    },
    clearOwnedError: owner => {
      setOwned(current => (current === null || current.owner <= owner ? null : current));
    },
    setOwnedError: (owner, state) => {
      setOwned(current => (current !== null && current.owner > owner ? current : { owner, state }));
    },
  };
}

function useUnresolvedRewindState(
  controlled: UnresolvedRewindAttempt | null | undefined,
  onChange?: (attempt: UnresolvedRewindAttempt | null) => void
): UnresolvedController {
  const [local, setLocal] = useState<UnresolvedRewindAttempt | null>(null);
  const active = controlled !== undefined ? controlled : local;
  return {
    active,
    setActive: next => {
      if (controlled !== undefined) onChange?.(next);
      else setLocal(next);
    },
  };
}

/**
 * Controller hook for `SessionRewindDialog`: locks preview fences into an immutable submit
 * attempt, keys file pagination by preview version, enforces ownership on async error clears,
 * and prevents concurrent rewind/recovery mutations.
 */
export function useSessionRewindDialogController(
  params: RewindDialogControllerParams
): SessionRewindDialogViewProps {
  const computerId = useCurrentComputerId();
  const runtime = useSessionRuntimeRenderContext();
  const rewindMutation = useSessionRewind(params.workspaceId);
  const recoverMutation = useRecoverCheckoutRewind(
    params.workspaceId,
    params.sessionId,
    params.profileName
  );
  const unresolved = useUnresolvedRewindState(
    params.unresolvedAttempt,
    params.onUnresolvedAttemptChange
  );
  const errorState = useOwnedRewindError();
  const [selectedMode, setSelectedMode] = useState<RewindMode | null>(null);
  const [pagination, setPagination] = useState<FilePaginationState | null>(null);
  const [loadingRemainingFiles, setLoadingRemainingFiles] = useState(false);

  const previewQuery = useSessionRewindPreview(
    params.workspaceId,
    params.sessionId,
    params.target.messageId,
    {
      profile: params.profileName,
      enabled: params.open && params.target.messageId.length > 0 && unresolved.active === null,
    }
  );

  const snap = resolveDialogSnapshot({
    activeUnresolved: unresolved.active,
    target: params.target,
    previewData: previewQuery.data,
    previewIsError: previewQuery.isError,
    previewError: previewQuery.error,
    selectedMode,
    submitError: errorState.error,
    pagination,
  });

  return buildRewindDialogViewProps({
    params,
    snap,
    computerId,
    resetRuntime: runtime?.resetRuntime,
    rewindPending: rewindMutation.isPending,
    submitRewind: vars => rewindMutation.mutateAsync(vars),
    recoverPending: recoverMutation.isPending,
    recoverCheckout: vars => recoverMutation.mutateAsync(vars),
    unresolved,
    errorState,
    previewPending: previewQuery.isPending,
    previewFetching: previewQuery.isFetching,
    refetchPreview: () => previewQuery.refetch(),
    loadingRemainingFiles,
    setSelectedMode,
    setPagination,
    setLoadingRemainingFiles,
  });
}
