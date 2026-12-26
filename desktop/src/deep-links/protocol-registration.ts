import { resolve } from "node:path";

import { app } from "electron";

import { desktopProtocolName } from "./deep-link";

export function registerProtocol(): void {
  const scheme = desktopProtocolName(app.isPackaged);
  if (process.defaultApp && process.argv[1]) {
    app.setAsDefaultProtocolClient(scheme, process.execPath, [resolve(process.argv[1])]);
  } else {
    app.setAsDefaultProtocolClient(scheme);
  }
}
