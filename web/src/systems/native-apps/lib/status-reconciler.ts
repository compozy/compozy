import type { QueryClient } from "@tanstack/react-query";

import { isNativeAppsForbidden } from "../adapters/native-apps-api";
import { nativeAppKeys } from "./query-keys";

/** The window in which several catalog events become one read of the status. */
export const NATIVE_APP_STATUS_WAKE_MS = 300;

/**
 * The daemon reports a change of the desktop activity as a change of the session that causes it.
 * The event does not name the activity, so each such change starts one new read.
 */
export function createNativeAppStatusReconciler(queryClient: QueryClient) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const refresh = () => {
    timer = undefined;
    void queryClient.invalidateQueries({
      queryKey: nativeAppKeys.statuses(),
      // The daemon refuses a remote page each time, so an event does not ask again.
      predicate: query => !isNativeAppsForbidden(query.state.error),
    });
  };
  return {
    wake() {
      timer ??= setTimeout(refresh, NATIVE_APP_STATUS_WAKE_MS);
    },
    close() {
      clearTimeout(timer);
      timer = undefined;
    },
  };
}
