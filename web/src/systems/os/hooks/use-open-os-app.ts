import { use } from "react";

import { OsShellContext } from "../contexts/os-shell-context";
import { osAppId } from "../lib/app-catalog";

/**
 * Opens or focuses a CompozyOS app by its id, for example `tasks`. The returned function reports
 * `false` for an app this build does not know. Null outside the desktop shell, where there is
 * no window to open.
 */
export function useOpenOsApp(): ((app: string) => boolean) | null {
  const shell = use(OsShellContext);
  if (shell === null) return null;
  return app => {
    const id = osAppId(app.trim());
    if (id === null) return false;
    void shell.coordinator.userOpen({ app: id });
    return true;
  };
}
