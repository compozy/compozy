import { useLocale } from "@compozy/i18n/react";
import { layoutEditorError } from "../lib/window-manager-layout-errors";
import { useQueryClient } from "@tanstack/react-query";
import { useSelector, useStore } from "@xstate/store-react";
import { useEffect } from "react";

import {
  deleteWindowManagerLayoutProfile,
  putWindowManagerLayoutProfile,
} from "../adapters/window-manager-layouts-api";
import { settingsKeys } from "../lib/query-keys";
import { layoutProfileResourceKey } from "../lib/window-manager-layout-profile-key";
import type {
  WindowManagerLayoutAspect,
  WindowManagerLayoutDocument,
  WindowManagerLayoutOverflow,
  WindowManagerLayoutProfileSource,
  WindowManagerLayoutResourceRecord,
  WindowManagerLayoutScopeKind,
} from "../lib/window-manager-layout-types";
import { windowManagerLayoutProfileEditorLogic } from "../stores/window-manager-layout-profile-editor-store";

export function useWindowManagerLayoutProfiles({
  workspaceId,
  profileId,
  document,
  profiles,
  draftDirty,
  onLoad,
}: {
  workspaceId: string;
  /** The profile whose desks these layout profiles belong to (US-026). */
  profileId: string;
  document: WindowManagerLayoutDocument;
  profiles: readonly WindowManagerLayoutResourceRecord[];
  draftDirty: boolean;
  /** Opens the saved layout in the editor; earlier versions are converted by the daemon. */
  onLoad: (source: WindowManagerLayoutProfileSource) => void;
}) {
  const locale = useLocale();
  const store = useStore(windowManagerLayoutProfileEditorLogic);
  const context = useSelector(store, snapshot => snapshot.context);
  const queryClient = useQueryClient();
  const selectedKey = context.selected ? layoutProfileResourceKey(context.selected) : null;

  useEffect(() => {
    const deleted = store.on("profileDeleted", event => {
      queryClient.setQueryData<WindowManagerLayoutResourceRecord[]>(
        settingsKeys.windowManagerLayoutProfiles(workspaceId, profileId),
        current =>
          (current ?? []).filter(
            item => layoutProfileResourceKey(item) !== layoutProfileResourceKey(event.record)
          )
      );
    });
    const loaded = store.on("profileLoadAccepted", event => {
      onLoad(event.record.spec.source);
    });
    const saved = store.on("profileSaved", event => {
      const previousKey = event.previous ? layoutProfileResourceKey(event.previous) : null;
      queryClient.setQueryData<WindowManagerLayoutResourceRecord[]>(
        settingsKeys.windowManagerLayoutProfiles(workspaceId, profileId),
        current => [
          ...(current ?? []).filter(item => {
            const key = layoutProfileResourceKey(item);
            return key !== layoutProfileResourceKey(event.record) && key !== previousKey;
          }),
          event.record,
        ]
      );
    });
    return () => {
      deleted.unsubscribe();
      loaded.unsubscribe();
      saved.unsubscribe();
    };
  }, [onLoad, profileId, queryClient, store, workspaceId]);

  const saveProfile = () =>
    store.trigger.saveRequested({
      document,
      workspaceId,
      execute: input =>
        putWindowManagerLayoutProfile(
          {
            version: 1,
            id: input.draft.id.trim(),
            displayName: input.draft.displayName.trim(),
            aspectVariant: input.draft.aspect,
            participantSlots: Object.keys(input.document.windows),
            overflowPolicy: input.draft.overflow,
            document: input.document,
          },
          input.draft.scope,
          input.workspaceId,
          profileId,
          input.expectedVersion
        ),
    });
  const selectProfile = (record: WindowManagerLayoutResourceRecord) =>
    store.trigger.profileSelected({ record });
  const requestLoad = (record: WindowManagerLayoutResourceRecord) =>
    store.trigger.loadRequested({ draftDirty, record });
  const confirmLoad = () => store.trigger.loadConfirmed();
  const requestDelete = () => {
    if (context.selected) store.trigger.deleteRequested({ record: context.selected });
  };
  const confirmDelete = () =>
    store.trigger.deleteConfirmed({
      execute: record =>
        deleteWindowManagerLayoutProfile(workspaceId, profileId, record.id, record.version),
    });

  return {
    aspect: context.aspect,
    cancelDelete: () => store.trigger.deleteCancelled(),
    cancelLoad: () => store.trigger.loadCancelled(),
    confirmDelete,
    confirmLoad,
    displayName: context.displayName,
    error: layoutEditorError(context.error, locale),
    id: context.id,
    overflow: context.overflow,
    pendingDelete: context.pendingDelete,
    pendingLoad: context.pendingLoad,
    phase: context.phase,
    profiles,
    requestDelete,
    requestLoad,
    saveProfile,
    scope: context.scope,
    selectProfile,
    selected: context.selected,
    selectedKey,
    setAspect: (aspect: WindowManagerLayoutAspect) =>
      store.trigger.draftChanged({ patch: { aspect } }),
    setDisplayName: (displayName: string) => store.trigger.draftChanged({ patch: { displayName } }),
    setId: (id: string) => store.trigger.draftChanged({ patch: { id } }),
    setOverflow: (overflow: WindowManagerLayoutOverflow) =>
      store.trigger.draftChanged({ patch: { overflow } }),
    setScope: (scope: WindowManagerLayoutScopeKind) =>
      store.trigger.draftChanged({ patch: { scope } }),
    startNew: () => store.trigger.startNew(),
  };
}

export type WindowManagerLayoutProfilesModel = ReturnType<typeof useWindowManagerLayoutProfiles>;
