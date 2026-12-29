import {
  useSessionCreateActions,
  useSessionWindowOrder,
  useSessionWindowViewState,
  type SessionWindowViewMode,
} from "@/systems/session";
import { useAllComputersSessionCatalog } from "@/systems/session/catalog";
import { useDataScope } from "@/systems/workspace";

import { useOsAppLauncher } from "../../../hooks/use-os-app-launcher";
import { useSessionDrawerClose } from "./use-session-drawer-close";
import { useMapStyleId } from "./use-session-map-memory";
import { useSessionWindowRuntime } from "./use-session-window-runtime";

/** What the head of the map window and its body share. The map itself loads later. */
export function useSessionMapWindow(windowId: string) {
  const { sessionId, computerId, drawerOpen } = useSessionWindowRuntime(windowId);
  const catalog = useAllComputersSessionCatalog();
  const { view, setView } = useSessionWindowViewState();
  const { computerScope } = useSessionWindowOrder();
  const scope = useDataScope();
  const launcher = useOsAppLauncher();
  const { openForAgent } = useSessionCreateActions();
  const close = useSessionDrawerClose(windowId);
  const [styleId, setStyleId] = useMapStyleId(windowId);
  const open = drawerOpen && sessionId !== null;
  return {
    sessionId,
    computerId,
    drawerOpen: open,
    catalog,
    view,
    /** List shows the drawer's session full size, so it closes the drawer. The board keeps it. */
    setView: (next: SessionWindowViewMode) => {
      if (next === "list" && open) close();
      setView(next);
    },
    styleId,
    setStyleId,
    /** On the computer of the window, when the window shows only one. */
    newSession: () =>
      openForAgent("", computerScope === "all" ? undefined : { computerId: computerScope }),
    manageComputers: () => launcher.openSettingsSection("computers"),
    workspaceId: scope?.kind === "project" ? scope.workspaceId : null,
  };
}
