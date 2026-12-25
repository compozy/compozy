import { useLocale } from "@compozy/i18n/react";
import { use } from "react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useOptionalUpgradeSheetActions } from "@/systems/account";
import { ComputerChip, findComputerById, toComputerView, useComputers } from "@/systems/computers";
import { OsShellContext, useOpenProjectFiles } from "@/systems/os";
import { itemBindingSearch, USER_SCOPE_SELECTOR } from "@/systems/workspace";
import type { RemoteSessionHeaderControls } from "../components/session-remote-topbar-actions";
import type { SessionPayload } from "../types";
export function useRemoteSessionTopbar(session: SessionPayload) {
  const locale = useLocale();

  const shell = use(OsShellContext);
  const openProjectFiles = useOpenProjectFiles();
  const upgradeSheet = useOptionalUpgradeSheetActions();
  const computerId = useCurrentComputerId();
  const isRemote = isRemoteComputerId(computerId);
  const computers = useComputers({ enabled: isRemote });
  const remoteComputer = isRemote ? findComputerById(computers.computers, computerId) : undefined;
  if (!remoteComputer) return { controls: null, chip: null };

  const openSettingsSection = (section: "computers" | "account") => {
    void shell?.coordinator.userOpen({
      app: "settings",
      route: { pathname: `/settings/${section}`, search: {} },
    });
  };
  const controls: RemoteSessionHeaderControls = {
    computer: remoteComputer,
    disabled: remoteComputer.status === "offline" || remoteComputer.status === "needs_pro",
    onOpenTerminal: () => {
      const workspaceTarget = session.workspace_id || USER_SCOPE_SELECTOR;
      void shell?.coordinator.userOpen({
        app: "terminal",
        forceNewInstance: true,
        route: {
          pathname: "/terminal",
          search: {
            ...itemBindingSearch(workspaceTarget),
            computer: computerId,
            new: "1",
          },
        },
      });
    },
    onOpenFiles: () => {
      if (session.workspace_id) {
        openProjectFiles?.(session.workspace_id, computerId, session.id);
      }
    },
  };
  const chip = (
    <ComputerChip
      className="border-transparent bg-transparent hover:border-transparent"
      computer={toComputerView(remoteComputer, undefined, locale)}
      onOpenDetails={shell ? () => openSettingsSection("computers") : undefined}
      onReconnect={remoteComputer.status === "offline" ? () => void computers.refetch() : undefined}
      onUpgrade={
        upgradeSheet
          ? () => upgradeSheet.openUpgradeSheet()
          : remoteComputer.status === "needs_pro" && shell
            ? () => openSettingsSection("account")
            : undefined
      }
    />
  );
  return { controls, chip };
}
