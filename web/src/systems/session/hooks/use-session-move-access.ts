import { useNavigate } from "@tanstack/react-router";

import { useOptionalUpgradeSheetActions } from "@/systems/account";

/**
 * The Pro and link actions of the move prompts (`_uiux.md` S11): the shell's Upgrade sheet, else
 * the account settings; "Link this computer" and "Open Computers" open Settings › Computers, where
 * the existing link flow lives.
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
