import { useNavigate } from "@tanstack/react-router";

import { useOptionalUpgradeSheetActions } from "@/systems/account";

/**
 * The upgrade and settings destinations of the move prompts (`_uiux.md` S11).
 */
export function useSessionMoveAccess() {
  const navigate = useNavigate();
  const upgradeSheet = useOptionalUpgradeSheetActions();
  return {
    upgrade: () => {
      if (upgradeSheet) {
        upgradeSheet.openUpgradeSheet();
        return;
      }
      void navigate({ to: "/settings/account" });
    },
    openComputers: () => void navigate({ to: "/settings/computers" }),
  };
}
