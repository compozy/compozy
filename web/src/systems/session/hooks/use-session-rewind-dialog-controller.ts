import { useLocale } from "@compozy/i18n/react";
import { useSelector, useStore } from "@xstate/store-react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import type { SessionRewindDialogViewProps } from "../components/session-rewind-dialog-view";
import {
  buildRewindDialogViewProps,
  resolveDialogSnapshot,
  type RewindDialogControllerParams,
  type UnresolvedRewindAttempt,
} from "../lib/session-rewind-dialog-actions";
import { sessionRewindDialogStoreLogic } from "../stores/session-rewind-store";
import { useRecoverCheckoutRewind, useSessionRewindPreview } from "./use-session-checkpoints";
import { useSessionRewind } from "./use-session-rewind";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

export type { RewindDialogControllerParams as UseSessionRewindDialogControllerParams };
export type { UnresolvedRewindAttempt };

/**
 * Controller hook for `SessionRewindDialog`: binds domain interaction state in
 * `sessionRewindDialogStoreLogic` (XState Store), locks preview fences into an immutable submit
 * attempt, keys file pagination by preview version, enforces ownership on async error clears,
 * and prevents concurrent rewind/recovery mutations.
 */
export function useSessionRewindDialogController(
  params: RewindDialogControllerParams
): SessionRewindDialogViewProps {
  const locale = useLocale();

  const computerId = useCurrentComputerId();
  const runtime = useSessionRuntimeRenderContext();
  const rewindMutation = useSessionRewind(params.workspaceId);
  const recoverMutation = useRecoverCheckoutRewind(
    params.workspaceId,
    params.sessionId,
    params.profileName
  );
  const store = useStore(sessionRewindDialogStoreLogic);
  const selectedMode = useSelector(store, state => state.context.selectedMode);
  const pagination = useSelector(store, state => state.context.pagination);
  const loadingRemainingFiles = useSelector(store, state => state.context.loadingRemainingFiles);
  const ownedError = useSelector(store, state => state.context.ownedError);
  const localUnresolved = useSelector(store, state => state.context.localUnresolved);

  const activeUnresolved =
    params.unresolvedAttempt !== undefined ? params.unresolvedAttempt : localUnresolved;
  const setActiveUnresolved = (attempt: UnresolvedRewindAttempt | null) => {
    if (params.unresolvedAttempt !== undefined) {
      params.onUnresolvedAttemptChange?.(attempt);
    } else {
      store.trigger.localUnresolvedUpdated({ attempt });
    }
  };

  const previewQuery = useSessionRewindPreview(
    params.workspaceId,
    params.sessionId,
    params.target.messageId,
    {
      profile: params.profileName,
      enabled: params.open && params.target.messageId.length > 0 && activeUnresolved === null,
    }
  );

  const snap = resolveDialogSnapshot(
    {
      activeUnresolved,
      target: params.target,
      previewData: previewQuery.data,
      previewIsError: previewQuery.isError,
      previewError: previewQuery.error,
      selectedMode,
      submitError: ownedError?.state ?? null,
      pagination,
    },
    locale
  );

  return buildRewindDialogViewProps({
    params,
    snap,
    computerId,
    resetRuntime: runtime?.resetRuntime,
    rewindPending: rewindMutation.isPending,
    submitRewind: vars => rewindMutation.mutateAsync(vars),
    recoverPending: recoverMutation.isPending,
    recoverCheckout: vars => recoverMutation.mutateAsync(vars),
    unresolved: { active: activeUnresolved, setActive: setActiveUnresolved },
    errorState: {
      error: ownedError?.state ?? null,
      claimOwner: () => {
        store.trigger.errorOwnerClaimed();
        return store.getSnapshot().context.errorOwnerSeq;
      },
      clearOwnedError: owner => store.trigger.errorCleared({ owner }),
      setOwnedError: (owner, state) => store.trigger.errorRecorded({ owner, state }),
    },
    previewPending: previewQuery.isPending,
    previewFetching: previewQuery.isFetching,
    refetchPreview: () => previewQuery.refetch(),
    loadingRemainingFiles,
    setSelectedMode: mode => store.trigger.modeSelected({ mode }),
    setPagination: next => store.trigger.paginationUpdated({ pagination: next }),
    setLoadingRemainingFiles: loading => store.trigger.loadingRemainingChanged({ loading }),
  });
}
