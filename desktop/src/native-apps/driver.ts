import { join } from "node:path";

export function driverPath(directory: string, platform = process.platform): string {
  if (platform === "darwin")
    return join(directory, "CuaDriver.app", "Contents", "MacOS", "cua-driver");
  if (platform === "win32") return join(directory, "cua-driver.exe");
  if (platform === "linux") return join(directory, "cua-driver");
  throw new Error("unsupported_driver_platform");
}

// Version 0.91.0 checks for updates only on explicit request. Never accept a caller's
// subcommand or expose check_for_update. The host owns the private socket and manifest.
export function packagedDriver(directory: string, socket: string, manifest: string) {
  if (!socket || !manifest) throw new Error("missing_driver_boundary");
  const env: NodeJS.ProcessEnv = {};
  for (const key of [
    "PATH",
    "HOME",
    "USER",
    "LOGNAME",
    "TMPDIR",
    "TMP",
    "TEMP",
    "LANG",
    "SystemRoot",
    "WINDIR",
    "APPDATA",
    "LOCALAPPDATA",
    "PROGRAMDATA",
    "DISPLAY",
    "XAUTHORITY",
    "XDG_RUNTIME_DIR",
    "XDG_SESSION_TYPE",
    "DBUS_SESSION_BUS_ADDRESS",
  ]) {
    const value = process.env[key];
    if (value !== undefined) env[key] = value;
  }
  return {
    executable: driverPath(directory),
    args: [
      "serve",
      "--embedded",
      "--parent-liveness-stdio",
      "--no-automation-prompts",
      "--socket",
      socket,
      "--host-bundle-id",
      "com.compozy.os",
      "--permission-mode",
      "bounded",
      "--capability-manifest",
      manifest,
    ],
    env: { ...env, CUA_DRIVER_RS_TELEMETRY_ENABLED: "false", DO_NOT_TRACK: "1" },
  };
}
