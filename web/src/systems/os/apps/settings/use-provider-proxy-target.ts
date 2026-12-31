import { useOsShell } from "../../hooks/use-os-shell";
import type { OsWindowRoute } from "../../lib/os-types";
import {
  providerProxyTargetFromSearch,
  withoutProviderProxyTarget,
  type ProviderProxyTarget,
} from "@/systems/settings";

/**
 * The part of the Provider proxy group that the window route names. The page shows it and calls
 * `shown`, which takes it off the route, so a later reload does not open the form again.
 */
export function useProviderProxyTarget(
  windowId: string,
  route: OsWindowRoute | undefined
): { target: ProviderProxyTarget | undefined; shown: () => void } {
  const { manager } = useOsShell();
  return {
    target: route === undefined ? undefined : providerProxyTargetFromSearch(route.search),
    shown: () => {
      if (route === undefined) return;
      manager.navigateWindow(windowId, {
        ...route,
        search: withoutProviderProxyTarget(route.search),
      });
    },
  };
}
