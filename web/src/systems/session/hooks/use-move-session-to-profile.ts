import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { moveSessionToProfile } from "../adapters/session-profile-move-api";
import { settleSessionDeparture } from "../lib/session-departure-settle";
import { startSessionDeparture } from "../stores/session-departures-store";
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
    // The daemon archives the original, so its row leaves like an archived one.
    onMutate: ({ id }) => startSessionDeparture("archive", [{ id }]),
    onSettled: (_data, error, { id, workspace_id }, release) =>
      settleSessionDeparture(
        queryClient,
        { workspaceId: requireWorkspace(workspace_id ?? "", locale), sessionIds: [id] },
        error,
        release
      ),
  });
}
