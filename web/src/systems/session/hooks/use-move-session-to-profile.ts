import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { moveSessionToProfile } from "../adapters/session-profile-move-api";
import { invalidateSessionMutationQueries } from "../lib/session-query-invalidation";
import { requireWorkspace } from "./session-action-workspace";
import type { SessionActionTarget } from "./use-session-actions";

/** Moves the supplied row to another profile and refreshes the catalogs that listed it. */
export function useMoveSessionToProfile() {
  const locale = useLocale();

  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: ({
      id,
      workspace_id,
      profile_name,
      targetProfile,
    }: SessionActionTarget & { targetProfile: string }) =>
      moveSessionToProfile(
        requireWorkspace(workspace_id ?? "", locale),
        id,
        profile_name,
        targetProfile
      ),
    onSettled: (_data, _error, { id, workspace_id }) => {
      void invalidateSessionMutationQueries(
        queryClient,
        requireWorkspace(workspace_id ?? "", locale),
        id
      );
    },
  });
}
