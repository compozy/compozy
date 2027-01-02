import { useCallback } from "react";

import {
  useOptionalUpgradeSheetActions,
  useUpgradeSheet,
  type OpenUpgradeSheetOptions,
} from "@/systems/account";

/** Opens the upgrade sheet of the shell. A host without one gets `fallback` and renders it. */
export function useComputersUpgradeSheet() {
  const shared = useOptionalUpgradeSheetActions();
  const local = useUpgradeSheet();

  const openUpgrade = useCallback(
    (options?: OpenUpgradeSheetOptions) => (shared ?? local).openUpgradeSheet(options),
    [shared, local]
  );

  return {
    open: (shared ?? local).open,
    openUpgrade,
    fallback: shared ? null : local,
  };
}
