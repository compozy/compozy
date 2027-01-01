import { shell } from "electron";

import { createPermissionSettings } from "../native-apps/permission-settings";
import { electronDirectoryDialog } from "./directory-dialog";
import { createElectronFileOpener } from "./electron-file-opener";

/** The actions of the product bridge that open something on this computer. */
export function electronProductActions(files: Parameters<typeof createElectronFileOpener>[0]) {
  return {
    directories: electronDirectoryDialog,
    files: createElectronFileOpener(files),
    openPermission: createPermissionSettings({
      platform: process.platform,
      open: async url => await shell.openExternal(url),
    }),
  };
}
