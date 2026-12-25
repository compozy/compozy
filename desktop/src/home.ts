import { homedir } from "node:os";
import { isAbsolute, join, resolve } from "node:path";

export interface DesktopPaths {
  readonly home: string;
  readonly appRecord: string;
  /**
   * The control socket. Windows has a file with the name of the pipe instead. It is in `app/` with
   * the token, because the app must not change the permissions of the home to protect them.
   */
  readonly appSocket: string;
  readonly appToken: string;
  readonly bootstrapLog: string;
  readonly commandLineToolMarker: string;
  /** The global `config.toml` the runtime and the bootstrap load. */
  readonly config: string;
  readonly desktopLog: string;
  /** The Windows control files of releases before `app/`. Remove in v0.10.0. */
  readonly legacyControl: { readonly socket: string; readonly token: string } | null;
  readonly logs: string;
  readonly operation: string;
  readonly runtime: string;
  readonly startupMarker: string;
  readonly windowState: string;
}

export function runtimeExecutableName(platform = process.platform): string {
  return platform === "win32" ? "compozy.exe" : "compozy";
}

export function resolveDesktopPaths(
  environment: NodeJS.ProcessEnv = process.env,
  platform: NodeJS.Platform = process.platform
): DesktopPaths {
  const configured = environment.COMPOZY_HOME?.trim();
  const home = configured
    ? isAbsolute(configured)
      ? resolve(configured)
      : resolve(process.cwd(), configured)
    : join(homedir(), ".compozy");
  const logs = join(home, "logs");
  const windows = platform === "win32";
  const control = windows ? join(home, "app") : home;
  return {
    home,
    appRecord: join(home, "app.json"),
    appSocket: join(control, "app.sock"),
    appToken: join(control, "app.token"),
    bootstrapLog: join(logs, "desktop-bootstrap.jsonl"),
    commandLineToolMarker: join(home, "desktop-cli-command.json"),
    config: join(home, "config.toml"),
    desktopLog: join(logs, "desktop.log"),
    legacyControl: windows
      ? { socket: join(home, "app.sock"), token: join(home, "app.token") }
      : null,
    logs,
    operation: join(home, "update-operation.json"),
    runtime: join(home, "bin", runtimeExecutableName(platform)),
    startupMarker: join(home, "desktop-startup.json"),
    windowState: join(home, "desktop-window.json"),
  };
}
