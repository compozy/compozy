import { copyFile, rename, rm } from "node:fs/promises";

import type { DesktopPaths } from "../home";

type ControlPaths = Pick<DesktopPaths, "appSocket" | "appToken" | "legacyControl">;

/** The rename keeps the private permissions of `app/`. An older CLI refuses other permissions. */
async function publish(source: string, target: string): Promise<void> {
  const staged = `${source}.legacy`;
  try {
    await copyFile(source, staged);
    await rename(staged, target);
  } finally {
    await rm(staged, { force: true });
  }
}

/**
 * Copies the Windows control files to the home, where a CLI from before `app/` reads them. The app
 * itself does not need the copies, so a failure goes to `onError`. Remove this module in v0.10.0.
 */
export async function publishLegacyControl(
  paths: ControlPaths,
  onError: (error: unknown) => void
): Promise<void> {
  if (!paths.legacyControl) return;
  try {
    // The CLI looks for the socket file first, so the token must exist before it.
    await publish(paths.appToken, paths.legacyControl.token);
    await publish(paths.appSocket, paths.legacyControl.socket);
  } catch (error) {
    onError(error);
  }
}

export async function removeLegacyControl(paths: ControlPaths): Promise<void> {
  if (!paths.legacyControl) return;
  await rm(paths.legacyControl.socket, { force: true });
  await rm(paths.legacyControl.token, { force: true });
}
