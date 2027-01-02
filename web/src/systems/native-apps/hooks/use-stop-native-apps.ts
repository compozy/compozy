import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_apps";
import { toast } from "@compozy/ui";

import { stopNativeApps } from "../adapters/native-apps-api";
import { nativeAppKeys } from "../lib/query-keys";
import type { NativeAppStatus } from "../types";

interface StoppedAgent {
  label: string;
  sessionId: string;
}

/** Removes the activity from the screen at once. The daemon accepts a second Stop. */
export function useStopNativeApps() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  return useMutation({
    mutationFn: (_agent: StoppedAgent) => stopNativeApps(),
    onMutate: async () => {
      const filter = { queryKey: nativeAppKeys.statuses() };
      await queryClient.cancelQueries(filter);
      queryClient.setQueriesData<NativeAppStatus>(
        filter,
        status => status && { ...status, active: null }
      );
    },
    onSuccess: (_result, { label, sessionId }) => {
      const locale = getLocale();
      toast.success(m.desktop_apps_stopped({ agent: label }, { locale }), {
        action: {
          label: m.desktop_apps_open_session({}, { locale }),
          onClick: () => void navigate({ to: "/session/$id", params: { id: sessionId } }),
        },
      });
    },
    onError: error => toast.error(error.message),
    onSettled: () => void queryClient.invalidateQueries({ queryKey: nativeAppKeys.statuses() }),
  });
}
