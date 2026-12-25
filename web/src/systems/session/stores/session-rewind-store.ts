import { createStoreLogic } from "@xstate/store";

import type { SessionRewindTarget } from "../contexts/session-rewind-context-value";
import type {
  FilePaginationState,
  UnresolvedRewindAttempt,
} from "../lib/session-rewind-dialog-actions";
import type { RewindMode, SessionRewindErrorState } from "../lib/session-rewind-types";

export interface RewindPickerState {
  open: boolean;
  query: string;
  nonce: number;
}

export interface RewindDialogHostState {
  target: SessionRewindTarget;
  fromPicker: boolean;
  nonce: number;
}

export interface SessionWindowRewindContext {
  picker: RewindPickerState;
  dialog: RewindDialogHostState | null;
  unresolvedAttempt: UnresolvedRewindAttempt | null;
}

/**
 * Window-scoped domain interaction store for S1–S4 rewind flows:
 * coordinates `/rewind` picker, confirmation dialog, and session-owned unresolved
 * rewind attempts across dialog close/reopen (`CR-005`).
 */
export const sessionWindowRewindStoreLogic = createStoreLogic({
  context: {
    picker: { open: false, query: "", nonce: 0 },
    dialog: null,
    unresolvedAttempt: null,
  } as SessionWindowRewindContext,
  on: {
    pickerOpened: (context, event: { initialQuery: string }): SessionWindowRewindContext => {
      // Keep any unresolved rewind attempt locked across close/reopen (`CR-005`).
      if (context.unresolvedAttempt !== null) {
        return {
          ...context,
          picker: { ...context.picker, open: false },
          dialog: {
            target: context.unresolvedAttempt.target,
            fromPicker: false,
            nonce: (context.dialog?.nonce ?? 0) + 1,
          },
        };
      }
      return {
        ...context,
        dialog: null,
        picker: {
          open: true,
          query: event.initialQuery,
          nonce: context.picker.nonce + 1,
        },
      };
    },
    pickerQueryChanged: (context, event: { query: string }): SessionWindowRewindContext => ({
      ...context,
      picker: { ...context.picker, query: event.query },
    }),
    pickerClosed: (context): SessionWindowRewindContext => ({
      ...context,
      picker: { ...context.picker, open: false },
    }),
    dialogOpened: (
      context,
      event: { target: SessionRewindTarget; fromPicker: boolean }
    ): SessionWindowRewindContext => {
      if (context.unresolvedAttempt !== null) {
        return {
          ...context,
          picker: { ...context.picker, open: false },
          dialog: {
            target: context.unresolvedAttempt.target,
            fromPicker: false,
            nonce: (context.dialog?.nonce ?? 0) + 1,
          },
        };
      }
      return {
        ...context,
        picker: { ...context.picker, open: false },
        dialog: {
          target: event.target,
          fromPicker: event.fromPicker,
          nonce: (context.dialog?.nonce ?? 0) + 1,
        },
      };
    },
    dialogClosed: (context): SessionWindowRewindContext => ({
      ...context,
      dialog: null,
    }),
    returnedToPicker: (context): SessionWindowRewindContext => {
      if (context.unresolvedAttempt !== null) return context;
      return {
        ...context,
        dialog: null,
        picker: { ...context.picker, open: true },
      };
    },
    unresolvedAttemptUpdated: (
      context,
      event: { attempt: UnresolvedRewindAttempt | null }
    ): SessionWindowRewindContext => ({
      ...context,
      unresolvedAttempt: event.attempt,
    }),
  },
});

export interface SessionRewindDialogStoreContext {
  selectedMode: RewindMode | null;
  pagination: FilePaginationState | null;
  loadingRemainingFiles: boolean;
  errorOwnerSeq: number;
  ownedError: { owner: number; state: SessionRewindErrorState } | null;
  localUnresolved: UnresolvedRewindAttempt | null;
}

/**
 * Dialog-scoped domain interaction store for `SessionRewindDialog`:
 * owns selected scope mode, version-keyed file pagination, ownership-guarded error
 * state, and uncontrolled unresolved-attempt fallback.
 */
export const sessionRewindDialogStoreLogic = createStoreLogic({
  context: {
    selectedMode: null,
    pagination: null,
    loadingRemainingFiles: false,
    errorOwnerSeq: 0,
    ownedError: null,
    localUnresolved: null,
  } as SessionRewindDialogStoreContext,
  on: {
    modeSelected: (
      context,
      event: { mode: RewindMode | null }
    ): SessionRewindDialogStoreContext => ({
      ...context,
      selectedMode: event.mode,
    }),
    paginationUpdated: (
      context,
      event: { pagination: FilePaginationState | null }
    ): SessionRewindDialogStoreContext => ({
      ...context,
      pagination: event.pagination,
    }),
    loadingRemainingChanged: (
      context,
      event: { loading: boolean }
    ): SessionRewindDialogStoreContext => ({
      ...context,
      loadingRemainingFiles: event.loading,
    }),
    errorOwnerClaimed: (context): SessionRewindDialogStoreContext => ({
      ...context,
      errorOwnerSeq: context.errorOwnerSeq + 1,
    }),
    errorCleared: (context, event: { owner: number }): SessionRewindDialogStoreContext => {
      if (event.owner < context.errorOwnerSeq) {
        return context;
      }
      if (context.ownedError === null || context.ownedError.owner <= event.owner) {
        return { ...context, ownedError: null };
      }
      return context;
    },
    errorRecorded: (
      context,
      event: { owner: number; state: SessionRewindErrorState }
    ): SessionRewindDialogStoreContext => {
      if (
        event.owner < context.errorOwnerSeq ||
        (context.ownedError !== null && context.ownedError.owner > event.owner)
      ) {
        return context;
      }
      return { ...context, ownedError: { owner: event.owner, state: event.state } };
    },
    localUnresolvedUpdated: (
      context,
      event: { attempt: UnresolvedRewindAttempt | null }
    ): SessionRewindDialogStoreContext => ({
      ...context,
      localUnresolved: event.attempt,
    }),
  },
});

export interface SessionCheckpointPickerStoreContext {
  query: string;
  staleRefreshing: boolean;
}

/**
 * Picker-scoped domain interaction store for `SessionCheckpointPickerDialog`:
 * owns the server search query text and stale-cursor reload indicator.
 */
export const sessionCheckpointPickerStoreLogic = createStoreLogic({
  context: (input: { initialQuery: string }): SessionCheckpointPickerStoreContext => ({
    query: input.initialQuery,
    staleRefreshing: false,
  }),
  on: {
    queryChanged: (context, event: { query: string }): SessionCheckpointPickerStoreContext => ({
      ...context,
      query: event.query,
    }),
    staleRefreshingChanged: (
      context,
      event: { refreshing: boolean }
    ): SessionCheckpointPickerStoreContext => ({
      ...context,
      staleRefreshing: event.refreshing,
    }),
  },
});
