import { useMutation, useQueryClient } from "@tanstack/react-query";

import { allowNativeApp, revokeNativeApp } from "../adapters/native-apps-api";
import { nativeAppKeys } from "../lib/query-keys";
import type { NativeAppAccess, NativeAppHolder } from "../types";

/** The permission of one agent for one app. Each row has its own state, so one failure stays in it. */
export function useNativeAppGrant(profile: string, holder: NativeAppHolder, appId: string) {
  const queryClient = useQueryClient();
  const refresh = () => {
    // The daemon stops the present input when a permission changes, so the state is old too.
    void queryClient.invalidateQueries({ queryKey: nativeAppKeys.statuses() });
    return queryClient.invalidateQueries({ queryKey: nativeAppKeys.grants(profile) });
  };
  const allow = useMutation({
    mutationFn: (access: NativeAppAccess) => allowNativeApp(profile, holder, appId, access),
    onSettled: refresh,
  });
  const revoke = useMutation({
    mutationFn: () => revokeNativeApp(profile, holder, appId),
    onSettled: refresh,
  });
  return {
    /** The choice of the person, until the new list arrives. */
    pendingAccess: allow.isPending ? allow.variables : undefined,
    isPending: allow.isPending || revoke.isPending,
    error: allow.error?.message ?? revoke.error?.message,
    allow(access: NativeAppAccess) {
      revoke.reset();
      allow.mutate(access);
    },
    remove() {
      allow.reset();
      revoke.mutate();
    },
  };
}
