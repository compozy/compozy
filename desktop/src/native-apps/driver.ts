import { join } from "node:path";

export function driverPath(directory: string, platform = process.platform): string {
  if (platform === "darwin")
    return join(directory, "CuaDriver.app", "Contents", "MacOS", "cua-driver");
  if (platform === "win32") return join(directory, "cua-driver.exe");
  if (platform === "linux") return join(directory, "cua-driver");
  throw new Error("unsupported_driver_platform");
}

// Reserve one byte of sockaddr_un.sun_path for the terminating NUL.
export function validateDriverSocket(socket: string, platform = process.platform) {
  if (!socket || socket.includes("\0")) throw new Error("missing_driver_boundary");
  const maxBytes = platform === "darwin" ? 103 : platform === "linux" ? 107 : undefined;
  if (maxBytes !== undefined && Buffer.byteLength(socket) > maxBytes) {
    throw new Error("driver_socket_too_long");
  }
}

// Keep the service command fixed. Never forward check_for_update to the driver.
export function packagedDriver(directory: string, socket: string, manifest: string) {
  validateDriverSocket(socket);
  if (!manifest) throw new Error("missing_driver_boundary");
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
    "XDG_SESSION_ID",
    "XDG_CURRENT_DESKTOP",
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
    env: {
      ...env,
      CUA_DRIVER_CAPABILITY_MANIFEST_APPROVED: "1",
      CUA_DRIVER_RS_TELEMETRY_ENABLED: "false",
      CUA_DRIVER_RS_UPDATE_CHECK: "false",
      CUA_TELEMETRY: "0",
      DO_NOT_TRACK: "1",
    },
  };
}
