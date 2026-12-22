import type { IpcRenderer } from "electron";

/** Main process to shell page: the product path to open, with its query. */
export const PRODUCT_ROUTE_CHANNEL = "product:route";
/** Shell page to main process: `true` while the page opens the paths it receives. */
export const PRODUCT_ROUTES_LISTENING_CHANNEL = "product:routes-listening";

/** The route half of the shell bridge. Its presence tells the web shell that the app supports it. */
export function createProductRoutes(ipc: Pick<IpcRenderer, "on" | "removeListener" | "send">) {
  let listeners = 0;
  return {
    onOpen(listener: (path: string) => void): () => void {
      if (typeof listener !== "function") throw new TypeError("A route listener is required.");
      const open = (_event: unknown, path: unknown): void => {
        if (typeof path === "string") listener(path);
      };
      ipc.on(PRODUCT_ROUTE_CHANNEL, open);
      if (++listeners === 1) ipc.send(PRODUCT_ROUTES_LISTENING_CHANNEL, true);
      let active = true;
      return () => {
        if (!active) return;
        active = false;
        ipc.removeListener(PRODUCT_ROUTE_CHANNEL, open);
        if (--listeners === 0) ipc.send(PRODUCT_ROUTES_LISTENING_CHANNEL, false);
      };
    },
  };
}
